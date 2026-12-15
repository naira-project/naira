import cronstrue from 'cronstrue';
import { AlertCircle, Play, RefreshCw, X } from 'lucide-react';
import { useState } from 'react';
import { useSearchParams } from 'react-router';
import { PluginErrorModal } from '../components/PluginErrorModal';
import { PluginStatusBadge } from '../components/PluginStatusBadge';
import { Button } from '../components/ui/button';
import { CAN_RUN_PLUGINS, PLATFORM_OBJECT, usePermissions } from '../hooks/usePermissions';
import { usePluginsStatus } from '../hooks/usePluginOperations';
import type { ErrorResource, OperationResource, PluginResource } from '../lib/catalogApi';
import { formatDuration, formatRelativeTime, latestOperationPerPlugin } from '../lib/utils';

const RUN_DENIED_HINT = 'Only operators can run plugins.';

/** Dedicated page for managing plugin ingestion and schedules. */
export default function PluginsPage() {
  const [searchParams] = useSearchParams();
  const only = searchParams.get('only');
  const allowedPlugins = only
    ? only
        .split(',')
        .map((s) => s.trim())
        .filter(Boolean)
    : undefined;

  const {
    plugins,
    operations,
    loading,
    runningPlugins,
    runErrors,
    dismissError,
    refresh,
    runOne,
    runAll,
    runSubset,
  } = usePluginsStatus();
  const visiblePlugins = allowedPlugins
    ? plugins.filter((plugin) => allowedPlugins.includes(plugin.name))
    : plugins;
  const visibleRunActive = visiblePlugins.some((plugin) => runningPlugins.has(plugin.name));
  const permissions = usePermissions(PLATFORM_OBJECT, [CAN_RUN_PLUGINS]);
  const canRun = permissions.has(CAN_RUN_PLUGINS);
  const runDeniedHint = !canRun && !permissions.loading ? RUN_DENIED_HINT : undefined;

  const [selectedError, setSelectedError] = useState<{
    plugin: string;
    error: ErrorResource;
  } | null>(null);

  const handleRunVisible = () => {
    if (allowedPlugins) {
      void runSubset(visiblePlugins.map((plugin) => plugin.name));
    } else {
      void runAll();
    }
  };

  return (
    <div className="flex h-screen overflow-hidden bg-background">
      <div className="flex flex-1 flex-col overflow-hidden">
        {/* Top bar */}
        <header className="flex shrink-0 items-center gap-3 border-b border-gray-200 bg-card px-6 py-3">
          <div>
            <h1 className="text-lg font-semibold text-foreground">Plugins & Ingestion</h1>
            <p className="text-xs text-muted-foreground">
              Run individual plugins or all at once, and inspect their latest status.
            </p>
          </div>
          <div className="flex-1" />
          {runDeniedHint && <span className="text-xs text-muted-foreground">{runDeniedHint}</span>}
          <Button
            type="button"
            variant="ghost"
            size="icon-sm"
            onClick={refresh}
            disabled={loading}
            className="text-gray-500 hover:bg-gray-100 hover:text-gray-700 disabled:cursor-not-allowed"
            title="Refresh status"
            aria-label="Refresh status"
          >
            <RefreshCw size={14} className={loading ? 'animate-spin' : ''} />
          </Button>
          <Button
            type="button"
            onClick={handleRunVisible}
            disabled={!canRun || visibleRunActive || visiblePlugins.length === 0}
            title={runDeniedHint}
            className="bg-primary px-3 py-1.5 text-sm text-white hover:bg-primary/80 disabled:opacity-60"
          >
            <RefreshCw size={14} className={visibleRunActive ? 'animate-spin' : ''} />
            {visibleRunActive
              ? 'Running…'
              : allowedPlugins
                ? 'Run Shown Plugins'
                : 'Run All Plugins'}
          </Button>
        </header>
        <div className="flex-1 overflow-y-auto px-6 py-4">
          {runErrors.length > 0 && (
            <div className="mb-4 space-y-2">
              {runErrors.map((err) => (
                <div
                  key={err.id}
                  className="flex items-start justify-between gap-3 rounded-md border border-red-200 bg-red-50 px-3 py-2 text-sm text-red-600"
                >
                  <span>{err.message}</span>
                  <Button
                    type="button"
                    variant="ghost"
                    size="icon-xs"
                    onClick={() => dismissError(err.id)}
                    className="shrink-0 rounded p-0.5 text-red-500 hover:bg-red-100"
                    aria-label="Dismiss"
                  >
                    <X size={14} />
                  </Button>
                </div>
              ))}
            </div>
          )}
          <StatusTab
            plugins={visiblePlugins}
            operations={operations}
            loading={loading}
            runningPlugins={runningPlugins}
            canRun={canRun}
            runDeniedHint={runDeniedHint}
            onRun={runOne}
            onViewError={(plugin, error) => setSelectedError({ plugin, error })}
          />
        </div>
      </div>
      <PluginErrorModal
        pluginName={selectedError?.plugin ?? ''}
        error={selectedError?.error ?? null}
        onClose={() => setSelectedError(null)}
      />
    </div>
  );
}

