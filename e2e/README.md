# E2E environments

`e2e/components/` holds every piece any E2E scenario might deploy: `catalog`
(always deployed, with a configurable set of plugin sidecars), `postgres`
(always deployed, catalog's database, also hosts LiteLLM's), `keycloak`
(always deployed, for auth), and opt-in standalone components — `litellm`,
`mlflow`, `llamacpp`, `openmetadata`, `ui`, `portal`, `chatbot1`.

Each scenario is a directory directly under `e2e/` (e.g.
[`litellm_chatbot_to_catalog_api/`](litellm_chatbot_to_catalog_api/README.md))
containing:

- `components.env` — which of the shared components/plugins this scenario
  actually deploys (`COMPONENTS=...`, `PLUGINS=...`), and whether it may fall back
  to kind in CI (`KIND_FALLBACK=true`, see below)
- `seed/` — a Job image that seeds/triggers whatever this scenario's assert
  step needs before it queries the catalog
- `assert/` — the Go tests that verify the scenario, tagged `e2e`
- its own `README.md` with scenario-specific run instructions

`e2e/base/` holds cluster-level prerequisites shared by every scenario:
`kind-config.yaml` and a `ResourceQuota`/`LimitRange` (`quota.yaml`) sized
for the whole component pool — an unused ceiling costs nothing per run, so
it isn't resized per scenario.

`e2e/scripts/create-environment.sh --scenario <name> ...` reads a scenario's
`components.env` and only builds/deploys/waits-on what it lists — see that
script's header comment for the full mechanics. `destroy-environment.sh`
tears down any scenario's environment the same way (it's driven by env-id,
not by scenario). It is for local kind use only; CI deletes the whole
vCluster, or drops the runner with its kind cluster.

Images are published as `${E2E_IMAGE}:<component>-<tag>` — one repository,
component in the tag. `E2E_IMAGE` defaults to `naira-e2e` (fine for
`kind load`). By default the script loads images into kind; `--registry`
pushes them instead for the build host's architecture (`E2E_IMAGE` required,
registry login is the caller's job). `--context <name>` deploys into any kube context instead of
`kind-<cluster-name>`, e.g. a vCluster.

Adding a new scenario means adding a new directory with those four things —
nothing in `e2e/components/` or the scripts needs to change unless the new
scenario needs a component that doesn't exist in the pool yet.

## Kind fallback in CI

CI runs scenarios on a per-run vCluster (`.github/workflows/e2e.yml`). If the
`provision` job fails or times out after approval (Tailscale, vCluster
Platform or EKS is down), the `e2e-kind-fallback` job runs the scenario on a kind cluster on the
runner instead. It never runs when the approval was rejected or the run was
cancelled, and failures inside the `e2e` job don't trigger it: re-run those.

- **Opt-in per scenario.** Only a scenario whose `components.env` sets
  `KIND_FALLBACK=true` falls back, and then always in full. Set it only if
  everything the scenario deploys fits on a standard GitHub runner (4 vCPU,
  16 GB). Scenarios without it report that no E2E ran.
- **Weaker than vCluster.** The run stays red because `provision` failed, and
  the fallback job adds a warning. Kind can't catch registry pulls from GHCR,
  node architecture, or the vCluster Platform proxy.
- **No secrets.** The fallback job has only `contents: read` and loads
  images with `kind load`.
- **Kept working.** `.github/workflows/e2e-kind.yml` runs every scenario with
  `KIND_FALLBACK=true` on kind each Monday, and on PRs that change the kind
  path, a scenario's `components.env`, or `e2e/base` or `e2e/components`.
