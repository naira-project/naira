import arrowRight from '../../assets/widget-arrow-right.svg';
import { Card } from '../ui/card';
import { CATALOG_VIEWPOINTS, type CatalogViewpoint } from '../../config/viewpoints';
import { Link } from 'react-router';

interface WidgetStats {
  count: number;
  trend: string;
}

// Placeholder numbers until the catalog exposes per-viewpoint counts.
// TODO: Change here when the issue https://github.com/naira-project/naira/issues/367 was handled.
const PLACEHOLDER_STATS: Record<string, WidgetStats> = {
  model: { count: 24, trend: '+17%' },
  mcp: { count: 8, trend: '+9%' },
  inference_endpoints: { count: 12, trend: '+33%' },
  software_catalog: { count: 36, trend: '+12%' },
};

type WidgetViewpoint = CatalogViewpoint & { widget: NonNullable<CatalogViewpoint['widget']> };

const WIDGET_VIEWPOINTS = CATALOG_VIEWPOINTS.filter(
  (viewpoint): viewpoint is WidgetViewpoint => viewpoint.widget !== undefined,
).sort((a, b) => a.widget.order - b.widget.order);

export function WidgetsContainer() {
  return (
    <section className="flex items-start justify-center gap-2.5 self-stretch">
      {WIDGET_VIEWPOINTS.map(({ path, widget }) => {
        const stats = PLACEHOLDER_STATS[path];
        return (
          <Card
            key={path}
            className="flex h-[116px] min-w-px flex-[1_0_0] items-start justify-center gap-3 border-alice-blue bg-white px-4 py-[14px] shadow-[0_4px_10px_0_rgba(171,190,209,0.2)]"
          >
            <div
              className={`flex size-9 shrink-0 items-center justify-center rounded-md ${widget.badgeClassName}`}
            >
              <img src={widget.icon} alt="" className="size-7 max-w-none" />
            </div>
            <div className="flex h-full min-w-px flex-[1_0_0] flex-col items-start gap-[18px] text-deep-sapphire">
              <div className="flex w-full flex-1 items-start justify-between">
                <h2 className="whitespace-nowrap text-base leading-4 font-semibold">
                  {widget.title}
                </h2>
                <Link to={`/catalog/${path}`} aria-label={`Browse ${widget.title}`}>
                  <img src={arrowRight} alt="" className="size-[22px] shrink-0 max-w-none" />
                </Link>
              </div>
              <p className="w-full text-xl leading-4 font-semibold">{stats.count}</p>
              <div className="flex h-4 w-full items-center gap-2.5 text-xs leading-6">
                <div className="flex h-full shrink-0 items-center">
                  <img src={widget.trendIcon} alt="" className="max-w-none" />
                  <span className="text-center font-semibold text-herbal-green">
                    {stats.trend}
                  </span>
                </div>
                <span className="min-w-px flex-1 font-medium text-l-gray">vs. last 7 days</span>
              </div>
            </div>
          </Card>
        );
      })}
    </section>
  );
}
