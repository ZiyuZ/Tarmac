import type { Batch, BatchConfig, BatchPatch, Notifier } from './types';

export function batchConfig(batch: Batch): BatchConfig {
  return {
    ttl_sec: batch.ttl_sec ?? 0,
    project_dir: batch.project_dir ?? '',
    priority: batch.priority ?? 0,
    on_failure: batch.on_failure,
    notify_on: batch.notify_on,
    notifier_ref: batch.notifier_ref ?? '',
    notify_debounce_sec: batch.notify_debounce_sec,
  };
}

export function parseSignedInt(raw: string): number | undefined {
  const trimmed = raw.trim();
  if (!/^[+-]?\d+$/.test(trimmed)) return undefined;
  const value = Number.parseInt(trimmed, 10);
  return Number.isSafeInteger(value) ? value : undefined;
}

export function batchPatch(expected: BatchConfig, draft: BatchConfig): BatchPatch | undefined {
  const changes = Object.entries(draft).filter(([key, value]) => expected[key as keyof BatchConfig] !== value);
  return changes.length ? { expected, ...Object.fromEntries(changes) } : undefined;
}

// Only the first colon separates the channel. A session ID may contain colons.
export function notifierParts(ref: string, notifiers: Notifier[]) {
  const i = ref.indexOf(':');
  const channel = (i === -1 ? ref : ref.slice(0, i)).trim();
  const target = i === -1 ? '' : ref.slice(i + 1);
  const found = notifiers.find(n => n.name === channel && n.enabled);
  return { channel, target, required: !!found?.config.require_target, unavailable: !!channel && !found };
}
