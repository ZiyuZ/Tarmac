import type { ReactNode } from 'react';
import { Check } from 'lucide-react';
import { useI18n } from '../../i18n';
import { Badge } from '../ui/badge';
import { InfoTip } from '../ui/InfoTip';
import type { SystemSettings } from '../../types';
import type { SectionKey, UpdateSetting } from '../../hooks/useSystemSettings';

export interface SettingsSectionProps {
  settings: SystemSettings;
  disabled: boolean;
  saved: SectionKey | null;
  update: UpdateSetting;
}

export function SavedPill({ saved, section }: { saved: SectionKey | null; section: SectionKey }) {
  const { t } = useI18n();
  return saved === section ? (
    <Badge variant="success" role="status" className="shrink-0 gap-1">
      <Check className="h-3 w-3" />
      {t.settings.saved}
    </Badge>
  ) : null;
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
