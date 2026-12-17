import { useEffect, useState } from 'react';
import { controllerNow } from '../../clock';
import { usePreviewPopover } from '../../hooks/usePreviewPopover';
import { useI18n } from '../../i18n';
import { stageEta, stageView, type StageEta } from '../../stageProgress';
import type { JobProgress } from '../../types';
import { Popover, PopoverContent, PopoverTrigger } from './popover';
import { Hint } from './tooltip';

type Stage = NonNullable<ReturnType<typeof stageView>>;

export function StageBadge({ stage }: { stage: Stage }) {
  return (
    <Hint text={stage.title}>
      <span className="min-w-0 truncate rounded border border-[var(--border-hairline)] bg-[var(--bg-subtle)] px-1.5 py-0.5 text-[11px] font-semibold leading-3.5 text-[var(--text-primary)] tabular-nums">
        {stage.title}
      </span>
    </Hint>
  );
}

export function StageValue({ stage, eta }: { stage: Stage; eta?: StageEta }) {
  const panel = usePreviewPopover();
  const { t } = useI18n();
  if (stage.percent === undefined) {
    return <span className="max-w-[45%] truncate">{stage.count}</span>;
  }
  return (
    <Popover {...panel.root}>
      <PopoverTrigger asChild>
        <button
          type="button"
          {...panel.trigger}
          className="relative -my-1 -mr-1 min-w-[5ch] shrink-0 cursor-pointer rounded px-1 py-1 text-right text-xs font-semibold text-[var(--text-primary)] hover:bg-[var(--bg-hover)] focus-visible:ring-2 focus-visible:ring-[var(--accent)] data-[state=open]:bg-[var(--bg-hover)]"
        >
          {stage.percent}%
        </button>
      </PopoverTrigger>
      <PopoverContent
        {...panel.panel}
        side="top"
        aria-label={stage.title}
        className="w-auto min-w-44 rounded-md px-2.5 py-2 text-xs shadow-md"
      >
        <dl className="space-y-1">
          <div className="flex items-center justify-between gap-4">
            <dt className="text-[var(--text-secondary)]">{t.activity.stageCompleted}</dt>
            <dd className="font-medium tabular-nums">{stage.count}</dd>
          </div>
          {eta && (
            <>
              <div className="flex items-center justify-between gap-4">
                <dt className="text-[var(--text-secondary)]">{t.activity.stageRemaining}</dt>
                <dd className="font-medium tabular-nums">~{eta.duration}</dd>
              </div>
              <div className="flex items-center justify-between gap-4">
                <dt className="text-[var(--text-secondary)]">{t.activity.stageFinishAt}</dt>
                <dd className="font-mono font-medium tabular-nums">{eta.finishAt}</dd>
              </div>
            </>
          )}
        </dl>
      </PopoverContent>
    </Popover>
  );
}

export function ProgressBar({ progress, connected = true }: { progress: JobProgress; connected?: boolean }) {
  const stage = stageView(progress);
  const trackingEta =
    connected &&
    Boolean(progress.stage_eta_sec && progress.stage_eta_sec > 0) &&
    progress.total != null &&
    progress.current != null &&
    progress.current < progress.total;
  const [now, setNow] = useState(controllerNow);
  useEffect(() => {
    if (!trackingEta) return;
    setNow(controllerNow());
    const timer = window.setInterval(() => setNow(controllerNow()), 1000);
    return () => window.clearInterval(timer);
  }, [trackingEta]);

  if (!stage) return null;
  const eta = stageEta(progress, now, connected);
  return (
    <div className="flex min-w-0 items-center gap-2 text-[11px] tabular-nums text-[var(--text-secondary)]">
      <div className="flex min-w-0 max-w-[65%]">
        <StageBadge stage={stage} />
      </div>
      {stage.percent !== undefined && (
        <div
          key={progress.stage_index}
          role="progressbar"
          aria-label={stage.title}
          aria-valuetext={stage.description}
          aria-valuenow={stage.percent}
          className="h-1.5 min-w-8 flex-1 overflow-hidden rounded-full bg-[var(--bg-subtle)] ring-1 ring-inset ring-[var(--border-hairline)]"
        >
          <div
            className="h-full rounded-full bg-[var(--progress)] motion-safe:transition-[width] motion-safe:duration-300"
            style={{ width: `${stage.percent}%` }}
          />
        </div>
      )}
      <StageValue stage={stage} eta={eta} />
      {eta && (
        <span className="shrink-0 whitespace-nowrap font-mono text-[11px] text-[var(--text-muted)]">
          ~{eta.duration}
          <span className="@max-[420px]:hidden"> · {eta.finishAt}</span>
        </span>
      )}
    </div>
  );
}
