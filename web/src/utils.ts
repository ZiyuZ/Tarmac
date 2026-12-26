import { controllerNow } from './clock.ts';
import type { Job, JobStatus } from './types';

export function canCancelJob(status: JobStatus): boolean {
  return status === 'queued' || status === 'syncing' || status === 'running';
}

export function canRestartJob(job: Pick<Job, 'status' | 'execution_id'>): boolean {
  return (
    job.status === 'syncing' ||
    job.status === 'running' ||
    job.status === 'collecting' ||
    (job.status === 'queued' && Boolean(job.execution_id))
  );
}

export function isTerminalStatus(status: JobStatus): boolean {
  return (
    status === 'succeeded' ||
    status === 'failed' ||
    status === 'cancelled' ||
    status === 'blocked'
  );
}

export function formatDuration(startedAt?: number, finishedAt?: number, nowSec?: number): string {
  if (!startedAt) return '—';
  const end = finishedAt && finishedAt > 0 ? finishedAt : (nowSec ?? controllerNow());
  if (end === undefined || end < startedAt) return '—';
  const diff = end - startedAt;
  if (diff < 60) return `${diff}s`;
  const m = Math.floor(diff / 60);
  const s = diff % 60;
  if (m < 60) return `${m}m ${s}s`;
  const h = Math.floor(m / 60);
  const remM = m % 60;
  return `${h}h ${remM}m`;
}

export function formatRelativeTime(unixSec?: number, lang = 'en'): string {
  if (!unixSec) return '—';
  const now = controllerNow();
  if (now === undefined) return '—';
  return formatAge(Math.max(0, now - unixSec), lang);
}

export function formatAge(diff: number | undefined, lang = 'en'): string {
  if (diff === undefined) return '—';
  if (lang === 'zh-CN') {
    if (diff < 15) return '刚刚';
    if (diff < 60) return `${diff} 秒前`;
    if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`;
    if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`;
    return `${Math.floor(diff / 86400)} 天前`;
  }
  if (diff < 15) return 'just now';
  if (diff < 60) return `${diff}s ago`;
  if (diff < 3600) return `${Math.floor(diff / 60)}m ago`;
  if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`;
  return `${Math.floor(diff / 86400)}d ago`;
}

export function formatTimestamp(unixSec?: number): string {
  if (!unixSec) return '—';
  return new Date(unixSec * 1000).toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
    hour12: false,
  });
}

export function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  const kb = bytes / 1024;
  if (kb < 1024) return `${kb.toFixed(1)} KB`;
  const mb = kb / 1024;
  if (mb < 1024) return `${mb.toFixed(1)} MB`;
  return `${(mb / 1024).toFixed(2)} GB`;
}

// Match the worker's exit status. Text such as a path containing "137" or
// the word "room" cannot establish the cause of a failure.
export function isOOMOrSigkill(job: Job): boolean {
  return job.status === 'failed' && (job.failure_kind === 'oom_suspected' || (!job.failure_kind && job.exit_code === 137));
}

export function isWriteRestricted(job: Job): boolean {
  return job.status === 'failed' && job.failure_kind === 'write_restriction_suspected';
}

// Strip ANSI escape codes and process carriage returns (\r) cleanly for tqdm/rich progress bars.
// eslint-disable-next-line no-control-regex
const ANSI_REGEX = /[\u001b\u009b][[()#;?]*(?:[0-9]{1,4}(?:;[0-9]{0,4})*)?[0-9A-ORZcf-nqry=><~]|\x1b\][^\x07]*(?:\x07|\x1b\\)/g;

export function stripAnsi(input: string): string {
  return input.replace(ANSI_REGEX, '');
}

/**
 * Process raw terminal log chunks into clean display lines,
 * handling `\r` overwrites (tqdm/rich) without flooding lines.
 */
export function processLogLines(rawText: string): string[] {
  const clean = stripAnsi(rawText).replace(/\r\n/g, '\n');
  const lines: string[] = [''];
  for (let i = 0; i < clean.length; i++) {
    const ch = clean[i];
    if (ch === '\n') {
      lines.push('');
    } else if (ch === '\r') {
      // Overwrite current line from start
      lines[lines.length - 1] = '';
    } else {
      lines[lines.length - 1] += ch;
    }
  }
  if (lines.length > 1 && lines[lines.length - 1] === '') {
    lines.pop();
  }
  return lines;
}

export function computeEMA(values: number[], smoothing: number): number[] {
  if (values.length === 0 || smoothing <= 0) return values;
  const alpha = 1 - Math.min(Math.max(smoothing, 0), 0.99);
  const result: number[] = [values[0]];
  for (let i = 1; i < values.length; i++) {
    result.push(alpha * values[i] + (1 - alpha) * result[i - 1]);
  }
  return result;
}

/** Round once so a percentage that reaches 100 carries into the next epoch. */
export function formatEpoch(value: number): string {
  if (!Number.isFinite(value) || value < 0 || Number.isInteger(value)) return String(value);
  const hundredths = Math.round((value + value * Number.EPSILON) * 100);
  const percent = hundredths % 100;
  const whole = Math.floor(hundredths / 100);
  return percent ? `${whole}+${percent}%` : String(whole);
}

/** Format for display only. Keep small nonzero learning rates visible. */
export function formatMetric(v: number, decimals = 4, key?: string): string {
  if (key === 'best_epoch' || key === 'epoch') return formatEpoch(v);
  if (!Number.isFinite(v) || Number.isInteger(v)) return String(v);
  if (Math.abs(v) < 10 ** -decimals) {
    const [coefficient, exponent] = v.toExponential(decimals).split('e');
    return `${Number(coefficient)}e${exponent}`;
  }
  return v.toFixed(decimals);
}

export function errMessage(err: unknown, fallback?: string): string {
  if (err instanceof Error && err.message) return err.message;
  if (typeof err === 'string' && err) return err;
  return fallback ?? String(err);
}

export function formatPriority(priority: number): string {
  return priority > 0 ? `+${priority}` : String(priority);
}

export function parseSignedInt(raw: string): number | undefined {
  const trimmed = raw.trim();
  if (!/^[+-]?\d+$/.test(trimmed)) return undefined;
  const value = Number.parseInt(trimmed, 10);
  return Number.isSafeInteger(value) ? value : undefined;
}

export function parseOptionalSignedInt(raw: string): { value?: number; valid: boolean } {
  if (raw.trim() === '') return { valid: true };
  const value = parseSignedInt(raw);
  return value === undefined ? { valid: false } : { value, valid: true };
}

export function isAwaitingDispatch(job: { status: JobStatus; execution_id?: string }): boolean {
  return job.status === 'queued' && !job.execution_id;
}
