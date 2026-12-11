import { ExternalLink, IdCard } from 'lucide-react';
import { useNavigate } from 'react-router';
import { useCatalogDetail } from '../hooks/useCatalogDetail';
import type { NodeResource } from '../lib/catalogApi';
import PluginPropertiesPanels from './PluginPropertiesPanels';
import { type RelatedNodesConfig, useRelatedNodes } from './RelatedNodes';
import ReportedBy from './ReportedBy';
import { Button } from './ui/button';
import { Card, CardContent } from './ui/card';

// Module-level so its reference is stable for useRelatedNodes.
const DESCRIBED_BY: RelatedNodesConfig = {
  relationKind: 'described_by',
  direction: 'outgoing',
  title: 'Agent Cards',
};

interface AgentCardDetailsProps {
  agent: NodeResource;
}

/**
 * The Agent Cards an agent is described by, each with the card content that
 * plugins reported for it.
 */
export default function AgentCardDetails({ agent }: AgentCardDetailsProps) {
  const { related, loading, error } = useRelatedNodes(agent, DESCRIBED_BY);

  if (loading || error) {
    // The graph above shows the loading state and the error already.
    return null;
  }

  if (related.length === 0) {
    return <p className="text-sm text-muted-foreground">This agent has no Agent Card.</p>;
  }

  return (
    <div className="flex flex-col gap-4">
      {related.map((card) => (
        <AgentCardPanel key={card.name} kind={card.kind} path={card.path} />
      ))}
    </div>
  );
}

function AgentCardPanel({ kind, path }: { kind: string; path: string }) {
  const navigate = useNavigate();
  const { node: card, loading, error } = useCatalogDetail(kind, path);
  const cardUrl = `https://${path}`;

  return (
    <Card className="rounded-[20px] border-gray-200">
      <CardContent className="flex flex-col gap-4 p-5">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div className="flex min-w-0 flex-col gap-1">
            <h2 className="inline-flex items-center gap-2 text-sm font-semibold text-foreground">
              <IdCard size={16} className="text-primary" />
              Agent Card
            </h2>
            <a
              href={cardUrl}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex min-w-0 items-center gap-1 truncate font-mono text-xs text-muted-foreground underline-offset-2 hover:underline"
            >
              {path}
              <ExternalLink size={12} className="shrink-0" />
            </a>
          </div>
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() =>
              navigate(`/catalog/${encodeURIComponent(kind)}/${encodeURIComponent(path)}`)
            }
          >
            Open Agent Card
          </Button>
        </div>

        {loading && <p className="text-sm text-muted-foreground">Loading Agent Card…</p>}
        {error && <p className="text-sm text-red-500">{error}</p>}
        {card && <ReportedBy node={card} />}
        {card && hasContent(card) && <PluginPropertiesPanels node={card} />}
        {card && !hasContent(card) && (
          <p className="text-sm text-muted-foreground">
            No plugin has read the content of this card yet.
          </p>
        )}
      </CardContent>
    </Card>
  );
}

function hasContent(card: NodeResource): boolean {
  return (card.pluginClaims ?? []).some((claim) => Object.keys(claim.props).length > 0);
}
