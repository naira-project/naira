import {
  ChartsProvider,
  generateChartsTheme,
  getTheme,
  SnackbarProvider,
} from '@perses-dev/components';
import { DatasourceStoreProvider, VariableProvider } from '@perses-dev/dashboards';
import { PluginRegistry, TimeRangeProvider } from '@perses-dev/plugin-system';
import type { DurationString, TimeRangeValue } from '@perses-dev/spec';
import React from 'react';
import { useOpenMFPContext } from '../../hooks/useOpenMFPContext';
import type { NodeResource } from '../../lib/catalogApi';
import { createDatasourceApi } from './datasourceApi';
import { MetricPanel } from './MetricPanel';
import { panelsForNode } from './panelsForNode';
import { pluginLoader } from './pluginLoader';
import type { PanelConfig } from './types';

const chartsTheme = generateChartsTheme(getTheme('light'), {});

export function PersesDashboard({ node }: { node: NodeResource }) {
  // Metrics are per serving deployment, so only inference endpoints get a dashboard.
  if (node.kind !== 'inference_endpoint') {
    return null;
  }
  return <DashboardPanels panels={panelsForNode(node)} />;
}

function DashboardPanels({ panels }: { panels: PanelConfig[] }) {
  const { token } = useOpenMFPContext();
  const datasourceApi = React.useMemo(() => createDatasourceApi(token), [token]);
  const [timeRange, setTimeRange] = React.useState<TimeRangeValue>({ pastDuration: '6h' });
  const [refreshInterval, setRefreshInterval] = React.useState<DurationString>('0s');

  return (
    <ChartsProvider chartsTheme={chartsTheme}>
      <SnackbarProvider
        anchorOrigin={{ vertical: 'bottom', horizontal: 'right' }}
        variant="default"
      >
        <PluginRegistry
          pluginLoader={pluginLoader}
          defaultPluginKinds={{
            Panel: 'TimeSeriesChart',
            TimeSeriesQuery: 'PrometheusTimeSeriesQuery',
          }}
        >
          <TimeRangeProvider
            timeRange={timeRange}
            refreshInterval={refreshInterval}
            setTimeRange={setTimeRange}
            setRefreshInterval={setRefreshInterval}
          >
            <VariableProvider>
              <DatasourceStoreProvider datasourceApi={datasourceApi}>
                {panels.map(({ title, query }) => (
                  <MetricPanel key={title} title={title} query={query} />
                ))}
              </DatasourceStoreProvider>
            </VariableProvider>
          </TimeRangeProvider>
        </PluginRegistry>
      </SnackbarProvider>
    </ChartsProvider>
  );
}
