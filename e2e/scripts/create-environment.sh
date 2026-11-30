#!/usr/bin/env bash
# Creates an E2E environment for one scenario on an existing cluster (kind by
# default, or any kube context via --context): builds only the images that
# scenario's components.env asks for, loads them into kind (or pushes them
# with --registry), deploys them into a fresh namespace, waits for it to be
# genuinely ready, and seeds a starting dataset when the scenario has a seed/
# directory.
#
# e2e/components/ holds every piece any scenario might use (catalog is
# always deployed with a configurable set of plugin sidecars; keycloak is
# always deployed for auth; everything else — litellm, mlflow, llamacpp,
# openmetadata, postgres, ui, portal, chatbot1, handbook-sites — is opt-in). Each scenario
# under e2e/<scenario>/ picks its subset via components.env (COMPONENTS,
# PLUGINS) — see e2e/README.md for the full model.
#
# Usage:
#   create-environment.sh --scenario <NAME> --env-id <ID> --tag <TAG>
#     [--cluster-name <NAME>] [--context <NAME>] [--registry]
#
# Every image is <E2E_IMAGE>:<component>-<TAG>. E2E_IMAGE defaults to
# naira-e2e; --registry requires it to be set explicitly.
#
# On success, prints ENV_ID=<id>. On failure, dumps pod/job state and logs
# for the namespace before exiting, so a failed run is debuggable without
# having to reproduce it against a still-live cluster.
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
E2E_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
REPO_ROOT="$(cd "${E2E_DIR}/.." && pwd)"

dump_diagnostics() {
  local status=$?
  [ -n "${NAMESPACE:-}" ] || return "${status}"
  echo "==> Environment setup failed — dumping diagnostics for namespace ${NAMESPACE}" >&2
  kubectl -n "${NAMESPACE}" get pods,jobs -o wide || true
  kubectl -n "${NAMESPACE}" get events --sort-by=.lastTimestamp || true
  local pod
  for pod in $(kubectl -n "${NAMESPACE}" get pods -o name); do
    kubectl -n "${NAMESPACE}" logs "${pod}" --all-containers --tail=-1 --prefix=true || true
  done
  return "${status}"
}
trap dump_diagnostics ERR

CLUSTER_NAME="naira-idp-e2e"
TAG=""
ENV_ID=""
SCENARIO=""
CONTEXT=""
REGISTRY=0

usage() {
  cat >&2 <<'EOF'
Usage: create-environment.sh --scenario <NAME> --env-id <ID> --tag <TAG>
         [--cluster-name <NAME>] [--context <NAME>] [--registry]

Flags:
  --scenario NAME    Required. Name of a directory under e2e/ whose
                      components.env selects what to deploy (e.g.
                      litellm_chatbot_to_catalog_api).
  --env-id ID         Required. Namespace/environment ID to use. The caller
                      should compute this before invoking the script so a
                      teardown step can find it even if setup fails.
  --tag TAG           Required. Image tag to build/deploy every component
                      image under.
  --cluster-name NAME Kind cluster to deploy into. Defaults to
                      naira-idp-e2e.
  --context NAME      kubectl context to deploy into. Defaults to
                      kind-<cluster-name>.
  --registry          docker push linux/amd64 images to the registry in
                      $E2E_IMAGE (required) instead of kind load. Registry
                      login is the caller's job.

Environment:
  E2E_IMAGE           Image repository; images are <E2E_IMAGE>:<component>-<TAG>.
                      Defaults to naira-e2e.
EOF
}

while [ $# -gt 0 ]; do
  case "$1" in
    --scenario) SCENARIO="$2"; shift 2 ;;
    --env-id) ENV_ID="$2"; shift 2 ;;
    --tag) TAG="$2"; shift 2 ;;
    --cluster-name) CLUSTER_NAME="$2"; shift 2 ;;
    --context) CONTEXT="$2"; shift 2 ;;
    --registry) REGISTRY=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "unknown argument: $1" >&2; usage; exit 1 ;;
  esac
done

if [ -z "${SCENARIO}" ]; then echo "error: --scenario is required" >&2; usage; exit 1; fi
if [ -z "${TAG}" ]; then echo "error: --tag is required" >&2; usage; exit 1; fi
if [ -z "${ENV_ID}" ]; then
  echo "error: --env-id is required" >&2
  usage
  exit 1
fi
if [ "${REGISTRY}" -eq 1 ] && [ -z "${E2E_IMAGE:-}" ]; then
  echo "error: --registry requires E2E_IMAGE to be set" >&2
  exit 1
fi
E2E_IMAGE="${E2E_IMAGE:-naira-e2e}"
CONTEXT="${CONTEXT:-kind-${CLUSTER_NAME}}"

SCENARIO_DIR="${E2E_DIR}/${SCENARIO}"
if [ ! -f "${SCENARIO_DIR}/components.env" ]; then
  echo "error: no such scenario '${SCENARIO}' (${SCENARIO_DIR}/components.env not found)" >&2
  exit 1
fi
# shellcheck source=/dev/null
source "${SCENARIO_DIR}/components.env"
COMPONENTS="${COMPONENTS:-}"
PLUGINS="${PLUGINS:-}"

