import { Card } from '../ui/card';

const WIDGET_IDS = ['widget-1', 'widget-2', 'widget-3', 'widget-4'];

export function WidgetsContainer() {
  return (
    <section className="flex items-center gap-2.5 self-stretch">
      {WIDGET_IDS.map((id) => (
        <Card
          key={id}
          className="flex h-[116px] flex-[1_0_0] items-start justify-center gap-3 border-alice-blue bg-white px-4 py-[14px] shadow-[0_4px_10px_0_rgba(171,190,209,0.2)]"
        />
      ))}
    </section>
  );
}