interface StatusTabProps {
  plugins: PluginResource[];
  operations: OperationResource[];
  loading: boolean;
  runningPlugins: Set<string>;
  canRun: boolean;
  runDeniedHint?: string;
  onRun: (plugin: string) => void;
  onViewError: (plugin: string, error: ErrorResource) => void;
}

function StatusTab({
  plugins,
  operations,
  loading,
  runningPlugins,
  canRun,
  runDeniedHint,
  onRun,
  onViewError,
}: StatusTabProps) {
  const latestByPlugin = latestOperationPerPlugin(operations);

  if (plugins.length === 0 && !loading) {
    return <p className="py-8 text-center text-sm text-gray-500">No plugins registered.</p>;
  }

  return (
    <table className="w-full table-fixed text-left text-sm">
      <colgroup>
        <col className="w-[20%]" />
        <col className="w-[14%]" />
        <col className="w-[11%]" />
        <col className="w-[15%]" />
        <col className="w-[18%]" />
        <col className="w-[12%]" />
        <col className="w-[10%]" />
      </colgroup>
      <thead>
        <tr className="border-b border-gray-200 text-xs uppercase tracking-wide text-gray-500">
          <th className="py-2 pr-4 font-medium">Plugin</th>
          <th className="py-2 pr-4 font-medium">Last run</th>
          <th className="py-2 pr-4 font-medium">Duration</th>
          <th className="py-2 pr-4 font-medium">Status</th>
          <th className="py-2 pr-4 font-medium">Result</th>
          <th className="py-2 pr-4 font-medium">Schedule</th>
          <th className="py-2 text-right font-medium">Action</th>
        </tr>
      </thead>
      <tbody>
        {plugins.map((plugin) => {
          const op = latestByPlugin.get(plugin.name);
          const running = runningPlugins.has(plugin.name);

          return (
            <tr key={plugin.name} className="border-b border-gray-100 last:border-0">
              <td className="py-3 pr-4 font-medium text-gray-900">{plugin.name}</td>
              <td className="py-3 pr-4 text-gray-500">
                {op ? formatRelativeTime(op.metadata.createdAt) : 'Never'}
              </td>
              <td className="py-3 pr-4 text-gray-500">
                {running ? (
                  <span className="text-xs text-gray-400">—</span>
                ) : op?.metadata.startTime && op?.metadata.endTime ? (
                  formatDuration(op.metadata.startTime, op.metadata.endTime)
                ) : (
                  <span className="text-xs text-gray-400">—</span>
                )}
              </td>
              <td className="py-3 pr-4">
                {running ? (
                  <span className="text-xs text-gray-400">—</span>
                ) : op?.error ? (
                  <Button
                    type="button"
                    variant="destructive"
                    size="sm"
                    onClick={() => {
                      if (op.error) {
                        onViewError(plugin.name, op.error);
                      }
                    }}
                    className="rounded bg-red-50 px-2 py-1 text-xs text-red-700 hover:bg-red-100"
                  >
                    <AlertCircle size={13} />
                    <span>Failed</span>
                    <span className="ml-0.5 underline">Details</span>
                  </Button>
                ) : op ? (
                  <PluginStatusBadge state={op.done ? 'SUCCEEDED' : 'RUNNING'} />
                ) : (
                  <span className="text-xs text-gray-400">Not run yet</span>
                )}
              </td>
              <td className="py-3 pr-4 text-gray-500">
                {running ? (
                  <span className="text-xs text-gray-400">—</span>
                ) : op?.response ? (
                  `${op.response.nodesUpserted} node(s), ${op.response.relationsUpserted} relation(s)`
                ) : (
                  <span className="text-xs text-gray-400">—</span>
                )}
              </td>
              <td className="py-3 pr-4">
                <ScheduleCell schedule={plugin.schedule} />
              </td>
              <td className="py-3 text-right">
                <Button
                  type="button"
                  size="sm"
                  onClick={() => onRun(plugin.name)}
                  disabled={!canRun || running}
                  title={runDeniedHint}
                  className="rounded-md bg-primary px-2.5 py-1.5 text-xs text-white hover:bg-primary/80 disabled:opacity-50"
                >
                  {running ? <RefreshCw size={12} className="animate-spin" /> : <Play size={12} />}
                  {running ? 'Running…' : 'Run'}
                </Button>
              </td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

function ScheduleCell({ schedule }: { schedule: string }) {
  const friendly = schedule ? friendlySchedule(schedule) : 'Not scheduled';

  return (
    <div className="max-w-full" title={schedule || undefined}>
      <span className={friendly === 'Not scheduled' ? 'text-gray-400' : 'text-gray-700'}>
        {friendly}
      </span>
    </div>
  );
}

function friendlySchedule(expression: string): string {
  try {
    return cronstrue.toString(expression, { use24HourTimeFormat: true });
  } catch {
    return 'Custom schedule';
  }
}
