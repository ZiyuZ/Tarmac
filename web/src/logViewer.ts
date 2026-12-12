import type { WorkerLogsResponse } from './types';
import { processLogLines } from './utils.ts';

export interface StructuredLine {
  raw: string;
  time: string;
  level: string;
  logger: string;
  location?: string;
  message: string;
  fields: [string, string][];
}

export type LogLine = string | StructuredLine;

const singleLine = (s: string) => s.replace(/\r/g, '\\r').replace(/\n/g, '\\n');

// Loguru's timestamp, severity and call site form a reliable header. Keep
// its original clock and source line available even when displaying a short row.
const loguru =
  /^\d{4}-\d\d-\d\d (\d\d:\d\d:\d\d(?:\.\d+)?)(?: ?(?:Z|[+-]\d\d:?\d\d))?\s+\|\s+(TRACE|DEBUG|INFO|SUCCESS|WARN|WARNING|ERROR|CRITICAL|FATAL)\s+\|\s+([^\s:|]+):([^\s:|]+):(\d+) - (.*)$/u;

export function parseLogLine(raw: string): LogLine {
  const text = raw.trimStart();
  if (!text.startsWith('{') || !text.includes('"tarmac_log"')) {
    const match = loguru.exec(text);
    if (!match) return raw;
    const [, time, level, logger, fn, number, message] = match;
    return { raw, time, level, logger, location: fn + ':' + number, message, fields: [] };
  }
  try {
    const v = JSON.parse(raw);
    if (
      v.tarmac_log !== 1 ||
      typeof v.level !== 'string' ||
      typeof v.message !== 'string' ||
      typeof v.logger !== 'string' ||
      typeof v.time !== 'string' ||
      !/(?:Z|[+-]\d{2}:\d{2})$/i.test(v.time) ||
      !v.level.trim() ||
      !v.logger.trim() ||
      (v.fields !== undefined &&
        (!v.fields || typeof v.fields !== 'object' || Array.isArray(v.fields)))
    )
      return raw;
    const time = new Date(v.time).toISOString().slice(11);
    const fields = Object.entries(v.fields ?? {}).map(([key, value]): [string, string] => [
      singleLine(key),
      JSON.stringify(value),
    ]);
    return {
      raw,
      time,
      level: singleLine(v.level.trim().toUpperCase()),
      logger: singleLine(v.logger),
      message: v.message,
      fields,
    };
  } catch {
    return raw;
  }
}

// Both the search index and the colored row renderer use these exact tokens.
// Matches can span token boundaries without discarding the record's styling.
export function logTokens(line: StructuredLine) {
  return [
    line.time,
    '  ',
    line.level,
    '  ',
    line.logger,
    '  ',
    line.message,
    ...line.fields.flatMap(([key, value]) => ['  ', key, '=', value]),
  ];
}

export function displayLine(line: LogLine, raw: boolean): string {
  if (typeof line === 'string') return line;
  return raw ? line.raw : logTokens(line).join('');
}

