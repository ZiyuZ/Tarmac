import { interpolate, useI18n } from '../i18n';
import type { Node } from '../types';

function ResourceMeter({ label, value, percent }: { label: string; value: string; percent?: number }) {
  return (
    <div className="contents flex-auto flex-wrap items-center gap-x-2 gap-y-1 @min-[540px]:flex @min-[540px]:content-end">
      <span className="font-medium text-[var(--text-muted)]">{label}</span>
      {percent !== undefined && (
        <div className="h-1.5 min-w-6 flex-1 overflow-hidden rounded-full bg-[var(--border-hairline)] @min-[540px]:order-last @min-[540px]:basis-full">
          <div
            className="h-full rounded-full bg-[var(--meter)] transition-[width]"
            style={{ width: `${Math.min(100, Math.max(0, percent))}%` }}
          />
        </div>
      )}
      <span className="col-start-3 ml-auto text-right font-mono tabular-nums">{value}</span>
    </div>
  );
}

export function NodeResources({ node }: { node: Node }) {
  const { t } = useI18n();
  const {
    cpu_percent: cpu,
    mem_used_mb: used = 0,
    mem_total_mb: memory = 0,
    disk_free_gb: free,
    disk_total_gb: disk = 0,
  } = node;
  if (cpu === undefined && !memory && free === undefined) return null;
  return (
    <div className="grid grid-cols-[auto_minmax(1.5rem,1fr)_auto] items-center gap-2 rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-3 py-2 text-[11px] @min-[540px]:flex @min-[540px]:items-stretch @min-[540px]:gap-4">
      {cpu !== undefined && <ResourceMeter label={t.nodes.cpu} value={`${cpu.toFixed(1)}%`} percent={cpu} />}
      {memory > 0 && (
        <ResourceMeter
          label={t.nodes.ram}
          value={`${(used / 1024).toFixed(1)} / ${(memory / 1024).toFixed(1)} GB`}
          percent={(used / memory) * 100}
        />
      )}
      {free !== undefined && (
        <ResourceMeter
          label={t.nodes.disk}
          value={disk > 0
            ? `${Math.max(0, disk - free).toFixed(1)} / ${disk.toFixed(1)} GB`
            : interpolate(t.nodes.diskFree, { free: free.toFixed(1) })}
          percent={disk > 0 ? ((disk - free) / disk) * 100 : undefined}
        />
      )}
    </div>
  );
}
