import type { NodeResource } from '../lib/catalogApi';
import { nodePlugins } from '../lib/kindUtils';
import { Badge } from './ui/badge';

interface ReportedByProps {
  node: NodeResource;
}

/**
 * Lists every plugin that claimed `node`, including plugins that reported it
 * without properties (for example a plugin that only links an agent to an
 * Agent Card), which the per-plugin property sections leave out.
 */
export default function ReportedBy({ node }: ReportedByProps) {
  const plugins = nodePlugins(node);
  if (plugins.length === 0) {
    return null;
  }

  return (
    <div className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
      <span className="shrink-0">Reported by</span>
      {plugins.map((plugin) => (
        <Badge key={plugin} variant="outline">
          {plugin}
        </Badge>
      ))}
    </div>
  );
}
