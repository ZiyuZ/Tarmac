import { ArrowUpRight } from 'lucide-react';
import { interpolate, useI18n } from '../i18n';
import type { GPUInfo } from '../types';
import { Badge } from './ui/badge';

interface NodeGPUProps {
  gpu: GPUInfo;
  onOpenLimit: () => void;
}

export function NodeGPU({ gpu, onOpenLimit }: NodeGPUProps) {
  const { t } = useI18n();
  const percent =
    gpu.memory_total_mb > 0
      ? Math.min(100, (gpu.memory_used_mb / gpu.memory_total_mb) * 100)
      : null;
  const gib = (mb: number) => (mb / 1024).toFixed(1);

  return (
    <div className="space-y-2 rounded-lg border border-[var(--border-hairline)] bg-[var(--bg-canvas)] px-3 py-2.5 text-[11px] tabular-nums text-[var(--text-secondary)]">
      <div className="flex flex-wrap items-center justify-between gap-1.5">
        <div className="flex flex-wrap items-center gap-2">
          <span className="font-mono font-semibold text-[var(--text-muted)]">GPU {gpu.index}</span>
          <span className="text-xs font-medium text-[var(--text-primary)]">{gpu.name}</span>
          {gpu.assigned_job_id && (
            <Badge variant="info" className="font-mono">
              {gpu.assigned_job_id}
            </Badge>
          )}
        </div>
        <span>
          {t.nodes.gpuUtil} {gpu.utilization}%
        </span>
      </div>
      <div className="flex flex-wrap justify-between gap-x-2">
        <span>
          {t.nodes.vram} {gib(gpu.memory_used_mb)} /{' '}
          {percent === null ? '—' : gib(gpu.memory_total_mb)} GiB
          {percent !== null && ` · ${percent.toFixed(1)}%`}
        </span>
        <span>{interpolate(t.nodes.freeVram, { free: gib(gpu.memory_free_mb) })}</span>
      </div>
      {percent !== null && (
        <div className="h-1.5 overflow-hidden rounded-full bg-[var(--border-hairline)]">
          <div
            className={`h-full rounded-full transition-[width] ${gpu.external_busy ? 'bg-amber-500' : 'bg-blue-500'}`}
            style={{ width: `${percent}%` }}
          />
        </div>
      )}
      {(gpu.vram_capacity_pending || gpu.external_busy) && (
        <div className="flex flex-wrap items-center justify-between gap-1 text-[var(--warning-text)]">
          <span>{gpu.vram_capacity_pending ? t.waiting.vram_capacity : t.nodes.externalVramTip}</span>
          <button
            type="button"
            onClick={onOpenLimit}
            className="inline-flex cursor-pointer items-center gap-0.5 font-medium underline-offset-2 hover:underline"
          >
            {t.nodes.adjustLimit}
            <ArrowUpRight className="h-3.5 w-3.5" />
          </button>
        </div>
      )}
    </div>
  );
}
