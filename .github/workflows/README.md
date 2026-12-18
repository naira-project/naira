# CI Workflows

This repository uses [naira-github-workflows](https://github.com/naira-project/naira-github-workflows) for centralized CI logic.

---

## Workflow Summary

| Workflow | Trigger | Primary Goal |
| --- | --- | --- |
| **PR Validation** | PRs/Pushes to `main` | Test code and verify container builds. |
| **Release** | Version tags (`v*`) | Build and publish images to `ghcr.io`. |
| **CodeQL** | PRs/Pushes to `main` and `v*`, weekly | Code scanning (advanced setup, so fork PRs are analyzed too). |

---

## 1. PR Validation (`pr-validation.yml`)

Ensures code quality and buildability. Gatekeeper: `All Checks Passed`.

* **`go-test`**: Runs tests in `catalog/` (Go 1.26, race detector enabled).
* **`container-build-catalog` / `ui**`: Multi-arch build checks (`linux/amd64` + `linux/arm64`, each on a native runner, no QEMU)—push disabled.
* **`changes`**: On PRs, skips jobs for areas the PR doesn't touch (path rules: [`changed-areas.sh`](../scripts/changed-areas.sh)). Pushes to `main` and manual runs check everything.
* **`all-checks`**: Required status check; aggregates results from above jobs. Skipped jobs count as passed; a failed `changes` job fails it.

---

## 2. Release (`release-please.yml`)
 refer to naira-project/naira/.github/workflows/release.md


---
## Test E2E locally

For more information, see: [`e2e/litellm_chatbot_to_catalog_api/README.md`](../../e2e/litellm_chatbot_to_catalog_api/README.md)
(and [`e2e/README.md`](../../e2e/README.md) for the shared component pool
model behind it).
