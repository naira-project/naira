#!/usr/bin/env bash
# Builds the images CI installs the chart with, under the names and tag
# values-dev.yaml expects (the chart's appVersion), and loads them into the
# naira-ci kind cluster. One image per plugins/cmd/<name>/, so a new plugin
# needs no edit here. Run from the repository root with test-dependencies/
# checked out. Needs docker, yq, kind and RUNNER_TEMP.
#
#   build-images.sh start  starts the builds in the background and returns.
#   build-images.sh load   waits for them, prints their logs, fails if any
#                          failed, then loads the images into the cluster.
set -euo pipefail
logs="${RUNNER_TEMP:?}/image-builds"

# Runs "$@" detached; writes <job>.log, then <job>.exit when done.
# No fd is left on the caller's output, so a CI step doesn't wait for it.
start_job() {
  local job=$1
  shift
  echo "$job" >> "$logs/jobs"
  {
    set +e
    "$@" > "$logs/$job.log" 2>&1 < /dev/null
    echo $? > "$logs/$job.exit.tmp"
    mv "$logs/$job.exit.tmp" "$logs/$job.exit"
  } > /dev/null 2>&1 < /dev/null &
}

start() {
  mkdir -p "$logs"
  local tag dir name
  tag=$(yq '.appVersion' deploy/charts/naira/Chart.yaml)
  go_images=("naira-catalog:${tag}")
  go_dockerfiles=(catalog/Dockerfile)
  for dir in plugins/cmd/*/; do
    name=$(basename "$dir")
    go_images+=("naira-plugin-${name//_/-}:${tag}")
    go_dockerfiles+=("${dir}Dockerfile")
  done
  # Go images build in sequence: they share BuildKit cache mounts and the CPUs.
  start_job go build_go
  start_job ui docker build --progress=plain -t "naira-ui:${tag}" ui
  start_job portal docker build --progress=plain -t "naira-portal:${tag}" naira-openmfp-portal
  # mcp-mock's ghcr package is private; build it from the pinned checkout.
  start_job mcp-mock docker build --progress=plain -t mcp-mock:ci test-dependencies/images/mcp-mock
  printf '%s\n' "${go_images[@]}" "naira-ui:${tag}" "naira-portal:${tag}" mcp-mock:ci > "$logs/images"
}

build_go() {
  local i
  for i in "${!go_images[@]}"; do
    docker build --progress=plain -t "${go_images[i]}" -f "${go_dockerfiles[i]}" . || return
  done
}

load() {
  local job status failed=0 images
  while read -r job; do
    # A killed wrapper never writes <job>.exit; fail before the job timeout.
    until [[ -f "$logs/$job.exit" ]]; do
      if ((SECONDS >= 1500)); then
        echo "::error::$job image build wrote no exit status within 25m"
        cat "$logs/$job.log"
        exit 1
      fi
      sleep 2
    done
    status=$(<"$logs/$job.exit")
    echo "::group::$job build (exit $status)"
    cat "$logs/$job.log"
    echo "::endgroup::"
    if [[ "$status" != 0 ]]; then
      echo "::error::$job image build failed with exit $status"
      failed=1
    fi
  done < "$logs/jobs"
  [[ "$failed" == 0 ]] || exit 1
  mapfile -t images < "$logs/images"
  kind load docker-image --name naira-ci "${images[@]}"
}

case "${1:-}" in
  start) start ;;
  load) load ;;
  *)
    echo "usage: $0 start|load" >&2
    exit 2
    ;;
esac
