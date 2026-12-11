import { ArrowLeft, ScrollText } from 'lucide-react';
import { useState } from 'react';
import { useNavigate, useParams } from 'react-router';
import AgentCardDetails, { useAgentCards } from '../components/AgentCardDetails';
import PluginPropertiesPanels from '../components/PluginPropertiesPanels';
import { PersesDashboard } from '../components/perses/PersesDashboard';
import RelatedNodes from '../components/RelatedNodes';
import ReportedBy from '../components/ReportedBy';
import RadarRingBadges from '../components/radar/RadarRingBadges';
import { Button } from '../components/ui/button';
import { relatedNodesConfigForKind } from '../config/detailTabs';
import { findViewpointForKind } from '../config/viewpoints';
import { useCatalogDetail } from '../hooks/useCatalogDetail';
import { useRuntimeConfig } from '../hooks/useRuntimeConfig';
import { useSyncPortalNav } from '../hooks/useSyncPortalNav';
import { endpointLogsUrl } from '../lib/endpointLogs';
import { cn } from '../lib/utils';
import CatalogGraph from './CatalogGraph';

const GRAPH_TAB = 'Graph';
const PROPERTIES_TAB = 'Properties';

/**
 * Generic detail page for any catalog node.
 * Displays:
 * - Node identity (name, kind, path)
 * - Graph tab: relationship graph centred on this node
 * - Properties tab: key-value rendering of the props, one section per plugin
 */
export default function CatalogDetail() {
  const { kind = '', '*': path = '' } = useParams();
  const navigate = useNavigate();
  const decodedKind = decodeURIComponent(kind);
  const decodedPath = decodeURIComponent(path);
  const { node, loading, error } = useCatalogDetail(decodedKind, decodedPath);
  const backPath = findViewpointForKind(decodedKind)?.path;
  useSyncPortalNav(backPath);

  const relatedConfig = relatedNodesConfigForKind(decodedKind);
  const { logs } = useRuntimeConfig();
  const logsUrl = node ? endpointLogsUrl(node, logs) : undefined;
  const agentCards = useAgentCards(node);
  const landingTab = GRAPH_TAB;
  const [activeTab, setActiveTab] = useState<string>(landingTab);

  const tabs = [
    { value: GRAPH_TAB, label: GRAPH_TAB },
    { value: PROPERTIES_TAB, label: PROPERTIES_TAB },
  ];

  // One route serves every kind, so the selected tab can outlive the kind that
  // offered it: a tool opened from a server's Tools tab has no Tools tab.
  const currentTab = tabs.some((tab) => tab.value === activeTab) ? activeTab : landingTab;

  return (
    <div className="flex h-screen overflow-hidden bg-background">
      <div className="flex flex-1 flex-col overflow-hidden">
        {/* Top bar */}
        <header className="flex shrink-0 items-center gap-3 border-b border-gray-200 bg-card px-6 py-3">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => navigate(backPath ? `/catalog/${backPath}` : '/catalog')}
            className="text-muted-foreground hover:bg-gray-100 hover:text-foreground"
          >
            <ArrowLeft size={16} />
            Back to catalog
          </Button>

          <div className="h-5 w-px bg-gray-300" />

          {node && (
            <>
              <span className="rounded-md bg-gray-100 px-2 py-0.5 font-mono text-[0.65rem] font-medium text-muted-foreground">
                {node.kind}
              </span>
              <h1 className="truncate text-sm font-semibold text-foreground" title={node.name}>
                {node.name}
              </h1>
              <ReportedBy node={node} />
            </>
          )}

          {logsUrl && (
            <Button asChild variant="outline" size="sm" className="ml-auto shrink-0">
              <a href={logsUrl} target="_blank" rel="noopener noreferrer">
                <ScrollText size={16} />
                View Logs
              </a>
            </Button>
          )}
        </header>

        <div className="flex-1 overflow-y-auto px-6 py-4">
          {loading && <p className="text-sm text-muted-foreground">Loading…</p>}

          {error && <p className="text-sm text-red-500">{error}</p>}

          {!loading && !error && node && (
            <div className="flex flex-col gap-6">
              {/* Tabs */}
              <div className="flex gap-1 border-b border-gray-200">
                {tabs.map(({ value, label }) => (
                  <Button
                    type="button"
                    key={value}
                    variant="ghost"
                    size="sm"
                    onClick={() => setActiveTab(value)}
                    className={cn(
                      'rounded-none px-4 py-2 text-sm transition-colors',
                      currentTab === value
                        ? 'border-b-2 border-primary font-semibold text-foreground'
                        : 'text-muted-foreground hover:text-foreground',
                    )}
                  >
                    {label}
                  </Button>
                ))}
              </div>

              {/* Tab content */}
              <div>
                {currentTab === GRAPH_TAB && (
                  <CatalogGraph
                    rootNode={{ name: node.name }}
                    toolbarAddon={<RadarRingBadges node={node} />}
                    belowCanvas={agentCards.length > 0 && <AgentCardDetails cards={agentCards} />}
                  />
                )}

                {currentTab === PROPERTIES_TAB && (
                  <div className="flex flex-col gap-6">
                    <PluginPropertiesPanels node={node} />

                    {relatedConfig && <RelatedNodes node={node} config={relatedConfig} />}
                    <PersesDashboard node={node} />
                  </div>
                )}
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
