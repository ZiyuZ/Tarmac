import type { ReactNode } from 'react';
import { isWarningLevel, logSeverity, type LogLine } from '../../logRecord';
import { Hint } from '../ui/tooltip';
import { logTokens } from '../../logViewer';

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
  SUCCESS: 'bg-[var(--success-soft)] text-[var(--success-text)]',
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

function formatRecord(tokens: ReactNode[], severity: string, source?: string) {
  const [time, , level, , logger, , message] = tokens;
  const fields: ReactNode[] = [];
  for (let i = 7; i < tokens.length; i += 4) {
    fields.push(
      <span key={i} className="min-w-0 rounded bg-[var(--bg-subtle)] px-1.5 font-mono text-[11px]">
        <span className="text-[var(--text-secondary)]">{tokens[i + 1]}</span>
        <span className="text-[var(--text-muted)]">{tokens[i + 2]}</span>
        <span className="text-[var(--success-text)]">{tokens[i + 3]}</span>
      </span>,
    );
  }
  return (
    <div className="grid min-w-0 items-start gap-x-3 gap-y-1 py-1 @min-[680px]/logs:grid-cols-[16rem_minmax(0,1fr)]">
      <div className="flex min-w-0 items-start gap-2 text-[10.5px]">
        <span className="shrink-0 tabular-nums text-[var(--text-muted)]">{time}</span>
        <span
          className={`min-w-12 shrink-0 max-w-[35%] rounded px-1 text-center font-sans text-[10px] font-semibold ${levelColors[severity] ?? 'bg-[var(--bg-subtle)]'}`}
        >
          {level}
        </span>
        <Hint text={source}>
          <span className="min-w-0 text-violet-700 dark:text-violet-300">{logger}</span>
        </Hint>
      </div>
      <div className="min-w-0">
        <div className="whitespace-pre-wrap">{message}</div>
        {!!fields.length && <div className="mt-1 flex flex-wrap gap-1">{fields}</div>}
      </div>
    </div>
  );
}

export function LogRow({ line, raw, pattern, activeMatch }: Props) {
  const severity = logSeverity(line) ?? '';
  const tokens = typeof line === 'string' ? [line] : raw ? [line.raw] : logTokens(line);
  const parts = pattern ? markMatches(tokens, pattern, activeMatch) : tokens;
  const accent =
    severity === 'WARNING'
      ? 'border-amber-500 bg-amber-500/5'
      : isWarningLevel(severity)
        ? 'border-rose-500 bg-rose-500/5'
        : 'border-transparent';
  const formatted = typeof line !== 'string' && !raw;
  return (
    <div
      className={`min-h-6 min-w-0 border-l-2 px-2.5 py-0.5 leading-5 [overflow-wrap:anywhere] hover:bg-[var(--bg-hover)] ${accent} ${formatted ? 'border-b border-b-[var(--border-hairline)]' : 'whitespace-pre-wrap odd:bg-[var(--bg-subtle)]/20'}`}
    >
      {formatted
        ? formatRecord(
            parts,
            severity,
            line.location ? line.logger + ':' + line.location : undefined,
          )
        : parts}
    </div>
  );
}
