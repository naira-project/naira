#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Naira Project Contributors
# SPDX-License-Identifier: Apache-2.0
#
# Maps changed file paths (one per line on stdin) to the areas pr-validation.yml
# gates its jobs on, and prints them as GitHub step outputs (`<area>=true|false`).
# With --all, marks every area as changed without reading stdin.
#
# Areas: go, shell, ui, chart, install (the kind install test).
# A path matching no rule marks every area: an unknown path must never skip a check.

set -euo pipefail

areas=(go shell ui chart install)
for area in "${areas[@]}"; do
  printf -v "changed_$area" false
done

mark() {
  for area in "$@"; do
    printf -v "changed_$area" true
  done
}

classify() {
  local path=$1
  case "$path" in
    # Shared tooling and this check's own definition.
    .github/workflows/pr-validation.yml | .github/scripts/changed-areas.sh | mise.toml | Taskfile.yml)
      mark "${areas[@]}" ;;
    deploy/* | ct.yaml)
      mark chart install ;;
    *.md) ;;
    *.go | go.mod | go.sum | .golangci.yml | catalog/* | plugins/* | rules/*)
      mark go install ;;
    # Files that shape the UI image's build output or runtime.
    ui/Dockerfile | ui/.dockerignore | ui/docker-entrypoint.sh | ui/nginx.conf.template | \
      ui/index.html | ui/vite.config.ts | ui/package.json | ui/package-lock.json)
      mark ui install ;;
    ui/*)
      mark ui ;;
    naira-openmfp-portal/*)
      mark install ;;
    # Covered by other workflows (e2e.yml, workflow-security) or not built at all.
    docs/* | e2e/* | .github/* | LICENSE | CODEOWNERS | REUSE.toml | Tiltfile | \
      .gitignore | .gitattributes | version.txt | release-please-config.json | .release-please-manifest.json) ;;
    *)
      echo "::notice::Unclassified path '$path' runs every check." >&2
      mark "${areas[@]}" ;;
  esac
  # Independent of the rule above: shellcheck covers every shell script in the repo.
  if [[ "$path" == *.sh || "$path" == *.bash || "$path" == *.ksh ]]; then
    mark shell
  fi
}

if [[ "${1:-}" == "--all" ]]; then
  mark "${areas[@]}"
else
  while IFS= read -r path; do
    [[ -n "$path" ]] && classify "$path"
  done
fi

for area in "${areas[@]}"; do
  var="changed_$area"
  echo "$area=${!var}"
done
