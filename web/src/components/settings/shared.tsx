import type { ReactNode } from 'react';
import { Check, Info } from 'lucide-react';
import { useI18n } from '../../i18n';
import { usePreviewPopover } from '../../hooks/usePreviewPopover';
import { Popover, PopoverContent, PopoverTrigger } from '../ui/popover';
import type { SectionKey } from '../../hooks/useSystemSettings';

export function SavedPill({ saved, section }: { saved: SectionKey | null; section: SectionKey }) {
  const { t } = useI18n();
  return saved === section ? (
    <span
      role="status"
      className="inline-flex shrink-0 items-center gap-1 rounded-full bg-emerald-500/10 px-2 py-0.5 text-[11px] font-medium text-[var(--success-text)] transition-opacity"
    >
      <Check className="h-3 w-3" />
      {t.settings.saved}
    </span>
  ) : null;
}

export function InfoTip({ text, label }: { text: string; label: string }) {
  const preview = usePreviewPopover();
  return (
    <Popover {...preview.root}>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="inline-flex size-6 items-center justify-center text-[var(--text-muted)] transition-colors hover:text-[var(--text-primary)] cursor-help"
          {...preview.trigger}
          aria-label={label}
        >
          <Info className="h-3.5 w-3.5" />
        </button>
      </PopoverTrigger>
      <PopoverContent
        {...preview.panel}
        align="start"
        className="max-w-xs text-xs whitespace-pre-line leading-relaxed"
      >
        {text}
      </PopoverContent>
    </Popover>
  );
}

export function SectionHeader({
  icon,
  title,
  right,
}: {
  icon: ReactNode;
  title: string;
  right?: ReactNode;
}) {
  return (
    <div className="flex min-h-11 items-center justify-between gap-3 bg-[var(--bg-subtle)]/40 px-4 py-2.5">
      <div className="flex items-center gap-2 [&>svg]:shrink-0">
        {icon}
        <div>
          <h2 className="text-xs font-semibold">{title}</h2>
        </div>
      </div>
      {right}
    </div>
  );
}

/** Show the immediate consequence inline. Keep details in the info panel. */
export function SettingRow({
  label,
  tip,
  desc,
  children,
}: {
  label: string;
  tip?: string;
  desc?: string;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1.5 px-3.5 py-2.5">
      <div className="min-w-min flex-1">
        <div className="flex min-h-6 w-fit items-center gap-1 text-xs font-medium whitespace-nowrap">
          <span>{label}</span>
          {tip && <InfoTip label={label} text={tip} />}
        </div>
        {desc && <p className="text-[11px] leading-4 text-[var(--text-muted)]">{desc}</p>}
      </div>
      {children}
    </div>
  );
}
