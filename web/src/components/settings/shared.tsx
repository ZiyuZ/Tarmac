import type { ReactNode } from 'react';
import { Check, Info } from 'lucide-react';
import { useI18n } from '../../i18n';
import { Tooltip, TooltipContent, TooltipTrigger } from '../ui/tooltip';
import type { SectionKey } from '../../hooks/useSystemSettings';

export function SavedPill({ saved, section }: { saved: SectionKey | null; section: SectionKey }) {
  const { t } = useI18n();
  return saved === section ? (
    <span role="status" className="inline-flex shrink-0 items-center gap-1 rounded-full bg-emerald-500/10 px-2 py-0.5 text-[11px] font-medium text-[var(--success-text)] transition-opacity">
      <Check className="h-3 w-3" />
      {t.settings.saved}
    </span>
  ) : null;
}

export function InfoTip({ text }: { text: string }) {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <button
          type="button"
          className="inline-flex items-center text-[var(--text-muted)] transition-colors hover:text-[var(--text-primary)] cursor-help"
          aria-label={text}
        >
          <Info className="h-3.5 w-3.5" />
        </button>
      </TooltipTrigger>
      <TooltipContent className="max-w-xs whitespace-normal leading-relaxed">{text}</TooltipContent>
    </Tooltip>
  );
}

export function SectionHeader({
  icon,
  title,
  desc,
  right,
}: {
  icon: ReactNode;
  title: string;
  desc?: string;
  right?: ReactNode;
}) {
  return (
    <div className="flex min-h-11 items-center justify-between gap-3 bg-[var(--bg-subtle)]/40 px-4 py-2.5">
      <div className="flex items-center gap-2 [&>svg]:shrink-0">
        {icon}
        <div>
          <h2 className="text-xs font-semibold">{title}</h2>
          {desc && <p className="text-[11px] text-[var(--text-muted)]">{desc}</p>}
        </div>
      </div>
      {right}
    </div>
  );
}

/** Row: label (+optional tip) and description on the left, control on the right. */
export function SettingRow({
  label,
  tip,
  desc,
  grow,
  children,
}: {
  label: string;
  tip?: string;
  desc?: string;
  grow?: boolean;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 px-4 py-3">
      <div className={desc ? (grow ? 'min-w-0 flex-auto basis-48' : 'min-w-0 flex-auto basis-60') : undefined}>
        <div className="flex items-center gap-1.5 text-xs font-medium">
          <span>{label}</span>
          {tip && <InfoTip text={tip} />}
        </div>
        {desc && <div className="mt-0.5 text-[11px] text-[var(--text-muted)]">{desc}</div>}
      </div>
      {children}
    </div>
  );
}
