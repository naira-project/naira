# Local catalog snapshot

A catalog snapshot is a versioned JSON fixture of the catalog API's nodes and relations. It includes node and relation plugin claims, so the UI retains the properties used to render resource details. The snapshot mode is read-only: plugin discovery, plugin runs, and operations endpoints are not registered.

## Export from a catalog

Use a token that can read the catalog API. Do not place the token in the command line or commit it with the fixture. The exporter calls only the paginated `GET /v1/nodes` and `GET /v1/relations` endpoints, follows every `nextPageToken`, and writes the fixture after both collections have been fetched.

```sh
export CATALOG_EXPORT_TOKEN='your-bearer-token'
go run ./catalog/cmd/catalog-snapshot \
  --base-url 'https://demo.example/naira/v1' \
  --output 'catalog/data/demo-snapshot.json'
unset CATALOG_EXPORT_TOKEN
```

The base URL must include `/v1` and any ingress path prefix. The default output path is `catalog/data/demo-snapshot.json`. Treat the resulting file as potentially sensitive if resource properties contain internal information; keep local snapshots out of commits unless the data is explicitly safe to publish.

## Serve the fixture with Tilt

The local Helm values refer to a ConfigMap named `catalog-demo-snapshot`. Tilt creates or updates that ConfigMap from `catalog/data/demo-snapshot.json`, then the chart mounts it into the catalog and sets `CATALOG_SNAPSHOT_FILE=/etc/catalog/snapshot.json`. Export the file before starting Tilt; after replacing the fixture, Tilt refreshes the ConfigMap and restarts the catalog pod.

```sh
tilt up
```

The catalog still uses its configured Keycloak authentication for API requests. In snapshot mode, plugin configuration is not loaded; nodes, relations, and kinds remain available, but plugin and operation routes are omitted. Outside Tilt, set `CATALOG_SNAPSHOT_FILE` directly to the local JSON path when running the catalog.

The export reads nodes and relations in separate API requests, not from a transactional point-in-time view. If the demo catalog changes during export, a relation may reference a node that was removed concurrently; the local catalog rejects snapshots with missing relation endpoints.
