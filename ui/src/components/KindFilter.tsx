import { ListFilter, Plus, X } from 'lucide-react';
import { useId } from 'react';
import { kindLabel } from '../lib/kindUtils';
import { cn } from '../lib/utils';
import { Button } from './ui/button';

interface KindFilterProps {
  kinds: string[];
  selectedKinds: string[];
  onToggle: (kind: string) => void;
}

/**
 * Toggle chips that filter a table by node kind. A selected kind shows an "x"
 * to remove it from the filter; a deselected kind shows a "+" to add it back.
 */
export default function KindFilter({ kinds, selectedKinds, onToggle }: KindFilterProps) {
  const labelId = useId();
  return (
    <fieldset
      aria-labelledby={labelId}
      className="m-0 flex min-w-0 flex-wrap items-center gap-2 border-0 p-0"
    >
      <span
        id={labelId}
        className="inline-flex items-center gap-1 text-xs font-medium text-muted-foreground"
      >
        <ListFilter className="size-4" />
        Filter by kind
      </span>
      {kinds.map((kind) => {
        const label = kindLabel(kind);
        const selected = selectedKinds.includes(kind);
        return (
          <Button
            type="button"
            key={kind}
            variant="outline"
            size="sm"
            aria-pressed={selected}
            title={selected ? `Hide ${label} entries` : `Show ${label} entries`}
            onClick={() => onToggle(kind)}
            className={cn(
              'rounded-full',
              selected
                ? 'border-primary bg-primary/10 text-primary hover:bg-primary/20 hover:text-primary'
                : 'border-dashed text-muted-foreground',
            )}
          >
            {!selected && <Plus className="size-3.5" />}
            {label}
            {selected && <X className="size-3.5" />}
          </Button>
        );
      })}
    </fieldset>
  );
}
