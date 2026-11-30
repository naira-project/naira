#!/usr/bin/env bash
# SPDX-FileCopyrightText: 2026 Naira Project Contributors
# SPDX-License-Identifier: Apache-2.0
#
# Renders the handbook gateway's envoy.yaml for ci/all-fields-values.yaml and has Envoy
# load it (`envoy --mode validate`), with the Envoy image and digest the chart deploys by default.
# render-test.sh checks what the config says; this checks that Envoy accepts it.
# Requires helm, mikefarah yq v4 and docker.
set -euo pipefail
CHART="$(cd "$(dirname "$0")/.." && pwd)"

rendered=$(helm template t "$CHART" --namespace naira -f "$CHART/ci/all-fields-values.yaml")
# The chart's default image: all-fields-values.yaml points at a mirror that does not exist.
image="$(yq '.handbookGateway.image.repository' "$CHART/values.yaml")@$(yq '.handbookGateway.image.digest' "$CHART/values.yaml")"

dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
echo "$rendered" \
  | yq 'select(.kind == "ConfigMap" and .metadata.name == "handbook-gateway") | .data["envoy.yaml"]' >"$dir/envoy.yaml"
[ -s "$dir/envoy.yaml" ] || { echo "no handbook-gateway ConfigMap rendered" >&2; exit 1; }
chmod -R a+rX "$dir"

docker run --rm -v "$dir:/config:ro" "$image" --mode validate -c /config/envoy.yaml
