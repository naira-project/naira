import { Link } from 'react-router';
import errorsIcon from '../../assets/plugin-errors-icon.svg';
import healthIcon from '../../assets/plugin-health-icon.svg';
import pendingIcon from '../../assets/plugin-pending-icon.svg';
import viewDetailsArrow from '../../assets/plugins-view-details-arrow.svg';
import { usePluginsStatus } from '../../hooks/usePluginOperations';
import type { OperationResource, PluginResource } from '../../lib/catalogApi';
import { formatRelativeTime, friendlySchedule, latestOperationPerPlugin } from '../../lib/utils';
import { Button } from '../ui/button';
import { Card } from '../ui/card';
import { PluginHealthRing } from './PluginHealthRing';

interface PluginHealth {
  percent: number;
  healthy: number;
  total: number;
  pending: number;
  errors: number;
}

function computeHealth(plugins: PluginResource[], operations: OperationResource[]): PluginHealth {
  const latestByPlugin = latestOperationPerPlugin(operations);
  let healthy = 0;
  let pending = 0;
  let errors = 0;
  for (const plugin of plugins) {
    const op = latestByPlugin.get(plugin.name);
    if (op?.error) errors++;
    else if (!op?.done) pending++;
    else healthy++;
  }
  const total = plugins.length;
  return {
    percent: total === 0 ? 0 : Math.round((healthy / total) * 100),
    healthy,
    total,
    pending,
    errors,
  };
}

export function PluginsContainer() {
  const { plugins, operations, loading, runningPlugins } = usePluginsStatus();
  const latestByPlugin = latestOperationPerPlugin(operations);
  const health = computeHealth(plugins, operations);

  return (
    <Card className="flex w-[282px] shrink-0 flex-col items-start justify-between self-stretch overflow-clip border-alice-blue bg-white px-2 py-4 shadow-[0_4px_10px_0_rgba(171,190,209,0.2)]">
      <div className="flex w-full grow flex-col items-start gap-6 text-deep-sapphire">
        <div className="flex w-full items-start justify-between px-2.5 py-1.5">
          <h2 className="whitespace-nowrap text-xl font-bold">Plugins</h2>
          <Button
            asChild
            variant="link"
            className="h-auto gap-0.5 rounded-sm p-0 text-xs font-semibold text-vivid-blue no-underline"
          >
            <Link to="/plugins">
              View details
              <span className="relative size-4 -scale-x-100">
                <img
                  src={viewDetailsArrow}
                  alt=""
                  className="absolute top-[5px] left-[2.06px] max-w-none"
                />
              </span>
            </Link>
          </Button>
        </div>

        <ul className="flex h-[343px] w-full flex-col gap-2.5 overflow-y-auto">
          {plugins.length === 0 && !loading && (
            <li className="py-8 text-center text-sm text-l-gray">No plugins registered.</li>
          )}
          {plugins.map((plugin) => {
            const op = latestByPlugin.get(plugin.name);
            const failed = Boolean(op?.error);
            const lastRun = runningPlugins.has(plugin.name)
              ? 'running'
              : failed
                ? 'failed'
                : op
                  ? formatRelativeTime(op.metadata.createdAt)
                  : 'never';
            return (
              <li
                key={plugin.name}
                className="flex shrink-0 items-start justify-between self-stretch border-b border-inactive-gray px-1"
              >
                <div className="flex min-w-px flex-[1_0_0] flex-col items-start gap-1 self-stretch font-medium">
                  <p className="whitespace-nowrap text-base">{plugin.name}</p>
                  <p className="text-xs text-l-gray">
                    {plugin.schedule ? friendlySchedule(plugin.schedule) : 'Not scheduled'}
                  </p>
                </div>
                <span
                  className={`flex h-[26px] min-w-20 items-center justify-center rounded-[30px] px-6 py-2 text-xs font-semibold whitespace-nowrap ${failed ? 'text-scarlet' : 'text-success-green-100'}`}
                >
                  {lastRun}
                </span>
              </li>
            );
          })}
        </ul>

        <section className="flex w-full grow flex-col items-start justify-center gap-5 overflow-clip rounded-2xl border border-solitude bg-alice-blue px-1 py-2.5">
          <div className="flex h-5 w-full items-center gap-2.5 px-1.5">
            <img src={healthIcon} alt="" className="size-[18px] max-w-none" />
            <h3 className="whitespace-nowrap text-lg font-bold">Plugin Health</h3>
          </div>
          <div className="flex h-[62px] w-full items-start gap-1 pl-2">
            <div className="flex h-full w-[120px] shrink-0 items-center gap-2 py-2">
              <div className="relative flex size-11 shrink-0 items-center justify-center">
                <PluginHealthRing percent={health.percent} />
                <span className="relative text-xs font-medium">{health.percent}%</span>
              </div>
              <div className="flex min-w-px flex-[1_0_0] flex-col justify-center gap-1">
                <p
                  className={`text-sm leading-4 font-semibold ${health.errors > 0 ? 'text-scarlet' : 'text-success-green-100'}`}
                >
                  {health.errors > 0 ? 'Unhealthy' : 'Healthy'}
                </p>
                <p className="text-[10px] leading-4 font-medium text-neutral-grey-blue">
                  {health.healthy}/{health.total} plugins
                </p>
              </div>
            </div>
            <div className="flex h-full w-16 shrink-0 flex-col justify-center gap-2 border-x-[0.5px] border-inactive-gray-divider py-[11px] pr-1.5 pl-2">
              <div className="flex h-6 items-end gap-2">
                <img src={pendingIcon} alt="" className="size-6 max-w-none" />
                <span className="text-sm leading-4 font-medium">{health.pending}</span>
              </div>
              <p className="flex-1 text-[10px] leading-4 font-medium">Pending</p>
            </div>
            <div className="flex h-full min-w-px flex-[1_0_0] flex-col gap-2 py-[11px] pl-1">
              <div className="flex h-6 items-end gap-2">
                <img src={errorsIcon} alt="" className="size-6 max-w-none" />
                <span className="text-sm leading-4 font-medium">{health.errors}</span>
              </div>
              <p className="flex-1 text-[10px] leading-4 font-medium">Errors</p>
            </div>
          </div>
        </section>
      </div>
    </Card>
  );
}
