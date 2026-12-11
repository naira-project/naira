import { Layers } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useNavigate } from 'react-router';
import GenericTable from '@/components/GenericTable';
import KindFilter from '../components/KindFilter';
import PluginTabs from '../components/PluginTabs';
import EmptyState from '../components/states/EmptyState';
import PluginSyncState from '../components/states/PluginSyncState';
import { Button } from '../components/ui/button';
import { useCatalogNodesOfKinds } from '../hooks/useCatalogNodes';
import { useKinds } from '../hooks/useKinds';
import { usePluginsStatus } from '../hooks/usePluginOperations';
import { useRelationSummaries } from '../hooks/useRelationSummaries';
import type { NodeResource } from '../lib/catalogApi';
import { derivePlugins, kindLabel } from '../lib/kindUtils';

interface CatalogViewProps {
  viewpointKinds?: string[];
  heading?: string;
  subheading?: string;
  /** Plugins relevant to this viewpoint; used for the empty-state message and its link to /plugins. */
  viewpointPlugins?: string[];
  /** Plugin property columns to show, in order; defaults to all of them. */
  viewpointColumns?: string[];
}
/**
 * Unified catalog view.
 * Focuses on browsing the catalog: kind selector + resource table.
 * Plugin management (run, history, status) lives on its own dedicated page (see PluginsPage).
 */
export default function CatalogView({
  viewpointKinds,
  heading,
  subheading,
  viewpointPlugins,
  viewpointColumns,
}: CatalogViewProps) {
  const navigate = useNavigate();

  const { kinds, kindsLoading, kindsError, refreshKinds } = useKinds(viewpointKinds);

  // Kinds the user filtered out; every other discovered kind is shown.
  const [hiddenKinds, setHiddenKinds] = useState<string[]>([]);
  const selectedKinds = useMemo(
    () => kinds.filter((kind) => !hiddenKinds.includes(kind)),
    [kinds, hiddenKinds],
  );
  const toggleKind = (kind: string) =>
    setHiddenKinds((hidden) =>
      hidden.includes(kind) ? hidden.filter((k) => k !== kind) : [...hidden, kind],
    );

  const { nodes, loading: nodesLoading, error: nodesError } = useCatalogNodesOfKinds(selectedKinds);

  // Per-plugin tab, shown above the table. A plugin whose nodes the kind filter
  // hides has no tab, so its selection no longer applies.
  const [selectedPlugin, setSelectedPlugin] = useState<string | null>(null);
  const plugins = useMemo(() => derivePlugins(nodes), [nodes]);
  const activePlugin = selectedPlugin && plugins.includes(selectedPlugin) ? selectedPlugin : null;
  const filteredNodes = useMemo(
    () =>
      activePlugin
        ? nodes.filter((n) => n.pluginClaims?.some((c) => c.plugin === activePlugin))
        : nodes,
    [nodes, activePlugin],
  );

  // Relation summaries — computed whenever the filtered node set changes
  const { relationSummaries } = useRelationSummaries(filteredNodes);

  // Plugin run operations are used to determine whether the viewpoint has synced.
  const { operations } = usePluginsStatus();

  // Whether a specific viewpoint's plugin(s) have completed at least one successful sync.
  // Distinguishes "never synced" (show PluginSyncState) from "synced, but no data present"
  // (show EmptyState)
  const hasSyncedViewpointPlugin = useMemo(
    () =>
      operations.some(
        (op) =>
          op.done &&
          Boolean(op.response) &&
          (!viewpointPlugins || viewpointPlugins.includes(op.metadata.plugin)),
      ),
    [operations, viewpointPlugins],
  );

  const handleSelect = (node: NodeResource) => {
    navigate(`/catalog/${encodeURIComponent(node.kind)}/${encodeURIComponent(node.path)}`);
  };

  return (
    <div className="flex h-screen overflow-hidden bg-background">
      <div className="flex flex-1 flex-col overflow-hidden">
        <div className="flex flex-1 flex-col overflow-y-auto px-6 py-4">
          {!kindsError && !kindsLoading && kinds.length === 0 ? (
            hasSyncedViewpointPlugin ? (
              <EmptyState />
            ) : (
              <PluginSyncState pluginNames={viewpointPlugins} />
            )
          ) : (
            <div className="mb-6">
              <h1 className="text-xl font-semibold text-foreground">
                {heading ?? 'Catalog Explorer'}
              </h1>
              <p className="mt-1 mb-4 text-sm text-muted-foreground">
                {subheading ?? 'Select a resource kind to browse its entries.'}
              </p>

              {kindsError && (
                <div className="mb-4 flex items-center gap-2 text-sm text-red-500">
                  <span>{kindsError}</span>
                  <Button
                    type="button"
                    variant="link"
                    size="xs"
                    onClick={refreshKinds}
                    className="h-auto p-0 text-sm font-normal text-red-500 underline hover:text-red-500 hover:no-underline"
                  >
                    Retry
                  </Button>
                </div>
              )}

              {!kindsError && kinds.length === 0 && !kindsLoading && (
                <div className="mb-4 flex flex-col items-center gap-2 py-6 text-muted-foreground">
                  <Layers size={32} className="opacity-40" />
                  <p className="text-sm">No kinds available.</p>
                </div>
              )}
            </div>
          )}

          {/* Node table area */}
          {kinds.length > 0 && (
            <div>
              <div className="mb-3 flex items-center gap-2">
                <h2 className="text-sm font-semibold text-foreground">
                  {selectedKinds.map(kindLabel).join(', ') || 'No kind selected'}
                </h2>
                {nodesLoading && <span className="text-xs text-muted-foreground">Loading…</span>}
                {!nodesLoading && !nodesError && (
                  <span className="text-xs text-muted-foreground">
                    ({filteredNodes.length} node{filteredNodes.length !== 1 ? 's' : ''})
                  </span>
                )}
              </div>

              {!nodesLoading && !nodesError && plugins.length > 0 && (
                <div className="mb-4">
                  <PluginTabs
                    plugins={plugins}
                    activePlugin={activePlugin}
                    onSelect={setSelectedPlugin}
                  />
                </div>
              )}

              {nodesError && <p className="text-sm text-red-500">{nodesError}</p>}

              {!nodesLoading && !nodesError && (
                <GenericTable
                  nodes={filteredNodes}
                  kinds={selectedKinds}
                  onSelect={handleSelect}
                  relationSummaries={relationSummaries}
                  columns={viewpointColumns}
                  toolbarAddon={
                    kinds.length > 1 && (
                      <KindFilter
                        kinds={kinds}
                        selectedKinds={selectedKinds}
                        onToggle={toggleKind}
                      />
                    )
                  }
                  emptyText={
                    selectedKinds.length === 0
                      ? 'No kind selected. Select a kind in the filter to see its entries.'
                      : undefined
                  }
                />
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
