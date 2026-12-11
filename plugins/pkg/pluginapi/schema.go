package pluginapi

const (
	NodeKindApplication       = "application"
	NodeKindDataset           = "dataset"
	NodeKindModel             = "model"
	NodeKindDeployment        = "deployment"
	NodeKindService           = "service"
	NodeKindFluxKustomization = "Kustomization.fluxcd"
	NodeKindFluxHelmChart     = "HelmChart.fluxcd"
	NodeKindFluxGitRepository = "GitRepository.fluxcd"
	NodeKindGitRepository     = "git_repository"
	NodeKindOwner             = "owner"
	NodeKindMCPServer         = "mcp_server"
	NodeKindMCPTool           = "mcp_tool"
	NodeKindInferenceEndpoint = "inference_endpoint"
	NodeKindTechRadar         = "tech_radar"
	NodeKindTechRadarEntry    = "tech_radar_entry"
	// NodeKindAgent is an AI agent as declared by one source, see
	// https://github.com/naira-project/architecture/blob/main/adr/014-agents-catalog-and-discovery.md
	NodeKindAgent = "agent"
	// NodeKindAgentCard is an A2A Agent Card document; build its ID with AgentCardNodeID.
	NodeKindAgentCard = "agent_card"
)

const (
	RelationKindTrainedOn    = "trained_on"
	RelationKindUsesModel    = "uses_model"
	RelationKindCalls        = "calls"
	RelationKindSourcedFrom  = "sourced_from"
	RelationKindReferences   = "references"
	RelationKindDescribes    = "describes"
	RelationKindDeployedFrom = "deployed_from"
	RelationKindDerivedFrom  = "derived_from"
	RelationKindOwnedBy      = "owned_by"
	RelationKindExposes      = "exposes"
	RelationKindBuiltFrom    = "built_from"
	RelationKindServesModel  = "serves_model"
	// RelationKindRunsAs links an agent to the workload it runs as.
	RelationKindRunsAs = "runs_as"
	// RelationKindDescribedBy links an agent to its Agent Card.
	RelationKindDescribedBy = "described_by"
	// RelationKindUsesMCPServer links an agent to an MCP server it calls.
	RelationKindUsesMCPServer = "uses_mcp_server"
)
