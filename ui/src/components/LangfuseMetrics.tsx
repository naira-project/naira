import { AlertCircle, ExternalLink } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { Card, CardContent } from '@/components/ui/card';
import { useCatalogGraph } from '@/hooks/useCatalogGraph';
import type { NodeResource } from '@/lib/catalogApi';
import {
  formatCost,
  formatCount,
  formatLatency,
  formatRelativeTime,
  formatScore,
  formatWindow,
  type LangfuseMetrics as LangfuseMetricsModel,
  langfuseMetricsFromGraph,
} from '@/lib/langfuseMetrics';

interface LangfuseMetricsProps {
  node: NodeResource;
}

/**
 * Langfuse metrics for a node: one card per langfuse_project node it has an
 * observed_by relation to. Renders nothing while loading or when there are none.
 */
export default function LangfuseMetrics({ node }: LangfuseMetricsProps) {
  const { graph, loading, error } = useCatalogGraph({ name: node.name }, 1);
  const scopes = useMemo(() => langfuseMetricsFromGraph(graph, node.name), [graph, node.name]);

  // Before the silent return: a failed request leaves no scopes either.
  if (error) {
    return <p className="text-sm text-red-500">{error}</p>;
  }

  // Silent while loading too, so nothing flashes on a node with no metrics.
  if (loading || scopes.length === 0) {
    return null;
  }

  return (
    <div className="flex flex-col gap-2">
      <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">
        LLM Observability
      </h3>
      <div className="flex flex-col gap-4">
        {scopes.map((scope) => (
          <ScopeCard key={scope.name} scope={scope} />
        ))}
      </div>
    </div>
  );
}

function ScopeCard({ scope }: { scope: LangfuseMetricsModel }) {
  const now = useNow();
  const windowLabel = formatWindow(scope.window);
  const collected = formatRelativeTime(scope.collectedAt, now);
  const staleSince = formatRelativeTime(scope.staleSince, now);

  return (
    <Card>
      <CardContent className="flex flex-col gap-4">
        <div className="flex flex-wrap items-baseline justify-between gap-2">
          <div className="flex flex-wrap items-baseline gap-2">
            <h3 className="text-sm font-semibold text-foreground">{scope.path}</h3>
            {/* The catalog keeps one snapshot, so the header carries the
                window and the age; a number alone cannot be read. */}
            {windowLabel && <span className="text-xs text-muted-foreground">{windowLabel}</span>}
            {collected && (
              <span className="text-xs text-muted-foreground" title={scope.collectedAt}>
                · updated {collected}
              </span>
            )}
          </div>

          {/* Status never rides on color alone — the icon and the word carry it. */}
          {scope.stale && (
            <span
              className="inline-flex items-center gap-1 rounded-full border border-orange-300 bg-orange-50 px-2.5 py-0.5 text-xs font-semibold text-orange-700"
              title={scope.lastError || undefined}
            >
              <AlertCircle size={12} />
              Stale{staleSince ? ` · since ${staleSince}` : ''}
            </span>
          )}
        </div>

        <div className="grid grid-cols-2 gap-4 sm:grid-cols-4">
          <StatTile label="Total cost" value={formatCost(scope.totalCostUsd)} />
          <StatTile
            label="Avg latency"
            value={formatLatency(scope.avgLatency, scope.latencyUnit)}
          />
          <StatTile label="Observations" value={formatCount(scope.observationCount)} />
          <StatTile
            label={scope.scoreName ? scoreLabel(scope.scoreName) : 'Feedback'}
            value={formatScore(scope.scoreMean)}
            detail={detailForScore(scope)}
            // The plugin leaves out score_name both when no score is configured
            // and when the score query failed, so the text names neither.
            emptyText={scope.scoreName ? undefined : 'Score data unavailable'}
          />
        </div>

        {scope.stale && scope.lastError && (
          <p className="text-xs text-muted-foreground">
            Last sync failed: <span className="font-mono">{scope.lastError}</span>
          </p>
        )}

        {scope.tracesUrl && (
          <a
            href={scope.tracesUrl}
            target="_blank"
            rel="noreferrer"
            className="inline-flex w-fit items-center gap-1.5 rounded-md bg-primary px-3 py-1.5 text-sm font-medium text-white transition-opacity hover:opacity-90"
          >
            View traces in Langfuse
            <ExternalLink size={14} />
          </a>
        )}
      </CardContent>
    </Card>
  );
}

/** The current time, updated every minute, the finest step formatRelativeTime shows. */
function useNow(): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const id = setInterval(() => setNow(new Date()), 60_000);
    return () => clearInterval(id);
  }, []);
  return now;
}

/** One metric. A null value renders as "—" with emptyText, not as zero. */
function StatTile({
  label,
  value,
  detail,
  emptyText = 'No data in window',
}: {
  label: string;
  value: string | null;
  detail?: string;
  /** Shown under the dash when value is null. */
  emptyText?: string;
}) {
  return (
    <div className="flex flex-col gap-0.5">
      <span className="text-xs text-muted-foreground">{label}</span>
      <span
        className={
          value === null
            ? 'text-xl font-semibold text-muted-foreground'
            : 'text-xl font-semibold text-foreground'
        }
      >
        {value ?? '—'}
      </span>
      {value === null ? (
        <span className="text-[0.65rem] text-muted-foreground">{emptyText}</span>
      ) : (
        detail && <span className="text-[0.65rem] text-muted-foreground">{detail}</span>
      )}
    </div>
  );
}

/** Turns a Langfuse score name such as "user_feedback" into a tile label. */
function scoreLabel(name: string): string {
  const spaced = name.replace(/[_-]+/g, ' ').trim();
  return spaced.charAt(0).toUpperCase() + spaced.slice(1);
}

function detailForScore(scope: LangfuseMetricsModel): string | undefined {
  const count = formatCount(scope.scoreCount);
  if (!count) {
    return undefined;
  }
  return `${count} ${scope.scoreCount === '1' ? 'rating' : 'ratings'}`;
}
