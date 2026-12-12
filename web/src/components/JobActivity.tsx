import { useEffect, useState } from 'react';
import { Activity, AlertTriangle, ChevronDown, PauseCircle } from 'lucide-react';
import { interpolate, useI18n } from '../i18n';
import type { Job, Node } from '../types';
import { formatAge } from '../utils';
import { controllerNow } from '../clock';
import { jobActivity } from './analytics/activity';
import { Popover, PopoverContent, PopoverTrigger } from './ui/popover';

interface Props {
  job: Job;
  node?: Node;
  connected: boolean;
}

export function JobActivity({ job, node, connected }: Props) {
  const {
    t: { activity: t },
    lang,
  } = useI18n();
  const [now, setNow] = useState(controllerNow);
  useEffect(() => {
    const timer = window.setInterval(() => setNow(controllerNow()), 1000);
    return () => window.clearInterval(timer);
  }, []);

  const a = jobActivity(job, node, connected, now);
  const active = a.state === 'cpu' || a.state === 'log' || a.state === 'report';
  const warning = !active && a.state !== 'unknown' && a.state !== 'idle';
  const Icon = a.state === 'stopped' ? PauseCircle : warning ? AlertTriangle : Activity;
  const duration = (s: number) =>
    s < 60 ? `${s}s` : s < 3600 ? `${Math.floor(s / 60)}m` : `${Math.floor(s / 3600)}h`;
  const ago = (s?: number) => formatAge(s, lang);
  const lastReport = a.olderReport === undefined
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
  const details = [
    [t.lastProgress, a.progress === undefined ? t.progressUnknown : ago(a.progress)],
    ...(a.interval ? [[t.interval, duration(a.interval)]] : []),
    [t.heartbeat, ago(a.heartbeat)],
    [t.sample, ago(a.sampled)],
    [t.lastReport, ago(a.report)],
    [t.lastLog, ago(a.log)],
    [t.lastCPU, ago(a.cpu)],
  ];
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          aria-label={t.title}
          className="relative flex max-w-full cursor-pointer flex-wrap items-center gap-x-2 gap-y-0.5 rounded text-left text-[11px] tabular-nums text-[var(--text-muted)] hover:text-[var(--text-primary)]"
        >
          <span
            className={`inline-flex items-center gap-1 font-medium ${active ? 'text-[var(--success-text)]' : warning ? 'text-[var(--warning-text)]' : ''}`}
          >
            <Icon aria-hidden className="h-3 w-3" />
            {activityLabel()}
          </span>
          {a.gpu !== undefined && (
            <span title={t.gpu} className={a.state === 'unchanged' ? '@max-[460px]:hidden' : ''}>GPU {a.gpu}%</span>
          )}
          {active && lastReport && <span>{lastReport}</span>}
          <ChevronDown aria-hidden className="h-3 w-3" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="start" aria-label={t.title} className="w-72 space-y-2 text-xs">
        <div className="font-semibold">{t.title}</div>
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
          <p>{a.progress === undefined ? t.hint : interpolate(t.progressHint, { time: duration(a.warnAfter) })}</p>
          {!a.processSampled && <p>{t.noProcess}</p>}
          {job.gpus > 0 && <p>{t.gpuHint}</p>}
        </div>
      </PopoverContent>
    </Popover>
  );
}
