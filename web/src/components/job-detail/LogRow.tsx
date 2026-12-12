import { memo, type ReactNode } from 'react';
import { isWarningLevel, logSeverity, type LogLine, type StructuredLine } from '../../logRecord';
import { highlightMessage, type MessageTone } from '../../logHighlight';
import { usePreviewPopover } from '../../hooks/usePreviewPopover';
import { Popover, PopoverContent, PopoverTrigger } from '../ui/popover';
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
  INFO: 'bg-[var(--accent-soft)] text-[var(--accent)]',
  SUCCESS: 'bg-[var(--success-soft)] text-[var(--success-text)]',
  WARNING: warning,
  ERROR: danger,
  CRITICAL: 'bg-[var(--critical-bg)] text-[var(--critical-text)]',
  FATAL: 'bg-[var(--critical-bg)] text-[var(--critical-text)]',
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

const messageColors: Record<MessageTone, string> = {
  key: 'text-[var(--log-key)]',
  number: 'text-[var(--log-number)]',
  literal: 'text-[var(--log-literal)]',
  string: 'text-[var(--log-string)]',
};

// Split just the message for coloring. Search the joined text once, then
// restore the message slot so matches may cross any number of styled spans.
function renderTokens({ line, raw, pattern, activeMatch }: Props) {
  const tokens = typeof line === 'string' ? [line] : raw ? [line.raw] : logTokens(line);
  if (raw) return pattern ? markMatches(tokens, pattern, activeMatch) : tokens;
  const index = typeof line === 'string' ? 0 : 6;
  const parts = highlightMessage(tokens[index]);
  tokens.splice(index, 1, ...parts.map((part) => part.text));
  const nodes: ReactNode[] = pattern ? markMatches(tokens, pattern, activeMatch) : tokens;
  const message = parts.map(({ tone }, i) => {
    const node = nodes[index + i];
    return tone ? (
      <span key={i} className={messageColors[tone]}>
        {node}
      </span>
    ) : (
      node
    );
  });
  nodes.splice(index, parts.length, message);
  return nodes;
}

function RecordHeader({
  line,
  tokens,
  severity,
}: {
  line: StructuredLine;
  tokens: ReactNode[];
  severity: string;
}) {
  const panel = usePreviewPopover();
  const [time, , level, , logger] = tokens;
  const source = line.location ? line.logger + ':' + line.location : line.logger;
  return (
    <Popover {...panel.root}>
      <PopoverTrigger asChild>
        <button
          type="button"
          {...panel.trigger}
          className="grid min-w-0 grid-cols-[5.25rem_3.75rem_minmax(0,1fr)] cursor-pointer items-center gap-2 rounded text-left text-[10.5px] hover:bg-[var(--bg-hover)] focus-visible:outline-1 focus-visible:outline-[var(--accent)]"
        >
          <span className="truncate tabular-nums text-[var(--text-muted)]">{time}</span>
          <span
            className={`truncate rounded px-1 text-center font-sans text-[10px] font-semibold ${levelColors[severity] ?? 'bg-[var(--bg-subtle)]'}`}
          >
            {level}
          </span>
          <span
            className={`min-w-0 text-[var(--log-source)] ${typeof logger === 'string' ? 'truncate' : '[overflow-wrap:anywhere]'}`}
          >
            {logger}
          </span>
        </button>
      </PopoverTrigger>
      <PopoverContent
        {...panel.panel}
        side="top"
        align="start"
        aria-label={line.logger}
        className="w-max max-w-[min(28rem,90vw)] select-text rounded-lg px-3 py-2 font-mono text-xs leading-5 [overflow-wrap:anywhere]"
      >
        <div className="text-[var(--text-secondary)]">
          {line.timestamp.replace('T', ' ')} · {line.level}
        </div>
        <div className="text-[var(--log-source)]">{source}</div>
      </PopoverContent>
    </Popover>
  );
}

function formatRecord(tokens: ReactNode[], severity: string, line: StructuredLine) {
  const message = tokens[6];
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
      <RecordHeader line={line} tokens={tokens} severity={severity} />
      <div className="min-w-0">
        <div className="whitespace-pre-wrap">{message}</div>
        {!!fields.length && <div className="mt-1 flex flex-wrap gap-1">{fields}</div>}
      </div>
    </div>
  );
}

export const LogRow = memo(function LogRow(props: Props) {
  const { line, raw } = props;
  const severity = logSeverity(line) ?? '';
  const parts = renderTokens(props);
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
      {formatted ? formatRecord(parts, severity, line) : parts}
    </div>
  );
});
