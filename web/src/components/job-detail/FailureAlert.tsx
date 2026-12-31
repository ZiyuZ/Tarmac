import { InfoTip } from '../ui/InfoTip';
import { AlertTriangle } from 'lucide-react';
import { useI18n } from '../../i18n';
import type { Job } from '../../types';
import { isOOMOrSigkill, isWriteRestricted } from '../../utils';
import { Alert } from '../ui/alert';
import { Badge } from '../ui/badge';

export function FailureAlert({ job }: { job: Job }) {
  const { t } = useI18n();
  const oom = isOOMOrSigkill(job);
  const writeRestricted = isWriteRestricted(job);
  const disk = job.failure_kind === 'disk_guard';
  const guard = disk || job.failure_kind === 'vram_guard';
  const label = disk ? t.batches.diskGuardBadge : guard ? t.batches.vramGuardBadge : oom ? t.jobDetail.oomBanner : writeRestricted ? t.jobDetail.writeRestrictedBanner : '';
  if (!job.failure_reason && !label) return null;

  return (
    <Alert
      tone={oom || guard ? 'danger' : 'warning'}
      className="flex shrink-0 items-start gap-2.5 rounded-none border-x-0 border-t-0 px-3 py-2 @min-[520px]:px-4"
    >
      <AlertTriangle className="mt-0.5 size-4 shrink-0" />
      <div className="min-w-0 space-y-1 [overflow-wrap:anywhere]">
        <div className="flex flex-wrap items-center gap-2">
          {label && <Badge variant={oom || guard ? 'destructive' : 'warning'}>{label}</Badge>}
          <span className="font-mono">
            {!guard && label && job.exit_code !== undefined
              ? `${t.jobDetail.exitCode} ${job.exit_code}`
              : job.failure_reason}
          </span>
          {(guard || writeRestricted) && (
            <InfoTip
              label={label}
              text={disk ? t.jobDetail.diskGuardHint : guard ? t.jobDetail.vramGuardHint : t.jobDetail.writeRestrictedHint}
            />
          )}
        </div>
      </div>
    </Alert>
  );
}
