import { Info } from 'lucide-react';
import { usePreviewPopover } from '../../hooks/usePreviewPopover';
import { Popover, PopoverContent, PopoverTrigger } from './popover';

export function InfoTip({ text, label }: { text: string; label: string }) {
  const preview = usePreviewPopover();
  return (
    <Popover {...preview.root}>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="inline-flex size-6 shrink-0 items-center justify-center text-[var(--text-muted)] transition-colors hover:text-[var(--text-primary)] cursor-help"
          {...preview.trigger}
          aria-label={label}
        >
          <Info className="h-3.5 w-3.5" />
        </button>
      </PopoverTrigger>
      <PopoverContent
        {...preview.panel}
        aria-label={label}
        align="start"
        className="[overflow-wrap:anywhere] text-xs whitespace-pre-line leading-relaxed"
      >
        {text}
      </PopoverContent>
    </Popover>
  );
}
