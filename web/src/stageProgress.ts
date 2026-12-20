import type { JobProgress } from './types';

export interface StageEta {
  remainingSec: number;
  finishAtMs: number;
  duration: string;
  finishAt: string;
}

export function stageView(p?: JobProgress) {
  if (!p?.stage || p.current == null) return;
  const count = p.total ? `${p.current}/${p.total}` : String(p.current);
  const percent = p.total && p.percent != null
    ? p.current === p.total ? 100 : Math.min(99.9, Number(p.percent.toFixed(1)))
    : undefined;
  return { title: p.stage, count, description: `${p.stage} ${count}`, percent };
}

export function formatEtaDuration(seconds: number): string {
  const s = Math.max(1, Math.round(seconds));
  if (s < 60) return `${s}s`;
  if (s < 600) {
    const m = Math.floor(s / 60);
    const rem = s % 60;
    return rem ? `${m}m ${rem}s` : `${m}m`;
  }
  if (s < 3600) return `${Math.round(s / 60)}m`;
  if (s < 86400) {
    const h = Math.floor(s / 3600);
    const m = Math.round((s % 3600) / 60);
    return m === 60 ? `${h + 1}h` : m ? `${h}h ${m}m` : `${h}h`;
  }
  const d = Math.floor(s / 86400);
  const h = Math.round((s % 86400) / 3600);
  return h === 24 ? `${d + 1}d` : h ? `${d}d ${h}h` : `${d}d`;
}

function pad2(n: number): string {
  return String(n).padStart(2, '0');
}

export function formatFinishTime(finishAtMs: number, wallNowMs = Date.now()): string {
  const finish = new Date(finishAtMs);
  const now = new Date(wallNowMs);
  const hhmm = `${pad2(finish.getHours())}:${pad2(finish.getMinutes())}`;
  const sameDay =
    finish.getFullYear() === now.getFullYear() &&
    finish.getMonth() === now.getMonth() &&
    finish.getDate() === now.getDate();
  if (sameDay) return hhmm;
  return `${pad2(finish.getMonth() + 1)}/${pad2(finish.getDate())} ${hhmm}`;
}

/** Allow three normal reporting intervals before warning or hiding ETA. */
export function progressWarnAfterSec(intervalSec?: number): number {
  return Math.min(3600, Math.max(300, 3 * (intervalSec ?? 0)));
}

export function stageEta(
  p?: JobProgress,
  nowSec?: number,
  connected = true,
  wallNowMs = Date.now(),
): StageEta | undefined {
  if (!connected || !p || !p.stage_eta_sec || p.stage_eta_sec <= 0) return;
  if (p.total == null || p.current == null || p.current >= p.total) return;

  const warnAfter = progressWarnAfterSec(p.interval_sec);
  let remainingSec = p.stage_eta_sec;
  if (nowSec !== undefined && p.advanced_at) {
    const age = Math.max(0, nowSec - p.advanced_at);
    if (age >= warnAfter) return;
    remainingSec = p.stage_eta_sec - age;
  }
  if (remainingSec <= 0) return;

  const finishAtMs = wallNowMs + remainingSec * 1000;
  return {
    remainingSec,
    finishAtMs,
    duration: formatEtaDuration(remainingSec),
    finishAt: formatFinishTime(finishAtMs, wallNowMs),
  };
}