NAMESPACE="${ENV_ID}"
export NAMESPACE TAG E2E_IMAGE

echo "==> Environment: ${ENV_ID} (namespace: ${NAMESPACE}, image tag: ${TAG}, scenario: ${SCENARIO})"
echo "==> Components: ${COMPONENTS:-<none>} · Plugins: ${PLUGINS:-<none>}"

kubectl config use-context "${CONTEXT}"

# ---------------------------------------------------------------------------
# Component metadata lookups. Every scenario draws from the same pool in
# e2e/components/ — these functions are the only place that knows how to
# build/apply/wait-for each one, so a scenario's components.env only ever
# has to name what it wants.
# ---------------------------------------------------------------------------
# Self-context build dir for components that ship their own image, or empty
# for components that run a public image with no local build.
component_build_dir() {
  case "$1" in
    ui) echo "${REPO_ROOT}/ui-poc" ;;
    portal) echo "${REPO_ROOT}/naira-openmfp-portal" ;;
    chatbot1) echo "${E2E_DIR}/components/chatbot1" ;;
    handbook-sites) echo "${REPO_ROOT}/handbook/starter" ;;
    litellm|mlflow|llamacpp|openmetadata|postgres) echo "" ;;
    *) echo "error: unknown component '$1'" >&2; exit 1 ;;
  esac
}

# Name of the image a component's build produces, where it differs from the
# component's own name.
component_image() {
  case "$1" in
    handbook-sites) echo "handbook-starter" ;;
    *) echo "$1" ;;
  esac
}

component_wait_timeout() {
  case "$1" in
    litellm) echo "15m" ;;
    llamacpp) echo "10m" ;;
    openmetadata) echo "10m" ;;
    *) echo "3m" ;;
  esac
}

# ---------------------------------------------------------------------------
# Build and load (or push) images.
#
# catalog and the plugins need the repo root as build context (their
# Dockerfiles COPY from multiple repo-root-relative paths, e.g.
# plugins/pkg/pluginapi/) — as in the root Tiltfile.
# Each plugin Dockerfile defaults its PLUGIN build arg to its own directory
# name, so no --build-arg is needed here.
#
# ui, portal, and chatbot1 are self-contained frontend/app projects: their
# own directory *is* the build context (as in the root Tiltfile — a repo-root context
# breaks their `COPY frontend/ ./`-style paths).
# ---------------------------------------------------------------------------
build_and_load() {
  local component="$1" dockerfile_dir="$2" build_root="${3:-$2}"
  local ref="${E2E_IMAGE}:${component}-${TAG}"
  echo "==> Building ${ref}"
  if [ "${REGISTRY}" -eq 1 ]; then
    docker build --platform linux/amd64 -t "${ref}" -f "${dockerfile_dir}/Dockerfile" "${build_root}"
    docker push "${ref}"
  else
    docker build -t "${ref}" -f "${dockerfile_dir}/Dockerfile" "${build_root}"
    kind load docker-image "${ref}" --name "${CLUSTER_NAME}"
  fi
}

echo "==> Building and publishing images"
build_and_load catalog "${REPO_ROOT}/catalog" "${REPO_ROOT}"
# A scenario without seed/ needs no data before its assert step.
if [ -d "${SCENARIO_DIR}/seed" ]; then
  build_and_load seed "${SCENARIO_DIR}/seed"
fi
for plugin in ${PLUGINS}; do
  build_and_load "${plugin}" "${REPO_ROOT}/plugins/cmd/${plugin//-/_}" "${REPO_ROOT}"
done
for component in ${COMPONENTS}; do
  build_dir="$(component_build_dir "${component}")"
  if [ -n "${build_dir}" ]; then
    build_and_load "$(component_image "${component}")" "${build_dir}"
  fi
done

# ---------------------------------------------------------------------------
# Deploy the namespace and quota before any workload, so nothing is ever
# deployed unmetered even transiently.
# ---------------------------------------------------------------------------
apply() {
  echo "==> Applying $(basename "$1")"
  # Restrict substitution to our template vars — manifests embed shell
  # snippets (e.g. postgres.yaml's $POSTGRES_DB) with their own $VAR syntax
  # that an unrestricted envsubst would blank out.
  # shellcheck disable=SC2016 # envsubst takes a literal list of var names
  envsubst '${NAMESPACE} ${TAG} ${E2E_IMAGE}' < "$1" | kubectl apply -f -
}

