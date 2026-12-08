import { Link } from 'react-router';
import errorsIcon from '../../assets/plugin-errors-icon.svg';
import healthIcon from '../../assets/plugin-health-icon.svg';
import healthRing from '../../assets/plugin-health-ring.svg';
import pendingIcon from '../../assets/plugin-pending-icon.svg';
import viewDetailsArrow from '../../assets/plugins-view-details-arrow.svg';
import { Button } from '../ui/button';
import { Card } from '../ui/card';

interface PluginRow {
  name: string;
  version: string;
  lastRun: string;
  failed?: boolean;
}

// TODO: replace with real plugin data once the catalog exposes plugin status.
const PLUGINS: PluginRow[] = [
  { name: 'depl-calls-svc', version: 'v.1.0', lastRun: '2 min ago' },
  { name: 'depl-uses-litellm', version: 'v.1.0', lastRun: 'just now' },
  { name: 'mcp-servers', version: 'v.1.0', lastRun: 'failed', failed: true },
  { name: 'tech-radar', version: 'v.1.0', lastRun: '2 days ago' },
  { name: 'mlflow', version: 'v.1.0', lastRun: '23 h ago' },
  { name: 'litellm', version: 'v.1.0', lastRun: 'just now' },
];

const HEALTH = { percent: 99, healthy: 24, total: 25, pending: 0, errors: 1 };

export function PluginsContainer() {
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

        <ul className="flex h-[343px] w-full flex-col gap-2.5">
          {PLUGINS.map((plugin) => (
            <li
              key={plugin.name}
              className="flex items-start justify-between self-stretch border-b border-inactive-gray px-1"
            >
              <div className="flex min-w-px flex-[1_0_0] flex-col items-start gap-1 self-stretch font-medium">
                <p className="whitespace-nowrap text-base">{plugin.name}</p>
                <p className="text-xs text-l-gray">{plugin.version}</p>
              </div>
              <span
                className={`flex h-[26px] min-w-20 items-center justify-center rounded-[30px] px-6 py-2 text-xs font-semibold whitespace-nowrap ${plugin.failed ? 'text-scarlet' : 'text-success-green-100'}`}
              >
                {plugin.lastRun}
              </span>
            </li>
          ))}
        </ul>

        <section className="flex w-full grow flex-col items-start justify-center gap-5 overflow-clip rounded-2xl border border-solitude bg-alice-blue px-1 py-2.5">
          <div className="flex h-5 w-full items-center gap-2.5 px-1.5">
            <img src={healthIcon} alt="" className="size-[18px] max-w-none" />
            <h3 className="whitespace-nowrap text-lg font-bold">Plugin Health</h3>
          </div>
          <div className="flex h-[62px] w-full items-start gap-1 pl-2">
            <div className="flex h-full w-[120px] shrink-0 items-center gap-2 py-2">
              <div className="relative flex size-11 shrink-0 items-center justify-center">
                <img src={healthRing} alt="" className="absolute inset-0 size-11 max-w-none" />
                <span className="relative text-xs font-medium">{HEALTH.percent}%</span>
              </div>
              <div className="flex min-w-px flex-[1_0_0] flex-col justify-center gap-1">
                <p className="text-sm leading-4 font-semibold text-success-green-100">Healthy</p>
                <p className="text-[10px] leading-4 font-medium text-neutral-grey-blue">
                  {HEALTH.healthy}/{HEALTH.total} plugins
                </p>
              </div>
            </div>
            <div className="flex h-full w-16 shrink-0 flex-col justify-center gap-2 border-x-[0.5px] border-inactive-gray-divider py-[11px] pr-1.5 pl-2">
              <div className="flex h-6 items-end gap-2">
                <img src={pendingIcon} alt="" className="size-6 max-w-none" />
                <span className="text-sm leading-4 font-medium">{HEALTH.pending}</span>
              </div>
              <p className="flex-1 text-[10px] leading-4 font-medium">Pending</p>
            </div>
            <div className="flex h-full min-w-px flex-[1_0_0] flex-col gap-2 py-[11px] pl-1">
              <div className="flex h-6 items-end gap-2">
                <img src={errorsIcon} alt="" className="size-6 max-w-none" />
                <span className="text-sm leading-4 font-medium">{HEALTH.errors}</span>
              </div>
              <p className="flex-1 text-[10px] leading-4 font-medium">Errors</p>
            </div>
          </div>
        </section>
      </div>
    </Card>
  );
}
