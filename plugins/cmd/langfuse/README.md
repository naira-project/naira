# langfuse plugin

langfuse plugin reads aggregate LLM metrics — cost, latency and a score — from Langfuse projects into metrics nodes, and links each metrics node to the catalog nodes named in the config's observes entries. Each metrics node's traces\_url property holds the URL of the project's traces in the Langfuse UI.

## Configuration

The plugin reads a YAML file, re-read on every collect, that lists Langfuse projects. Langfuse ([https://langfuse.com/docs](https://langfuse.com/docs)) groups the traces it records into projects, and each project has its own API key pair; the file holds that pair for every project the plugin reads.

Under each project, the file lists the plugin's own observes entries. Each names a catalog node, the observed node, by kind and catalog path, and the plugin links that node to a metrics node of the project. A path may start with {cluster\_id}, which the plugin replaces with the id of the cluster it runs in.

The file holds API secrets, so mount it from a Secret. See sample\_config.yaml for the schema.

## Metrics

For each project, the plugin emits one metrics node per distinct trace\_name of its observes entries, or a single one if it has none. A metrics node without a trace name covers all of the project's traces; one with a trace name covers only traces of that name. Each collect queries GET /api/public/v2/metrics per metrics node: once for cost and latency, once for the configured score.

If reading a metrics node's metrics from Langfuse fails, the plugin does not fail the collect, since that would discard every other project's metrics too. Instead, it emits the node with the metrics it last read successfully for it, and with these properties added: stale ("true"), stale\_since (when reading first failed) and last\_error (the error). The catalog replaces all of a plugin's claims on every collect, so without this the node would have no metrics until a read succeeds again. If no read has succeeded yet, the node gets the added properties but no metrics.

## Environment Variables

  - LANGFUSE\_CONFIG\_PATH (optional) - path to the YAML file described above; defaults to /etc/naira/langfuse/config.yaml.

  - LANGFUSE\_HTTP\_TIMEOUT (optional) - per-request timeout for Langfuse API calls; defaults to 10s.

  - LANGFUSE\_KUBECONFIG (optional) - path to a kubeconfig used to resolve the cluster id that {cluster\_id} in observes paths stands for; defaults to the in-cluster config.

---
Readme created from Go doc with [goreadme](https://github.com/posener/goreadme)
