import type { CatalogGraphEdge, CatalogGraphNode } from '../hooks/useCatalogGraph';
import { Badge } from './ui/badge';

const sectionLabel =
  'text-[0.65rem] font-semibold uppercase tracking-[0.18em] text-muted-foreground';

type RelationDetailsProps = {
  edge: CatalogGraphEdge;
  nodes: CatalogGraphNode[];
};

export default function RelationDetails({ edge, nodes }: RelationDetailsProps) {
  const nodeLabel = (name: string) => nodes.find((node) => node.name === name)?.label ?? name;
  const claims = [...edge.pluginClaims].sort((left, right) =>
    left.plugin.localeCompare(right.plugin),
  );

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap gap-2">
        <Badge variant="default">{edge.kind}</Badge>
        <Badge variant="outline">{edge.direction}</Badge>
      </div>

      <div>
        <p className={sectionLabel}>From</p>
        <p className="mt-1 break-words font-mono text-xs text-foreground">
          {nodeLabel(edge.fromNode)}
        </p>
      </div>

      <div>
        <p className={sectionLabel}>To</p>
        <p className="mt-1 break-words font-mono text-xs text-foreground">
          {nodeLabel(edge.toNode)}
        </p>
      </div>

      <div>
        <p className={`mb-2 ${sectionLabel}`}>
          Provided by{claims.length > 1 ? ` (${claims.length})` : ''}
        </p>
        {claims.length === 0 ? (
          <p className="text-sm text-muted-foreground">No plugin attribution available.</p>
        ) : (
          <ul className="space-y-2">
            {claims.map((claim) => {
              const entries = Object.entries(claim.props ?? {}).sort(([left], [right]) =>
                left.localeCompare(right),
              );

              return (
                <li key={claim.plugin} className="rounded-lg border border-gray-200 px-3 py-2">
                  <p className="font-mono text-sm font-medium text-foreground">{claim.plugin}</p>
                  {entries.length > 0 && (
                    <dl className="mt-2 space-y-1">
                      {entries.map(([key, value]) => (
                        <div key={key} className="grid grid-cols-[auto_1fr] gap-2 text-xs">
                          <dt className="font-mono text-muted-foreground">{key}</dt>
                          <dd className="break-words font-mono text-foreground">{value}</dd>
                        </div>
                      ))}
                    </dl>
                  )}
                </li>
              );
            })}
          </ul>
        )}
      </div>
    </div>
  );
}
