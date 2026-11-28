#!/usr/bin/env bash
set -euo pipefail
umask 077

cd "$(dirname "${BASH_SOURCE[0]}")/.."
for binary in kind kubectl python3 go; do
  command -v "$binary" >/dev/null || { echo "Missing tool: $binary" >&2; exit 1; }
done

fixtures=$(mktemp -d "${TMPDIR:-/tmp}/naira-workspaces-XXXXXXXX")
suffix=$(printf '%s' "${fixtures##*-}" | tr '[:upper:]' '[:lower:]')
cluster_a="naira-workspaces-${suffix}-a"
cluster_b="naira-workspaces-${suffix}-b"
created=()

cleanup() {
  for cluster in "${created[@]}"; do
    kind delete cluster --name "$cluster" --kubeconfig "$fixtures/cleanup" || true
  done
  rm -rf -- "$fixtures"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

create_cluster() {
  local name=$1 admin=$2
  created+=("$name")
  kind create cluster --name "$name" --kubeconfig "$admin" \
    --image "${NAIRA_LIVE_KIND_IMAGE:-kindest/node:v1.36.1}" --wait 2m
  kubectl --kubeconfig "$admin" create clusterrole naira-reader \
    --verb=list --resource=namespaces,deployments.apps
  kubectl --kubeconfig "$admin" create clusterrole naira-installation-uid \
    --verb=get --resource=namespaces --resource-name=kube-system
  kubectl --kubeconfig "$admin" create clusterrole naira-services \
    --verb=list --resource=services
}

write_kubeconfig() {
  local admin=$1 account=$2 output=$3 services=$4
  kubectl --kubeconfig "$admin" -n default create serviceaccount "$account"
  kubectl --kubeconfig "$admin" create clusterrolebinding "${account}-reader" \
    --clusterrole=naira-reader --serviceaccount="default:${account}"
  kubectl --kubeconfig "$admin" create clusterrolebinding "${account}-installation-uid" \
    --clusterrole=naira-installation-uid --serviceaccount="default:${account}"
  if [[ "$services" == yes ]]; then
    kubectl --kubeconfig "$admin" create clusterrolebinding "${account}-services" \
      --clusterrole=naira-services --serviceaccount="default:${account}"
  fi
  # Keep the token out of argv and put only the read-only identity in the fixture.
  kubectl --kubeconfig "$admin" -n default create token "$account" --duration=15m | \
    python3 -c '
import json, subprocess, sys

admin, account = sys.argv[1:]
token = sys.stdin.read().strip()
if not token:
    raise SystemExit("ServiceAccount token was not issued")
config = json.loads(subprocess.check_output([
    "kubectl", "--kubeconfig", admin, "config", "view", "--raw", "--minify", "--flatten", "-o", "json",
]))
config["users"] = [{"name": account, "user": {"token": token}}]
config["contexts"][0]["context"]["user"] = account
json.dump(config, sys.stdout)
' "$admin" "$account" > "$output"
}

create_cluster "$cluster_a" "$fixtures/admin-a"
create_cluster "$cluster_b" "$fixtures/admin-b"
write_kubeconfig "$fixtures/admin-a" reader "$fixtures/a-reader.kubeconfig" yes
write_kubeconfig "$fixtures/admin-a" rotated "$fixtures/a-rotated.kubeconfig" yes
write_kubeconfig "$fixtures/admin-a" no-services "$fixtures/a-no-services.kubeconfig" no
write_kubeconfig "$fixtures/admin-b" reader "$fixtures/b-reader.kubeconfig" yes

NAIRA_LIVE_KUBECONFIG_DIR="$fixtures" go test ./catalog/internal/httpapi \
  -run '^TestLiveClusterConnection$' -count=1 -v