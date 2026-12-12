import type { ReactNode } from 'react';
import { isWarningLevel, logSeverity, logTokens, ROW_HEIGHT, type LogLine } from '../../logViewer';

interface Props {
  line: LogLine;
  raw: boolean;
  pattern?: RegExp;
  activeMatch: number;
}

const danger = 'bg-[var(--danger-soft)] text-[var(--danger-text)]';
const warning = 'bg-[var(--warning-soft)] text-[var(--warning-text)]';
const levelColors: Record<string, string> = {
  TRACE: 'text-[var(--text-muted)]',
  DEBUG: 'bg-[var(--bg-subtle)] text-[var(--text-secondary)]',
  INFO: 'bg-blue-500/10 text-blue-700 dark:text-blue-300',
  WARNING: warning,
  ERROR: danger,
  CRITICAL: 'bg-rose-700 text-white',
  FATAL: 'bg-rose-700 text-white',
};

// Split only the visible rows. Keep one match index across all styled tokens,
// including queries such as "epoch=3" that span a key, separator and value.
function markMatches(tokens: string[], pattern: RegExp, activeMatch: number) {
  const matches = tokens.join('').matchAll(pattern);
  let current = matches.next().value;
  let ordinal = 0;
  let offset = 0;
  return tokens.map((text) => {
    const start = offset;
    offset += text.length;
    if (!current || current.index >= offset) return text;
    const parts: ReactNode[] = [];
    let cursor = 0;
    while (current && current.index < offset) {
      const left = Math.max(0, current.index - start);
      const right = current.index + current[0].length - start;
      const active = ordinal === activeMatch;
      if (left > cursor) parts.push(text.slice(cursor, left));
      parts.push(
        <mark
          key={ordinal}
          aria-current={active || undefined}
          className={active ? 'bg-amber-400 text-zinc-950' : 'bg-amber-300/40 text-inherit'}
        >
          {text.slice(left, right)}
        </mark>,
      );
      cursor = right;
      if (right > text.length) break;
      current = matches.next().value;
      ordinal++;
    }
    if (cursor < text.length) parts.push(text.slice(cursor));
    return parts;
  });
}

function formatRecord(tokens: ReactNode[], severity: string) {
  const [time, , level, , logger, , message] = tokens;
  const fields: ReactNode[] = [];
  for (let i = 7; i < tokens.length; i += 4) {
    fields.push(
      <span key={i}>
        {tokens[i]}
        <span className="rounded bg-[var(--bg-hover)] px-1 py-0.5">
          <span className="text-[var(--text-secondary)]">{tokens[i + 1]}</span>
          <span className="text-[var(--text-muted)]">{tokens[i + 2]}</span>
          <span className="text-[var(--success-text)]">{tokens[i + 3]}</span>
        </span>
      </span>,
    );
  }
  return (
    <>
      <span className="text-[11px] text-[var(--text-muted)]">{time}</span>
      {tokens[1]}
      <span className={`inline-block min-w-16 rounded px-1 text-center font-sans text-[10px] font-semibold leading-[17px] ${levelColors[severity] ?? 'bg-[var(--bg-subtle)]'}`}>
        {level}
      </span>
      {tokens[3]}
      <span className="font-medium text-violet-700 dark:text-violet-300">{logger}</span>
      {tokens[5]}
      {message}
      {fields}
    </>
  );
}

export function LogRow({ line, raw, pattern, activeMatch }: Props) {
  const severity = logSeverity(line) ?? '';
  const tokens = typeof line === 'string' ? [line] : raw ? [line.raw] : logTokens(line);
  const parts = pattern ? markMatches(tokens, pattern, activeMatch) : tokens;
  const accent = severity === 'WARNING'
    ? 'border-amber-500 bg-amber-500/5'
    : isWarningLevel(severity)
      ? 'border-rose-500 bg-rose-500/5'
      : 'border-transparent';
  return (
    <div
      className={`min-w-full w-max border-l-2 px-2 whitespace-pre hover:bg-[var(--bg-hover)] ${accent}`}
      style={{ height: ROW_HEIGHT, lineHeight: `${ROW_HEIGHT}px` }}
    >
      {typeof line === 'string' || raw ? parts : formatRecord(parts, severity)}
    </div>
  );
}
