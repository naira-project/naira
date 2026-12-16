# langfuse plugin

langfuse plugin reads aggregate LLM metrics — cost, latency and a score — from Langfuse projects into "langfuse\_metrics" nodes, and links each such metrics node to the catalog nodes named in the plugin's config (in "observes" entries). Each metrics node's "traces\_url" property holds the URL of the project's traces in the Langfuse UI.

## Configuration

The plugin reads a YAML config file (re-reading on every collect), which must list Langfuse projects. Langfuse ([https://langfuse.com/docs](https://langfuse.com/docs)) records each run of an LLM application, e.g. one request, as a trace, and groups traces into projects, and each project has its own API key pair; the file must hold that pair for every project the plugin is expected to read.

Under each "projects" entry, the file may list "observes" entries. Each names a catalog node (the observed node) by kind and catalog path, and the plugin links that node to a metrics node of the project. A path may start with {cluster\_id}, which the plugin replaces with the id of the cluster it runs in.

The file holds API secrets, so mount it from a Secret. See sample\_config.yaml for the schema.

## Metrics

For each "projects" entry, the plugin emits one or more metrics nodes:

  - one metrics node per distinct "trace\_name" value among the project's "observes" entries. Its metric properties are computed only from the project's traces with that name.
  - one metrics node for the whole project, if at least one of the project's "observes" entries has no "trace\_name", or if the project has no "observes" entries at all. Its metric properties are computed from all of the project's traces.

For example, a project with "observes" entries for the trace names "a", "a" and "b", plus one entry without a "trace\_name", gets three metrics nodes: one for "a", one for "b" and one for the whole project.

Each "observes" entry relates its observed node to exactly one of these metrics nodes: the one for the entry's "trace\_name", or the whole-project one if the entry has no "trace\_name".

Each collect queries GET /api/public/v2/metrics once per metrics node for cost and latency. If the project sets "score\_name", the collect queries once more, for the mean and count of the Langfuse score with that name (see "score\_name" in sample\_config.yaml).

If reading a metrics node's metrics from Langfuse fails, the plugin does not fail the collect, since that would discard every other project's metrics too. Instead, it emits the node with the metrics it last read successfully for it, and with these properties added: "stale" ("true"), "stale\_since" (when reading first failed) and "last\_error" (the error). The catalog replaces all of a plugin's claims on every collect, so without this the node would have no metrics until a read succeeds again. If no read has succeeded yet, the node gets the added properties but no metrics.

## Environment Variables

  - LANGFUSE\_CONFIG\_PATH (optional) - path to the YAML file described above; defaults to /etc/naira/langfuse/config.yaml.

  - LANGFUSE\_HTTP\_TIMEOUT (optional) - per-request timeout for Langfuse API calls; defaults to 10s.

  - LANGFUSE\_KUBECONFIG (optional) - path to a kubeconfig used to resolve the cluster id that {cluster\_id} in "observes" paths stands for; defaults to the in-cluster config.

---
Readme created from Go doc with [goreadme](https://github.com/posener/goreadme)
