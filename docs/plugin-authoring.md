# Plugin authoring

Plugins return graph data through `pluginapi.CollectResponse`.

## Node IDs

- `kind` must not contain `/`
- `path` may contain `/`

Why: node reads use the route `/v1/nodes/{kind}/*`, so `kind` is one path segment and `path` is the remaining opaque path.

## Current conventions

- Reuse known kinds from `pluginapi/schema.go` when they fit.
- Keep `kind` stable. Changing it changes node identity.
- Use `path` for hierarchy.

## Relations

- `kind` must not contain `/`
- Relation endpoints currently identify links by `kind`, `from`, and `to`.
- `from` and `to` nodes must exist in the same collect response.

## Minimal example

```go
return pluginapi.CollectResponse{
	Nodes: []pluginapi.NodeClaim{
		{
			ID: pluginapi.NodeID{
				Kind: pluginapi.NodeKindModel,
				Path: "fraud-detector",
			},
		},
	},
}, nil
```

## Snapshots & Stale Data

Each execution of a plugin is treated as a single, atomic snapshot. New data is ingested, and all previous data from this plugin not present in the current batch is removed.

## Multi-plugin properties

Multiple plugins can independently report the **same node or relation** (identified by identical `NodeID` or relation `kind`/`from`/`to` triple). The catalog merges their data rather than overwriting it.

**How it works:**

- Each plugin's properties are stored under that plugin's name as a namespace — the catalog never mixes or overwrites another plugin's data.
- The API returns `pluginClaims` as an ordered list of `{ plugin, props }` objects, one per contributing plugin:

  ```json
  {
    "kind": "model",
    "path": "clusterA/deepseek",
    "pluginClaims": [
      { "plugin": "mlflow/clusterA", "props": { "release": "2.34", "token_price": "$10" } },
      { "plugin": "litellm",         "props": { "token_price": "$5" } }
    ]
  }
  ```

## Agents

Agents follow [ADR-014](https://github.com/naira-project/architecture/blob/main/adr/014-agents-catalog-and-discovery.md). Each source reports its own agent node. Agents from different sources are related through shared anchor nodes, never merged.

### Kinds

| Kind | Path | Meaning |
| --- | --- | --- |
| `agent` | `<PATH_PREFIX>/<source-native identifier>` | An agent as declared by one source. |
| `agent_card` | Normalized Agent Card URL, no prefix | An [A2A Agent Card](https://agent2agent.info/docs/concepts/agentcard/) document. Build the ID with `pluginapi.AgentCardNodeID`, so every plugin that knows the URL emits the same node. |

### Relations

| Relation | From | To | Emit when |
| --- | --- | --- | --- |
| `runs_as` | `agent` | `deployment` | the source knows the workload; use the shared `deployment` path `<cluster ID>/<namespace>/<name>` |
| `described_by` | `agent` | `agent_card` | the source carries a card URL |
| `uses_model` | `agent` | `model` | the source declares the model |
| `uses_mcp_server` | `agent` | `mcp_server` | the source declares the MCP server |

Every relation endpoint must be a node in the same collect response. A plugin that emits `described_by` therefore also emits the `agent_card` node, with no properties. It does not need to fetch the card; only an A2A plugin adds the card's content as properties.

### Properties

Shared properties on `agent`, all optional except `name`:

| Property | Meaning |
| --- | --- |
| `name` | Display name of the agent |
| `provider` | Organization or team that provides the agent |
| `version` | Agent version as the source reports it |
| `framework` | Agent framework, for example `crewai` or `langgraph` |
| `endpoint` | URL the agent is reachable at |

Put any other source-specific property in your plugin's claim under its own key.

### Rules

- Declare, do not infer: emit an `agent` only when the source explicitly names an agent (a label, a card, an agent resource or a registry record).
- Never merge or relate agents by name. Two agents are the same agent only when they share a `deployment` or an `agent_card` node.

### Example

```go
card, err := pluginapi.AgentCardNodeID("https://agents.example.com/.well-known/agent-card.json")
if err != nil {
	return pluginapi.CollectResponse{}, fmt.Errorf("building Agent Card node ID: %w", err)
}
agent := pluginapi.NodeID{
	Kind: pluginapi.NodeKindAgent,
	Path: "kagent/default/support-bot",
}
return pluginapi.CollectResponse{
	Nodes: []pluginapi.NodeClaim{
		{
			ID: agent,
			Properties: pluginapi.PropertyMap{
				"name":      "support-bot",
				"framework": "adk",
			},
		},
		{ID: card},
	},
	Relations: []pluginapi.RelationClaim{
		{
			Kind: pluginapi.RelationKindDescribedBy,
			From: agent,
			To:   card,
		},
	},
}, nil
```
