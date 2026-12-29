#!/usr/bin/env bash
# Prints the scenarios whose components.env sets KIND_FALLBACK=true, one per
# line. With scenario names as arguments, checks only those; without, checks
# every scenario under e2e/. Exits 0 even when none match, and 1 if a
# components.env fails to source.
#
# Usage: kind-fallback-scenarios.sh [SCENARIO...]
set -euo pipefail

E2E_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

scenarios=("$@")
if [ ${#scenarios[@]} -eq 0 ]; then
  for f in "${E2E_DIR}"/*/components.env; do
    scenarios+=("$(basename "$(dirname "${f}")")")
  done
fi

for scenario in "${scenarios[@]}"; do
  env_file="${E2E_DIR}/${scenario}/components.env"
  [ -f "${env_file}" ] || continue
  # Subshell, so one scenario's variables don't leak into the next check.
  # shellcheck source=/dev/null
  if ! value="$(source "${env_file}" && printf '%s' "${KIND_FALLBACK:-}")"; then
    echo "::error::${env_file} failed to source" >&2
    exit 1
  fi
  if [ "${value}" = true ]; then
    echo "${scenario}"
  fi
done