// The record's explicit severity takes precedence over words in the message.
export function logSeverity(line: LogLine): string | undefined {
  if (typeof line !== 'string') return line.level === 'WARN' ? 'WARNING' : line.level;
  if (/\b(?:ERROR|FATAL|CRITICAL)\b|Traceback|Exception|[A-Z][A-Za-z0-9]*Error\b/.test(line))
    return 'ERROR';
  if (/\b(?:WARN|WARNING)\b/i.test(line)) return 'WARNING';
  return line.match(/^\[?(INFO|DEBUG|TRACE)\b/i)?.[1].toUpperCase();
}

export interface LogFilter {
  level: string;
  source: string;
}

export const allLogs: LogFilter = { level: 'all', source: 'all' };

export function isWarningLevel(level?: string) {
  return level === 'WARNING' || level === 'ERROR' || level === 'CRITICAL' || level === 'FATAL';
}

export function matchesLevel(line: LogLine, filter: string) {
  if (filter === 'all') return true;
  const level = logSeverity(line);
  if (filter === 'warn') return isWarningLevel(level);
  return level === filter;
}

export function filterLogs(lines: LogLine[], { level, source }: LogFilter) {
  if (level === 'all' && source === 'all') return lines;
  return lines.filter(
    (line) =>
      (source === 'all' ||
        (typeof line === 'string' ? source === 'plain' : source === 'logger:' + line.logger)) &&
      matchesLevel(line, level),
  );
}

export interface LogOptions {
  plain: boolean;
  loggers: string[];
  levels: string[];
}

export interface LogSnapshot {
  lines: LogLine[];
  options: LogOptions;
}

export const emptyLogs: LogSnapshot = {
  lines: [],
  options: { plain: false, loggers: [], levels: [] },
};

interface LogIndex {
  plain: boolean;
  levels: Set<string>;
  loggers: Set<string>;
}

function indexLine(index: LogIndex, line: LogLine) {
  if (typeof line === 'string') index.plain = true;
  else index.loggers.add(line.logger);
  const level = logSeverity(line);
  if (level) index.levels.add(level);
}

const levelOrder = ['TRACE', 'DEBUG', 'INFO', 'SUCCESS', 'WARNING', 'ERROR', 'CRITICAL', 'FATAL'];
const rank = (level: string) =>
  levelOrder.includes(level) ? levelOrder.indexOf(level) : levelOrder.length;

// The server cursor counts bytes, whereas JS strings count UTF-16 code units.
// Keep the unfinished line raw so an ANSI escape, CRLF or progress bar overwrite
// split between pages is still processed as a single terminal line.
export class LogBuffer {
  offset = 0;
  private complete: LogLine[] = [];
  private pending = '';
  private index: LogIndex = { plain: false, loggers: new Set(), levels: new Set() };

  append(page: WorkerLogsResponse): boolean {
    if (!page.data || page.next_offset <= this.offset) return false;
    const text = this.pending + page.data;
    const boundary = text.lastIndexOf('\n') + 1;
    if (boundary) {
      // Index each complete line once, even on long-lived streaming jobs.
      for (const raw of processLogLines(text.slice(0, boundary))) {
        const line = parseLogLine(raw);
        this.complete.push(line);
        indexLine(this.index, line);
      }
    }
    this.pending = text.slice(boundary);
    this.offset = page.next_offset;
    return true;
  }

  snapshot(): LogSnapshot {
    const lines = this.complete.slice();
    const index = {
      loggers: new Set(this.index.loggers),
      levels: new Set(this.index.levels),
      plain: this.index.plain,
    };
    // The next page can still overwrite the unfinished terminal line.
    if (this.pending) {
      for (const line of processLogLines(this.pending).map(parseLogLine)) {
        lines.push(line);
        indexLine(index, line);
      }
    }
    return {
      lines,
      options: {
        plain: index.plain,
        loggers: [...index.loggers].sort(),
        levels: [...index.levels].sort((a, b) => rank(a) - rank(b) || a.localeCompare(b)),
      },
    };
  }
}

// Store counts per line rather than allocating a new object for every match.
// Match offsets are computed only for the rows being rendered.
export function indexMatches(lines: LogLine[], query: string, raw = false) {
  if (!query) return null;
  const pattern = new RegExp(query.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'giu');
  const counts = new Uint32Array(lines.length + 1);
  for (let i = 0; i < lines.length; i++) {
    let total = counts[i];
    const text = displayLine(lines[i], raw);
    while (pattern.test(text)) total++;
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

export const ESTIMATED_HEIGHT = 24;
const OVERSCAN = 8;

// A sparse Fenwick tree stores only deviations from the single-line estimate.
// Appending a page needs no rebuild. Prefix heights and row lookup are logarithmic.
export class LogHeights {
  private deltas = new Map<number, number>();
  private tree = new Map<number, number>();

  measure(row: number, height: number) {
    const delta = height - ESTIMATED_HEIGHT;
    const change = delta - (this.deltas.get(row) ?? 0);
    if (!change) return false;
    if (delta) this.deltas.set(row, delta);
    else this.deltas.delete(row);
    for (let i = row + 1; i > 0 && i <= 0x40000000; i += i & -i) {
      const sum = (this.tree.get(i) ?? 0) + change;
      if (sum) this.tree.set(i, sum);
      else this.tree.delete(i);
    }
    return true;
  }

  offset(row: number) {
    let total = row * ESTIMATED_HEIGHT;
    for (let i = row; i > 0; i -= i & -i) total += this.tree.get(i) ?? 0;
    return total;
  }

  rowAt(y: number, count: number) {
    let index = 0;
    for (let step = 2 ** Math.floor(Math.log2(count)); step >= 1; step /= 2) {
      const next = index + step;
      if (next > count) continue;
      const height = step * ESTIMATED_HEIGHT + (this.tree.get(next) ?? 0);
      if (height <= y) {
        y -= height;
        index = next;
      }
    }
    return index;
  }
}

// Cap the physical scroll range, leaving text and measured heights unscaled.
export function logWindow(rows: number, viewport: number, scrollTop: number, sizes: LogHeights) {
  const fullHeight = sizes.offset(rows);
  const height = Math.min(fullHeight, 8_000_000);
  const range = Math.max(0, height - viewport);
  const scale = range ? (fullHeight - viewport) / range : 1;
  const physicalTop = Math.min(range, Math.max(0, scrollTop));
  const logicalTop = physicalTop * scale;
  const anchor = sizes.rowAt(logicalTop, rows);
  const first = Math.max(0, anchor - OVERSCAN);
  const last = Math.min(rows, sizes.rowAt(logicalTop + viewport, rows) + OVERSCAN + 1);
  const top = physicalTop - logicalTop + sizes.offset(first);
  return { first, last, height, top, scale, anchor, logicalTop, physicalTop };
}
