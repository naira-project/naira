#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Naira Project Contributors
# SPDX-License-Identifier: Apache-2.0
#
# Fails when a file of the handbook image contract differs between the starter and
# another handbook in this directory. The starter is the source: change it there,
# then copy the file over.
set -euo pipefail

cd "$(dirname "$0")"

SHARED=(
  .dockerignore
  .vitepress/theme/handbook-footer.ts
  .vitepress/theme/index.ts
  .vitepress/theme/luigi-bridge.ts
  Dockerfile
  docs/public/_naira/assets/bootstrap.js
  docs/public/_naira/bootstrap.html
  nginx.conf
  scripts/write-metadata.mjs
  test/bootstrap.test.mjs
  test/write-metadata.test.mjs
  tsconfig.json
)

status=0
for dir in */; do
  dir=${dir%/}
  [ "$dir" = starter ] && continue
  [ -f "$dir/package.json" ] || continue
  for f in "${SHARED[@]}"; do
    if ! cmp -s "starter/$f" "$dir/$f"; then
      echo "handbook/$dir/$f differs from handbook/starter/$f; copy it from the starter." >&2
      status=1
    fi
  done
done
exit "$status"