# Renders and applies the catalog-plugin-config ConfigMap (consumed by
# PLUGIN_CONFIG_FILE — catalog/cmd/catalog/config.go — required, no
# PLUGIN_ADDRESSES env fallback exists) plus the catalog Deployment, built
# from header.yaml + one plugin-<name>.yaml per scenario plugin + footer.yaml.
# shellcheck disable=SC2016 # envsubst takes a literal list of var names
render_catalog() {
  echo "==> Rendering catalog (plugins: ${PLUGINS:-<none>})"

  {
    echo "apiVersion: v1"
    echo "kind: ConfigMap"
    echo "metadata:"
    echo "  name: catalog-plugin-config"
    echo "  namespace: ${NAMESPACE}"
    echo "data:"
    echo "  plugins.yaml: |"
    echo "    plugins:"
    local plugin port=50051
    for plugin in ${PLUGINS}; do
      echo "      ${plugin}:"
      echo "        address: localhost:${port}"
      port=$((port + 1))
    done
    echo "---"

    envsubst '${NAMESPACE} ${TAG} ${E2E_IMAGE}' < "${E2E_DIR}/components/catalog/header.yaml"
    port=50051
    for plugin in ${PLUGINS}; do
      export PLUGIN_PORT="${port}"
      envsubst '${NAMESPACE} ${TAG} ${E2E_IMAGE} ${PLUGIN_PORT}' < "${E2E_DIR}/components/catalog/plugin-${plugin}.yaml"
      port=$((port + 1))
    done
    envsubst '${NAMESPACE} ${TAG} ${E2E_IMAGE}' < "${E2E_DIR}/components/catalog/footer.yaml"
  } | kubectl apply -f -
}

# Renders the handbooks and the handbook gateway from the naira chart, so the scenario
# exercises what the chart ships. The chart takes only a digest-pinned image from
# an allowed registry; the image built above is loaded under a tag instead, so its
# reference is swapped after rendering (see components/handbook-sites-values.yaml).
render_handbook_sites() {
  local chart="${REPO_ROOT}/deploy/charts/naira"
  # helm template needs the PostgreSQL subchart in charts/, which is not vendored.
  if ! ls "${chart}"/charts/*.tgz >/dev/null 2>&1; then
    helm dependency build "${chart}" >&2
  fi
  helm template naira "${chart}" --namespace "${NAMESPACE}" \
    -f "${chart}/ci/default-values.yaml" \
    -f "${E2E_DIR}/components/handbook-sites-values.yaml" \
    --set "keycloak.baseUrl=http://keycloak.${NAMESPACE}.svc.cluster.local:8080" \
    --set "keycloak.issuer=http://keycloak.${NAMESPACE}.svc.cluster.local:8080/realms/naira" \
    --show-only templates/handbook-gateway.yaml --show-only templates/handbooks.yaml \
    | sed "s#local/handbook-starter@sha256:[0-9a-f]\{64\}#${E2E_IMAGE}:handbook-starter-${TAG}#"
}

kubectl create namespace "${NAMESPACE}" --dry-run=client -o yaml | kubectl apply -f -
apply "${E2E_DIR}/base/quota.yaml"
apply "${E2E_DIR}/components/keycloak.yaml"
render_catalog

for component in ${COMPONENTS}; do
  if [ "${component}" = "openmetadata" ]; then
    echo "==> Deploying OpenMetadata (Helm) — this is the long pole, 5-9 min"
    helm repo add open-metadata https://helm.open-metadata.org/ --force-update
    helm repo update open-metadata
    apply "${E2E_DIR}/components/openmetadata-secrets.yaml"
    helm upgrade --install openmetadata-dependencies open-metadata/openmetadata-dependencies \
      --version 1.13.5 --namespace "${NAMESPACE}" --values "${E2E_DIR}/components/openmetadata-deps-values.yaml" --wait --timeout 15m
    helm upgrade --install openmetadata open-metadata/openmetadata \
      --version 1.13.5 --namespace "${NAMESPACE}" --values "${E2E_DIR}/components/openmetadata-values.yaml" --wait --timeout 15m
    continue
  fi
  if [ "${component}" = "handbook-sites" ]; then
    echo "==> Deploying the handbooks and the handbook gateway (rendered from the naira chart)"
    render_handbook_sites | kubectl apply -f -
    continue
  fi
  apply "${E2E_DIR}/components/${component}.yaml"
done

# ---------------------------------------------------------------------------
# Readiness. Each rollout status wait only succeeds once the Deployment's own
# readinessProbe passes — no fixed sleeps anywhere in this script.
# ---------------------------------------------------------------------------
echo "==> Waiting for dependency rollouts"
for component in keycloak ${COMPONENTS} catalog; do
  if [ "${component}" = "handbook-sites" ]; then
    # The Deployments are the gateway and one per handbook, named by the chart.
    for deployment in deploy/handbook-gateway $(kubectl -n "${NAMESPACE}" get deploy -l app.kubernetes.io/component=handbook -o name); do
      kubectl -n "${NAMESPACE}" rollout status "${deployment}" \
        --timeout="$(component_wait_timeout "${component}")"
    done
    continue
  fi
  kubectl -n "${NAMESPACE}" rollout status "deploy/${component}" \
    --timeout="$(component_wait_timeout "${component}")"
done

if [ -d "${SCENARIO_DIR}/seed" ]; then
  echo "==> Seeding starting dataset"
  apply "${SCENARIO_DIR}/seed/seed-job.yaml"
  kubectl -n "${NAMESPACE}" wait --for=condition=complete "job/seed-${NAMESPACE}" --timeout=3m
fi

kubectl -n "${NAMESPACE}" get pods

echo "==> Ready"
echo "ENV_ID=${ENV_ID}"
