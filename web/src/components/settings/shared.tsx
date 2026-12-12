import type { ReactNode } from 'react';
import { Check, Info } from 'lucide-react';
import { useI18n } from '../../i18n';
import { Tooltip, TooltipContent, TooltipTrigger } from '../ui/tooltip';
import type { SectionKey } from '../../hooks/useSystemSettings';

export function SavedPill({ saved, section }: { saved: SectionKey | null; section: SectionKey }) {
  const { t } = useI18n();
  return saved === section ? (
    <span className="inline-flex items-center gap-1 rounded-full bg-emerald-500/10 px-2 py-0.5 text-[11px] font-medium text-[var(--success-text)] transition-opacity">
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
  desc: string;
  right?: ReactNode;
}) {
  const body = (
    <>
      {icon}
      <div>
        <h3 className="text-xs font-semibold text-[var(--text-primary)]">{title}</h3>
        <p className="text-[11px] text-[var(--text-muted)]">{desc}</p>
      </div>
    </>
  );
  if (right === undefined) {
    return <div className="flex items-center gap-2 bg-[var(--bg-subtle)]/40 px-4 py-3">{body}</div>;
  }
  return (
    <div className="flex items-center justify-between gap-3 bg-[var(--bg-subtle)]/40 px-4 py-3">
      <div className="flex items-center gap-2">{body}</div>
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
  desc: string;
  grow?: boolean;
  children: ReactNode;
}) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-4 px-4 py-3.5">
      <div className={grow ? 'min-w-0 flex-auto basis-48' : 'min-w-0 flex-auto basis-72'}>
        {tip ? (
          <div className="flex items-center gap-1.5 text-xs font-medium text-[var(--text-primary)]">
            <span>{label}</span>
            <InfoTip text={tip} />
          </div>
        ) : (
          <div className="text-xs font-medium text-[var(--text-primary)]">{label}</div>
        )}
        <div className="text-[11px] text-[var(--text-muted)]">{desc}</div>
      </div>
      {children}
    </div>
  );
}
