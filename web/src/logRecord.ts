import { roundLogNumber } from './logHighlight.ts';

export interface StructuredLine {
  raw: string;
  time: string;
  timestamp: string;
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
  /^(\d{4}-\d\d-\d\d (\d\d:\d\d:\d\d(?:\.\d+)?)(?: ?(?:Z|[+-]\d\d:?\d\d))?)\s+\|\s+(TRACE|DEBUG|INFO|SUCCESS|WARN|WARNING|ERROR|CRITICAL|FATAL)\s+\|\s+([^\s:|]+):([^\s:|]+):(\d+) - (.*)$/u;

export function parseLogLine(raw: string): LogLine {
  const text = raw.trimStart();
  if (!text.startsWith('{') || !text.includes('"tarmac_log"')) {
    const match = loguru.exec(text);
    if (!match) return raw;
    const [, timestamp, time, level, logger, fn, number, message] = match;
    return {
      raw,
      timestamp,
      time,
      level,
      logger,
      location: fn + ':' + number,
      message,
      fields: [],
    };
  }
  try {
    const v = JSON.parse(raw);
    if (
      v.tarmac_log !== 1 ||
      typeof v.level !== 'string' ||
      typeof v.message !== 'string' ||
      typeof v.logger !== 'string' ||
      typeof v.time !== 'string' ||
      !/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$/i.test(v.time) ||
      !v.level.trim() ||
      !v.logger.trim() ||
      (v.fields !== undefined &&
        (!v.fields || typeof v.fields !== 'object' || Array.isArray(v.fields)))
    )
      return raw;
    const timestamp = new Date(v.time).toISOString();
    const fields = Object.entries(v.fields ?? {}).map(([key, value]): [string, string] => [
      singleLine(key),
      JSON.stringify(value, (_, item) => typeof item === 'number' ? roundLogNumber(item) : item),
    ]);
    return {
      raw,
      timestamp,
      time: timestamp.slice(11),
      level: singleLine(v.level.trim().toUpperCase()),
      logger: singleLine(v.logger),
      message: v.message,
      fields,
    };
  } catch {
    return raw;
  }
}

// The record's explicit severity takes precedence over words in the message.
export function logSeverity(line: LogLine): string | undefined {
  if (typeof line !== 'string') return line.level === 'WARN' ? 'WARNING' : line.level;
  line = line.trimStart();
  if (/\b(?:ERROR|FATAL|CRITICAL)\b|Traceback|Exception|[A-Z][A-Za-z0-9]*Error\b/.test(line))
    return 'ERROR';
  if (/\b(?:WARN|WARNING)\b/i.test(line)) return 'WARNING';
  return line.match(/^\[?(INFO|DEBUG|TRACE)\b/i)?.[1].toUpperCase();
}

export function isWarningLevel(level?: string) {
  return level === 'WARNING' || level === 'ERROR' || level === 'CRITICAL' || level === 'FATAL';
}
