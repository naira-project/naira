#!/usr/bin/env bash
# Starts a background port-forward to a Service and waits up to 30s until
# URL answers. The port-forward keeps running after this script exits.
#
# Usage: port-forward.sh <NAMESPACE> <SERVICE> <PORT> <URL>
set -euo pipefail

if [ $# -ne 4 ]; then
  echo "Usage: $0 <NAMESPACE> <SERVICE> <PORT> <URL>" >&2
  exit 1
fi
namespace="$1" service="$2" port="$3" url="$4"

kubectl -n "${namespace}" port-forward "svc/${service}" "${port}:${port}" >/dev/null &

for _ in $(seq 1 30); do
  if curl -sf "${url}" >/dev/null; then
    exit 0
  fi
  sleep 1
done
echo "::error::${service} not reachable via port-forward after 30s" >&2
exit 1
