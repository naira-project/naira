# Private workspaces and cluster registrations

Any authenticated user can create a workspace. Its owner is the verified OIDC
issuer and subject of the creator. Only that owner can see the workspace and
list, add, edit, test, or remove its cluster registrations. There are no groups,
shared workspaces, or ownership transfers. Cluster names are case-sensitive and
unique within a workspace; workspace names are labels, not identifiers.

## API

All routes require a Bearer token:

| Method | Route | Input |
| --- | --- | --- |
| GET | `/v1/workspaces` | Lists the caller's workspaces. |
| POST | `/v1/workspaces` | Creates a private workspace from `{"name":"Development"}`. |
| GET | `/v1/workspaces/{workspaceID}` | Returns an owned workspace's ID and name. |
| DELETE | `/v1/workspaces/{workspaceID}` | Removes an owned workspace and all its cluster registrations. |
| POST | `/v1/workspaces/{workspaceID}/registrations` | Registration configuration below. |
| GET | `/v1/workspaces/{workspaceID}/registrations` | Lists registrations in the workspace. |
| GET | `/v1/workspaces/{workspaceID}/registrations/{id}` | Returns one registration. |
| PUT | `/v1/workspaces/{workspaceID}/registrations/{id}` | Rename or replace the uploaded kubeconfig. |
| DELETE | `/v1/workspaces/{workspaceID}/registrations/{id}` | Removes a registration. |
| POST | `/v1/workspaces/{workspaceID}/registrations/{id}:test` | Test the saved connection, without a request body. |

Creating a workspace returns `201` with its generated UUID and name; the `Location`
header points to the new resource. Clients cannot set the ID or owner. Unknown
workspaces and workspaces owned by someone else both return `404`. Workspace
renaming is not supported.

### Self-service registration

Open **Workspaces & Clusters** from Overview or the portal navigation. Create or
select a workspace, add a cluster name, and paste or upload a kubeconfig. The API
endpoint comes from the selected context. Invalid upload structure returns `400`
without creating a registration. Otherwise the API saves the registration as
PENDING before checking TLS, identity and resource permissions. The POST normally
returns `201` with READY or FAILED and the report. A failed probe does not undo
registration; use **Test connection** to try again.

Once the authenticated request body has arrived, saving and testing have their
own deadlines and continue if the browser disconnects. Reopen the workspace to
see the saved registration. A test that could not be recorded leaves the
registration available for a manual test. This does not make the in-memory store
survive a Catalog restart.

```json
{
  "name": "production-cluster",
  "kubeconfig": "apiVersion: v1\nkind: Config\ncurrent-context: production\nclusters:\n- name: production\n  cluster:\n    server: https://kubernetes.example.com:6443\nusers:\n- name: reader\n  user:\n    token: example-read-only-token\ncontexts:\n- name: production\n  context:\n    cluster: production\n    user: reader\n",
  "kubernetes": {"context": "production"}
}
```

`kubernetes.context` is optional; otherwise `current-context` is used. Uploads
accept YAML or JSON, up to 512 KiB. The backend retains only the selected context,
cluster and user. The API does not accept `credentialRef` or `kubernetes.apiEndpoint`.
PUT accepts the same input for credential replacement. Send only
`name` to keep the current connection, credentials and last validation result,
even when uploads are disabled.

Kubeconfigs are write-only: responses omit values and references. The UI does not
put them in local/session storage or query/mutation caches and clears its input
when submitting. If replacement fails, paste or upload the kubeconfig again to
retry, or choose **Keep existing credentials** to make a name-only edit.

The backend creates immutable, randomly named Secrets in a dedicated credentials
namespace. Replacement writes a new Secret before updating the registration and
removes the previous managed Secret afterward. Failed registration writes remove
the newly created Secret.
Deleting a workspace removes it and its registrations atomically. Deleting a
workspace or an individual registration returns `204` and attempts to remove the
associated uploaded Secrets. Neither operation deletes resources or revokes
credentials in the target cluster. Secret cleanup has an eight-second budget for
the operation. If cleanup fails after a replacement or deletion has committed,
the backend logs the failure and still returns `204`. There is no background orphan
reconciliation yet.

The Helm chart enables uploads by default (`catalog.clusterValidation.uploads.enabled`).
It creates a namespace reserved for Naira credentials and grants the `catalog`
ServiceAccount `get`, `create` and `delete` on Secrets in that namespace.
Catalog and all plugin sidecars share this account. Only run trusted plugins.
Enabling `depl-uses-litellm` also grants the account cluster-wide `get` and `list`
on Secrets, including uploaded kubeconfigs.

**Disabling uploads or Catalog during a Helm upgrade removes the credentials
namespace and all its Secrets.** Uninstalling the release does the same.

For non-Helm deployments, set `CLUSTER_CREDENTIAL_NAMESPACE` to a dedicated
namespace and provision equivalent RBAC. An empty setting
disables new registrations and connection tests. Workspace management and
name-only edits do not require credential storage.

Kubernetes Secrets are not encryption by themselves. Enable Kubernetes encryption
at rest, protect backups, and expose the UI/API through HTTPS outside local tests.
Do not upload administrator kubeconfigs; use dedicated read-only credentials.

Upload connection tests reject loopback, unspecified, multicast and link-local
addresses, common metadata addresses and Naira's own Kubernetes API. DNS results
are checked at dial time and pinned for the connection; cross-endpoint redirects
are rejected. Private external clusters remain supported. These checks are not a
network sandbox: operators must restrict backend egress to intended targets.

Cluster IDs and timestamps are generated by the backend. Unknown fields,
including supplied ownership, IDs, fingerprints and validation results, are
rejected. Registration updates cannot change identity or workspace. Changing
connection configuration invalidates the previous validation result. PUT returns
204; GET retrieves the updated record.

