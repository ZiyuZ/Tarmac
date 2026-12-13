import { useEffect, useState } from 'react';
import { HardDrive } from 'lucide-react';
import { api } from '../../api';
import { interpolate, useI18n } from '../../i18n';
import { formatStorage, storageSummary } from '../../storage';
import type { StorageSnapshot } from '../../types';
import { formatRelativeTime } from '../../utils';

// Optional readout of an existing measurement. Opening details never starts a scan.
export function StorageReadout({ scope, id }: { scope: 'batch' | 'job'; id: string }) {
  const { t, lang } = useI18n();
  const [rows, setRows] = useState<StorageSnapshot[]>([]);
  useEffect(() => {
    const controller = new AbortController();
    const signal = AbortSignal.any([controller.signal, AbortSignal.timeout(15000)]);
    setRows([]);
    api.storageSnapshots(signal, scope === 'job' ? { job: id } : { batch: id })
      .then(({ snapshots }) => {
        if (!signal.aborted) setRows(snapshots ?? []);
      })
      .catch(() => { /* File browsing remains available without a cached measurement. */ });
    return () => controller.abort();
  }, [scope, id]);

  if (!rows.length) return null;
  return (
    <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-[11px] text-[var(--text-muted)]">
      {rows.map(row => (
        <span key={row.node} className="inline-flex min-w-0 items-center gap-1">
          <HardDrive className="size-3 shrink-0" />
          <span className="truncate">{row.node || t.storage.controller}</span>
          <span className="shrink-0 font-medium tabular-nums text-[var(--text-primary)]">
            {formatStorage(storageSummary(row).sections.jobs)}
          </span>
          <span>· {interpolate(t.storage.scanned, { time: formatRelativeTime(row.scanned_at, lang) })}</span>
        </span>
      ))}
    </div>
  );
}
