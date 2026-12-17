import { usePreviewPopover } from '../hooks/usePreviewPopover';
import { useEffect, useState } from 'react';
import { Activity, AlertTriangle, ChevronDown, Cpu, PauseCircle, Timer } from 'lucide-react';
import { interpolate, useI18n } from '../i18n';
import type { Job, Node } from '../types';
import { formatAge, formatDuration } from '../utils';
import { controllerNow } from '../clock';
import { stageEta, type StageEta } from '../stageProgress';
import { assignedGpuLabel } from './analytics/assignedGpus';
import { jobActivity } from './analytics/activity';
import { targetNode } from './analytics/queue';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';

interface Props {
  job: Job;
  node?: Node;
  connected: boolean;
}

export function JobActivity({ job, node, connected }: Props) {
  const { t } = useI18n();
  const running = job.status === 'running';
  const displayNode = job.assigned_node || targetNode(job);
  const gpuLabel = assignedGpuLabel(job, node);
  const timerClass = !running
    ? ''
    : gpuLabel
      ? 'min-w-16 @max-[425px]/runtime:hidden'
      : 'min-w-16 @max-[320px]/runtime:hidden';
  const [now, setNow] = useState(controllerNow);
  useEffect(() => {
    if (!running) return;
    const timer = window.setInterval(() => setNow(controllerNow()), 1000);
    return () => window.clearInterval(timer);
  }, [running]);

  return (
    <>
      {displayNode && (
        <span className="inline-flex min-w-15 max-w-full shrink-[3] items-center gap-1 font-mono @max-[540px]/runtime:max-w-32">
          <Cpu className="size-3 shrink-0" aria-label={t.jobDetail.nodeAndGpus} />
          <span className="truncate">{displayNode}</span>
        </span>
      )}
      {gpuLabel && (
        <span className="max-w-full shrink-0 truncate @max-[540px]/runtime:max-w-24 @max-[320px]/runtime:hidden">
          {gpuLabel}
        </span>
      )}
      {running && (
        <ActivityPopover
          activity={jobActivity(job, node, connected, now)}
          eta={stageEta(job.progress, now, connected)}
          gpu={job.gpus > 0}
        />
      )}
      {!!job.started_at && (
        <span className={`inline-flex shrink-0 items-center gap-1 tabular-nums ${timerClass}`}>
          <Timer className="size-3" aria-label={t.jobDetail.elapsed} />
          {formatDuration(job.started_at, job.finished_at, now)}
        </span>
      )}
    </>
  );
}

function ActivityPopover({
  activity: a,
  eta,
  gpu,
}: {
  activity: ReturnType<typeof jobActivity>;
  eta?: StageEta;
  gpu: boolean;
}) {
  const {
    t: { activity: t },
    lang,
  } = useI18n();
  const panel = usePreviewPopover();
  const active = a.state === 'cpu' || a.state === 'log' || a.state === 'report';
  const warning = !active && a.state !== 'unknown' && a.state !== 'idle';
  const Icon = a.state === 'stopped' ? PauseCircle : warning ? AlertTriangle : Activity;
  const duration = (s: number) =>
    s < 60 ? `${s}s` : s < 3600 ? `${Math.floor(s / 60)}m` : `${Math.floor(s / 3600)}h`;
  const ago = (s?: number) => formatAge(s, lang);
  const lastReport =
    a.olderReport === undefined
      ? undefined
      : interpolate(t.reportAge, { time: ago(a.olderReport) });
  function activityLabel() {
    if (a.state === 'unchanged' && a.progress !== undefined) {
      return interpolate(t.unchanged, { minutes: Math.floor(a.progress / 60) });
    }
    if (a.state === 'idle') return lastReport ?? t.idle;
    if (a.state === 'quiet') return `${t.quiet} ${duration(a.quietFor ?? 0)}`;
    return t[a.state];
  }
  const label = activityLabel();
  const showLoad = active && a.gpu !== undefined;
  const details = [
    ...(a.gpu !== undefined && !showLoad ? [[t.gpu, `${a.gpu}%`]] : []),
    ...(eta ? [[t.stageEta, `~${eta.duration} (${eta.finishAt})`]] : []),
    [t.lastProgress, a.progress === undefined ? t.progressUnknown : ago(a.progress)],
    ...(a.interval ? [[t.interval, duration(a.interval)]] : []),
    [t.heartbeat, ago(a.heartbeat)],
    [t.sample, ago(a.sampled)],
    [t.lastReport, ago(a.report)],
    [t.lastLog, ago(a.log)],
    [t.lastCPU, ago(a.cpu)],
  ];
  return (
    <Popover {...panel.root}>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={t.title}
          {...panel.trigger}
          className={`relative inline-flex min-w-0 cursor-pointer items-center gap-1 rounded text-left text-[11px] tabular-nums hover:text-[var(--text-primary)] ${showLoad ? 'shrink-0' : ''}`}
        >
          <Icon
            aria-hidden
            className={`size-3 shrink-0 ${active ? 'text-[var(--success-text)]' : warning ? 'text-[var(--warning-text)]' : ''}`}
          />
          {showLoad ? (
            <span className="min-w-13 whitespace-nowrap" aria-label={t.gpu}>
              GPU {a.gpu}%
            </span>
          ) : (
            <span
              className={warning ? 'truncate font-medium text-[var(--warning-text)]' : 'truncate'}
            >
              {label}
            </span>
          )}
          <ChevronDown aria-hidden className="size-3 shrink-0" />
        </button>
      </PopoverTrigger>
      <PopoverContent
        {...panel.panel}
        align="start"
        aria-label={t.title}
        className="w-72 space-y-2 text-xs"
      >
        <div className="flex flex-wrap items-center justify-between gap-1">
          <span className="font-semibold">{t.title}</span>
          <span className="text-[var(--text-secondary)]">{label}</span>
        </div>
        <dl className="space-y-1">
          {details.map(([name, value]) => (
            <div className="flex justify-between gap-2" key={name}>
              <dt className="text-[var(--text-secondary)]">{name}</dt>
              <dd className="tabular-nums">{value}</dd>
            </div>
          ))}
        </dl>
        <div className="space-y-1 border-t border-[var(--border-hairline)] pt-2 text-[11px] leading-relaxed text-[var(--text-secondary)]">
          {a.state === 'stopped' && <p>{t.stoppedHint}</p>}
          {a.state === 'blocked' && <p>{t.blockedHint}</p>}
          <p>
            {a.progress === undefined
              ? t.hint
              : interpolate(t.progressHint, { time: duration(a.warnAfter) })}
          </p>
          {!a.processSampled && <p>{t.noProcess}</p>}
          {gpu && <p>{t.gpuHint}</p>}
        </div>
      </PopoverContent>
    </Popover>
  );
}