The application service checks workspace ownership before accessing registrations,
including for direct calls outside HTTP. A registration ID from a different
workspace cannot be used in the caller's own workspace.
Conflicts return 409; invalid input returns 400. API responses omit credential
references and values, and errors do not echo request data.

## Manual connection tests

The `:test` suffix is a custom action on a registration, following the same
convention as `:run` on plugins. It is not a child resource; the old `/test`
route is not supported.

Save the registration through the API, then call its `:test` action. This is a
synchronous, read-only check, not discovery. The API returns HTTP 200 for both a
completed READY result and a completed FAILED result. Results include a check
name, PASS/FAIL, a safe error code and message, and a timestamp. The last result
is saved in memory and returned with the registration.

To try the flow locally, start Naira using the [local development setup](../README.md#local-development).
In **Workspaces & Clusters**, register a separate development cluster using a
read-only kubeconfig whose endpoint is reachable from the catalog pod. Inspect
the initial report and use **Test connection** to run it again. Rename the
registration without uploading anything and verify that the
result stays visible. Replacing the kubeconfig of a verified installation should
keep it READY if the replacement can access the same installation.

The test checks the saved credential, selected kubeconfig context and matching
HTTPS endpoint, TLS connectivity, `kube-system` UID, and cluster-wide list access
to namespaces, Deployments and Services. This initial scope is not namespace
filtered. API reads use a limit of one item; responses are not imported into the
Catalog. The overall timeout is 30 seconds and each request is bounded to 8 seconds.

The cluster becomes READY only when all checks succeed. An existing installation
UID is never replaced by a different observed UID. Configuration changes during
a test produce HTTP 409 instead of applying a stale result.

### Credential rotation

An installation with a known UID must pass the connection checks with the proposed
credential and report the same UID before the change is saved.
On success, the new connection and its READY report are stored together without
changing the workspace or registration ID. A failed check returns `422` with an
`error` and a `validation` report containing safe check results. A concurrent edit
returns `409`; neither failure switches the active reference or overwrites the
saved report. A candidate upload that was not selected is cleaned up.

Changing the connection of a registration that never had a verified UID saves
the new settings as PENDING first, then runs a connection test before returning
`204`. The result is available on GET. If the test fails, the new settings stay
saved and can be tested again.

### Two-cluster acceptance test

Run `bash scripts/test-workspace-clusters.sh` from a fresh checkout with Docker,
kind, kubectl, Python 3 and the project's Go version. It creates two disposable
kind clusters with isolated temporary kubeconfigs and removes both on exit. It
does not use or change the active kubeconfig. The test runs the Catalog HTTP API
with in-memory metadata and a fake Naira-side Secret store; the target API and RBAC
checks are real. It verifies READY on registration, private workspace access, accepted
rotation within a cluster, and rejected rotation to another cluster or to a
credential without Service read permissions. Restart persistence is not covered.

### Three separate identities

| Identity | Purpose | Code boundary |
| --- | --- | --- |
| User's verified OIDC issuer and subject | Access to Naira's workspace operations, not Kubernetes credentials. | `keycloak.ClaimsFromContext` → `clusterregistry.Caller` → `CheckWorkspaceAccess` in `clusterregistry/access.go`. |
| Naira backend's ServiceAccount | Read, create and delete Secrets in the credentials namespace. | `newNairaSecretClient` in `clusters/naira_secret_client.go` → `clusters.ManagedKubeconfigStore`. |
| Token or client certificate from the selected kubeconfig context | Authentication and RBAC in the target cluster. | `kubeaccess.newTargetClient` in `plugins/pkg/kubeaccess/client.go`. |

The backend's Secret client uses `rest.InClusterConfig()` at startup. Neither
that identity nor the user's OIDC token is forwarded as target credentials.

### Kubeconfig restrictions

Local file references,
external credential/CA files, `exec` commands,
auth providers, impersonation, proxy URLs and disabled TLS verification are
rejected. The endpoint must match the selected server; no local or in-cluster
credential fallback is used for the target connection. Environment proxies are
not used for these direct-access tests.

Certificate/key parsing and matching are checked before network requests. The
target API must trust the client certificate's issuer and accept its validity and
usage. Authentication alone grants no resource permissions. Tests neither issue
nor renew certificates.

### Code path for a connection test

```text
POST /v1/workspaces/{workspaceID}/registrations/{id}:test
  connectiontest.Service.TestConnection
    read the authorized registration and capture UpdatedAt
    run the probe: KubernetesTester.ProbeConnection
      load the kubeconfig from a Secret in Naira's cluster -> ManagedKubeconfigStore
      check the target cluster -> kubeaccess.CheckAccess
    derive the final status and check the observed installation UID
    save the report only if the captured UpdatedAt still matches
```

The [service](../catalog/internal/clusterregistry/connectiontest/service.go)
owns authorization and the final report. The [probe](../catalog/internal/clusterregistry/connectiontest/kubernetes_tester.go)
returns evidence without saving it. The target checks run in-process, not via
plugin gRPC or `Collect`.

## Current limitations

- Workspace identities, ownership, and cluster registrations are in-memory and
  process-local. They are lost on restart and not shared between backend replicas.
  Use one Catalog replica. Persistence remains open for issue #291.
- Uploaded Secret values survive a backend restart, but the in-memory registration
  pointing to them does not. They are not automatically recovered or garbage-collected.
- Connection checks do not schedule discovery or import resources.
- Existing catalog graph, plugin operations and schedules are **not workspace
  scoped** and do not consume these registrations. This feature is not yet
  end-to-end tenant isolation for discovered data.
- Automatic credential renewal, revocation, orphan reconciliation and membership
  management are not supported.