# Test workspace and cluster registrations

Naira currently provides exactly one hardcoded workspace: `test-workspace`.
It is shared by all authenticated users, who can add, view and edit its cluster
registrations. There is no per-user ownership or workspace management: workspaces
cannot be created, renamed, edited or deleted. Cluster names are case-sensitive
and unique within the workspace.

## API

All routes require a Bearer token:

| Method | Route | Input |
| --- | --- | --- |
| GET | `/v1/workspaces` | Returns only `test-workspace`. |
| GET | `/v1/workspaces/test-workspace` | Returns the fixed workspace ID and name. |
| POST | `/v1/workspaces/{workspaceID}/registrations` | Registration configuration below. |
| GET | `/v1/workspaces/{workspaceID}/registrations` | Lists registrations in the test workspace. |
| GET | `/v1/workspaces/{workspaceID}/registrations/{id}` | Returns one registration. |
| PUT | `/v1/workspaces/{workspaceID}/registrations/{id}` | Rename, replace the uploaded kubeconfig, or update an operator-managed connection. |
| POST | `/v1/workspaces/{workspaceID}/registrations/{id}:test` | Test the saved connection, without a request body. |

`{workspaceID}` must be `test-workspace`; any other ID returns 404. Workspace
creation, update and deletion methods are not supported (405).

### Self-service registration

Open **Workspaces & Clusters** from Overview or the portal navigation. Add a name,
paste or upload a kubeconfig, and optionally select its context by name. The API
endpoint comes from that context. Saving validates configuration offline; use
**Test connection** afterward to check TLS, identity and resource permissions.

All signed-in users can use or replace these credentials in the shared test
workspace. This is a development MVP, not a per-user secret vault.

```json
{
  "name": "production-cluster",
  "kubeconfig": "apiVersion: v1\nkind: Config\ncurrent-context: production\nclusters:\n- name: production\n  cluster:\n    server: https://kubernetes.example.com:6443\nusers:\n- name: reader\n  user:\n    token: example-read-only-token\ncontexts:\n- name: production\n  context:\n    cluster: production\n    user: reader\n",
  "kubernetes": {"context": "production"}
}
```

`kubernetes.context` is optional; otherwise `current-context` is used. Uploads
accept YAML or JSON, up to 512 KiB. The backend retains only the selected context,
cluster and user. Never send `credentialRef` or `kubernetes.apiEndpoint` alongside
an upload. PUT accepts the same input for credential replacement. Send only
`name` to keep the current connection, credentials and last validation result,
even when uploads are disabled.

Kubeconfigs are write-only: responses omit values and references. The UI does not
put them in local/session storage or query/mutation caches and clears its input
when submitting. If replacement fails, paste or upload the kubeconfig again to
retry, or choose **Keep existing credentials** to make a name-only edit.

The backend creates immutable, randomly named Secrets in a dedicated credentials
namespace. Replacement writes a new Secret before updating the registration and
removes the previous managed Secret afterward. Failed registration writes remove
the newly created Secret. Operator-owned Secrets are never modified or deleted.
If removal of the old Secret fails after a successful replacement, the backend
logs the cleanup failure and PUT still returns 204. There is no background orphan
reconciliation yet.

The Helm chart enables uploads by default (`catalog.clusterValidation.uploads.enabled`).
It creates the credentials namespace and grants Naira `get`, `create`, `delete`
only there, without granting writes to Secrets in the application namespace.
The namespace must be reserved for Naira credentials. For non-Helm deployments,
set `CLUSTER_CREDENTIAL_NAMESPACE` and provision equivalent RBAC. An empty setting
disables uploads but leaves operator-managed references available.

Kubernetes Secrets are not encryption by themselves. Enable Kubernetes encryption
at rest, protect backups, and expose the UI/API through HTTPS outside local tests.
Do not upload administrator kubeconfigs; use dedicated read-only credentials.

Upload connection tests reject loopback, unspecified, multicast and link-local
addresses, common metadata addresses and Naira's own Kubernetes API. DNS results
are checked at dial time and pinned for the connection; cross-endpoint redirects
are rejected. Private external clusters remain supported. These checks are not a
network sandbox: operators must restrict backend egress to intended targets.

### Operator-managed registration

Existing operator-approved references remain supported:

```json
{
  "name": "production-cluster",
  "credentialRef": "operator-managed-reference",
  "kubernetes": {
    "apiEndpoint": "https://kubernetes.example.com:6443",
    "context": "production"
  }
}
```

Registrations describe Kubernetes clusters only; there is no `kind` discriminator.
The `kubernetes` connection object is required for explicit operator-managed references.

Cluster IDs and timestamps are generated by the backend. Unknown fields,
including supplied ownership, IDs, fingerprints and validation results, are
rejected. Registration updates cannot change identity or workspace. Changing
connection configuration invalidates the previous validation result. PUT returns
204; GET retrieves the updated record.

Authentication and the fixed workspace scope are checked before accessing
registrations, including direct application-service calls. All valid signed-in
users have the same access; there are no workspace-specific permissions yet.
An unknown workspace or registration returns 404.
Conflicts return 409; invalid input returns 400. API responses omit credential
references and values, and errors do not echo request data. Operator-managed
updates using explicit connection fields require the reference again.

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
read-only kubeconfig whose endpoint is reachable from the catalog pod. Check that
the saved registration starts as PENDING, then click **Test connection** and inspect
the result. Rename the registration without uploading anything and verify that the
result stays visible. Replacing the kubeconfig should reset the status to PENDING.

