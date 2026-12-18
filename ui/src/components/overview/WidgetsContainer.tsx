import { Link } from 'react-router';
import arrowRight from '../../assets/widget-arrow-right.svg';
import { CATALOG_VIEWPOINTS, type CatalogViewpoint } from '../../config/viewpoints';
import { useNodeCount } from '../../hooks/useNodeCount';
import { Card } from '../ui/card';

type WidgetViewpoint = CatalogViewpoint & { widget: NonNullable<CatalogViewpoint['widget']> };

const WIDGET_VIEWPOINTS = CATALOG_VIEWPOINTS.filter(
  (viewpoint): viewpoint is WidgetViewpoint => viewpoint.widget !== undefined,
).sort((a, b) => a.widget.order - b.widget.order);

//TODO: to be updated with the trend once the issue https://github.com/naira-project/naira/issues/367 is handled.
function WidgetCard({ path, kinds, widget }: WidgetViewpoint) {
  const { count, loading, error } = useNodeCount(kinds);

  return (
    <Card className="flex h-[116px] min-w-px flex-[1_0_0] items-start justify-center gap-3 border-alice-blue bg-white px-4 py-[14px] shadow-[0_4px_10px_0_rgba(171,190,209,0.2)]">
      <div
        className={`flex size-9 shrink-0 items-center justify-center rounded-md ${widget.badgeClassName}`}
      >
        <img src={widget.icon} alt="" className="size-7 max-w-none" />
      </div>
      <div className="flex h-full min-w-px flex-[1_0_0] flex-col items-start gap-[18px] text-deep-sapphire">
        <div className="flex w-full items-start justify-between">
          <h2 className="whitespace-nowrap text-base leading-4 font-semibold">{widget.title}</h2>
          <Link to={`/catalog/${path}`} aria-label={`Browse ${widget.title}`}>
            <img src={arrowRight} alt="" className="size-[22px] max-w-none shrink-0" />
          </Link>
        </div>
        <p className="w-full text-xl leading-4 font-semibold" title={error ?? undefined}>
          {loading || error ? '–' : count}
        </p>
      </div>
    </Card>
  );
}

export function WidgetsContainer() {
  return (
    <section className="flex items-start justify-center gap-2.5 self-stretch">
      {WIDGET_VIEWPOINTS.map((viewpoint) => (
        <WidgetCard key={viewpoint.path} {...viewpoint} />
      ))}
    </section>
  );
}
