# Private workspaces

Any authenticated user can create a workspace. Only its owner can list, read
or delete it. The verified OIDC issuer and subject (`iss`, `sub`) identify the
owner. Names are labels, not identifiers, so two workspaces can have the same name.

## API

All routes require a Bearer token. Missing or invalid tokens return `401`.

| Method | Route | Result |
| --- | --- | --- |
| GET | `/v1/workspaces` | `200` with `{"workspaces": [...]}` ordered by name, then ID. The list is initially empty. |
| POST | `/v1/workspaces` | `201` with the new workspace and its URL in the `Location` header. |
| GET | `/v1/workspaces/{workspaceID}` | `200` with the workspace ID and name. |
| DELETE | `/v1/workspaces/{workspaceID}` | `204` with no response body. |

To create a workspace, send a single JSON object, for example
`{"name":"Development"}`. The request body is limited to 4 KiB. The server
trims surrounding whitespace. The remaining name must be 1–128 bytes long
and contain no control characters. Invalid input or extra fields, including
`id` and `owner`, return `400`.

Example response:

```json
{"id":"af3a70f0-6abc-4e2c-a467-9ba0dd84a77c","name":"Development"}
```

Use the generated ID for reads and deletions. A workspace owned by someone
else and a missing workspace both return `404`.

## Current limitations

Workspaces live in the Catalog process. They are lost on restart and are not
shared between replicas. Use one Catalog replica. Workspaces do not restrict
access to the existing catalog graph, plugin operations or schedules.
