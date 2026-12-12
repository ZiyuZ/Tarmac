import type { WorkerLogsResponse } from './types';
import { processLogLines } from './utils.ts';

export interface StructuredLine {
  raw: string;
  time: string;
  level: string;
  logger: string;
  message: string;
  fields: string;
}

export type LogLine = string | StructuredLine;

const singleLine = (s: string) => s.replace(/\r/g, '\\r').replace(/\n/g, '\\n');

// Only opt in explicitly tagged records. Ordinary JSON and malformed records
// remain readable exactly like other terminal output.
export function parseLogLine(raw: string): LogLine {
  if (!raw.startsWith('{') || !raw.includes('"tarmac_log"')) return raw;
  try {
    const v = JSON.parse(raw);
    if (
      v.tarmac_log !== 1 ||
      typeof v.level !== 'string' ||
      typeof v.message !== 'string' ||
      typeof v.logger !== 'string' ||
      typeof v.time !== 'string'
    )
      return raw;
    const time = new Date(v.time).toISOString().slice(11);
    const fields = Object.entries(v.fields ?? {})
      .map(([key, value]) => singleLine(key) + '=' + JSON.stringify(value))
      .join('  ');
    return {
      raw,
      time,
      level: singleLine(v.level),
      logger: singleLine(v.logger),
      message: singleLine(v.message),
      fields,
    };
  } catch {
    return raw;
  }
}

export function displayLine(line: LogLine, raw: boolean): string {
  if (typeof line === 'string') return line;
  if (raw) return line.raw;
  return [line.time, line.level, line.logger, line.message, line.fields].join('  ').trimEnd();
}

export function matchesLevel(line: LogLine, filter: 'all' | 'warn' | 'error') {
  if (filter === 'all') return true;
  if (typeof line !== 'string') {
    return (
      ['ERROR', 'CRITICAL', 'FATAL'].includes(line.level) ||
      (filter === 'warn' && ['WARN', 'WARNING'].includes(line.level))
    );
  }
  return (
    /\b(?:ERROR|FATAL|CRITICAL)\b|Traceback|Exception|[A-Z][A-Za-z0-9]*Error\b/.test(line) ||
    (filter === 'warn' && /\b(?:WARN|WARNING)\b/i.test(line))
  );
}

// The server cursor counts bytes, whereas JS strings count UTF-16 code units.
// Keep the unfinished line raw so an ANSI escape, CRLF or progress bar overwrite
// split between pages is still processed as a single terminal line.
export class LogBuffer {
  offset = 0;
  private complete: LogLine[] = [];
  private pending = '';

  append(page: WorkerLogsResponse): boolean {
    if (!page.data || page.next_offset <= this.offset) return false;
    const text = this.pending + page.data;
    const boundary = text.lastIndexOf('\n') + 1;
    if (boundary) {
      for (const line of processLogLines(text.slice(0, boundary)))
        this.complete.push(parseLogLine(line));
    }
    this.pending = text.slice(boundary);
    this.offset = page.next_offset;
    return true;
  }

  snapshot(): LogLine[] {
    const lines = this.complete.slice();
    if (this.pending) lines.push(...processLogLines(this.pending));
    return lines;
  }
}

// Store counts per line rather than allocating a new object for every match.
// Match offsets are computed only for the rows being rendered.
export function indexMatches(lines: string[], query: string) {
  if (!query) return null;
  const pattern = new RegExp(query.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'giu');
  const counts = new Uint32Array(lines.length + 1);
  for (let i = 0; i < lines.length; i++) {
    let total = counts[i];
    while (pattern.test(lines[i])) total++;
    counts[i + 1] = total;
  }
  return { pattern, counts, total: counts[lines.length] };
}

export function lineForMatch(counts: Uint32Array, ordinal: number) {
  let lo = 0;
  let hi = counts.length - 1;
  while (lo + 1 < hi) {
    const mid = Math.floor((lo + hi) / 2);
    if (counts[mid] <= ordinal) lo = mid;
    else hi = mid;
  }
  return lo;
}

export const ROW_HEIGHT = 20;
const OVERSCAN = 8;

// Browsers clamp element heights. Scale only the scrollbar for very large logs
// so the last line remains reachable without shrinking the text.
export function logWindow(rows: number, viewport: number, scrollTop: number) {
  const fullHeight = rows * ROW_HEIGHT;
  const height = Math.min(fullHeight, 8_000_000);
  const range = Math.max(0, height - viewport);
  const scale = range ? (fullHeight - viewport) / range : 1;
  const physicalTop = Math.min(range, Math.max(0, scrollTop));
  const logicalTop = physicalTop * scale;
  const first = Math.max(0, Math.floor(logicalTop / ROW_HEIGHT) - OVERSCAN);
  const last = Math.ceil((logicalTop + viewport) / ROW_HEIGHT) + OVERSCAN;
  const top = physicalTop - logicalTop + first * ROW_HEIGHT;
  return { first, last, height, top, scale };
}