The test checks the approved credential, selected kubeconfig context and matching
HTTPS endpoint, TLS connectivity, `kube-system` UID, and cluster-wide list access
to namespaces, Deployments and Services. This initial scope is not namespace
filtered. API reads use a limit of one item; responses are not imported into the
Catalog. The overall timeout is 30 seconds and each request is bounded to 8 seconds.

The cluster becomes READY only when all checks succeed. An existing installation
UID is never replaced by a different observed UID. Configuration changes during
a test produce HTTP 409 instead of applying a stale result. Editing a connection
or credential reference resets its status to PENDING and clears the old report.
Changing a credential's value at the same reference requires another manual test;
there is no automatic invalidation or freshness policy yet.

### Operator-approved credentials

Operator-managed credentials use a Kubernetes Secret containing a
self-contained kubeconfig for the external cluster. Authentication requires
exactly one method: an embedded ServiceAccount token, or an embedded client
certificate and private key (`client-certificate-data` and `client-key-data`).
Incomplete pairs, mixed methods and basic authentication are rejected. The target
API verifies the client certificate and applies RBAC to its identity; it need not
be a ServiceAccount. Server CA data verifies the API server, not the client.
Use `kubernetes-secret:namespace/name#key` and set
`CLUSTER_CREDENTIAL_SECRETS` to a JSON object mapping workspace IDs to lists of
exact `namespace/name#key` entries, for example:

```json
{"test-workspace":["idp-system/naira-registry-test-reader-access#kubeconfig"]}
```

No credentials are approved by default. Missing or empty workspace entries deny
access. The workspace comes from the authorized, stored cluster registration;
the store checks the workspace/reference pair before calling the Kubernetes API.
There is no global fallback. Sharing a credential requires explicitly listing it
under each workspace. The former comma-separated configuration is rejected.

### Three separate identities

| Identity | Purpose | Code boundary |
| --- | --- | --- |
| User's verified OIDC issuer and subject | Access to Naira's workspace operations, not Kubernetes credentials. | `keycloak.ClaimsFromContext` → `clusterregistry.Caller` → `CheckAccess` in `clusterregistry/access.go`. |
| Naira backend's ServiceAccount | `get` access to the approved named Secrets in Naira's cluster. | `newNairaSecretClient` in `clusters/naira_secret_client.go` → `SecretKubeconfigSource`. |
| Token or client certificate from the selected kubeconfig context | Authentication and RBAC in the target cluster. | `kubeaccess.newTargetClient` in `plugins/pkg/kubeaccess/client.go`. |

The backend's Secret client uses `rest.InClusterConfig()` at startup. Neither
that identity nor the user's OIDC token is forwarded as target credentials.

### Kubeconfig restrictions

Operator-managed kubeconfigs are limited to 1 MiB; uploads to 512 KiB. Local file references,
external credential/CA files, `exec` commands,
auth providers, impersonation, proxy URLs and disabled TLS verification are
rejected. The endpoint must match the selected server; no local or in-cluster
credential fallback is used for the target connection. Environment proxies are
not used for these direct-access tests.

Certificate/key parsing and matching are checked before network requests. The
target API must trust the client certificate's issuer and accept its validity and
usage. Authentication alone grants no resource permissions. Tests neither issue
nor renew certificates; rotating the Secret requires another manual test.

Every signed-in user in the temporary shared workspace can use every reference
approved for that workspace. The allowlist is an operator trust boundary, not per-user Secret
authorization. Treat approved kubeconfigs as trusted configuration: their targets
must be appropriate for backend network access. Responses never include credentials,
credential references or raw upstream error messages.

For the Helm deployment, configure named Secrets in the release namespace:

```yaml
catalog:
  clusterValidation:
    credentialSecrets:
      test-workspace:
        - name: naira-registry-test-reader-access
          key: kubeconfig
```

The chart sets the allowlist and creates a namespaced Role with only `get` on
those resource names. It neither creates the credential Secrets nor changes their
values. Existing plugin RBAC can already grant wider permissions to the shared
ServiceAccount; the Secret store still enforces its exact workspace-scoped allowlist.

### Code path for a connection test

```text
POST /v1/workspaces/{workspaceID}/registrations/{id}:test
  connectiontest.Service.TestConnection
    read the authorized registration and capture UpdatedAt
    run the probe: KubernetesTester.Test
      load the kubeconfig from a Secret in Naira's cluster
        uploaded kubeconfig  -> ManagedKubeconfigStore
        operator reference   -> SecretKubeconfigSource
      check the target cluster -> kubeaccess.CheckAccess
    derive the final status and check the observed installation UID
    save the report only if the captured UpdatedAt still matches
```

The [service](../catalog/internal/clusterregistry/connectiontest/service.go)
owns authorization and the final report. The [probe](../catalog/internal/clusterregistry/connectiontest/kubernetes_tester.go)
returns evidence without saving it. The target checks run in-process, not via
plugin gRPC or `Collect`.

## Current limitations

- Cluster registrations and edits are in-memory and process-local. They are lost
  on restart and not shared between backend replicas. The fixed workspace is
  always present, even when there are no clusters. This does not satisfy the
  persistence requirement of issue #291.
- Uploaded Secret values survive a backend restart, but the in-memory registration
  pointing to them does not. They are not automatically recovered or garbage-collected.
  Helm uninstall removes the dedicated credentials namespace and its contents.
- Saving performs structural validation only; new registrations remain PENDING
  until a manual test passes. Tests do not schedule discovery or import resources.
- Existing catalog graph, plugin operations and schedules are **not workspace
  scoped** and do not consume these registrations. This feature is not yet
  end-to-end tenant isolation for discovered data.
- This temporary shared workspace is not a tenant isolation or workspace
  authorization implementation. Replacement is supported, but automatic credential
  renewal, revocation, orphan reconciliation and membership management are not.