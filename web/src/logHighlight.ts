// Decoration only. These tokens never affect severity, filtering or the byte cursor.
export type MessageTone = 'key' | 'number' | 'literal' | 'string';
export interface MessagePart {
  text: string;
  tone?: MessageTone;
}

// Boundaries keep versions, timestamps and IDs intact. Match quoted text
// before looking for numbers or assignments inside it.
const assignment = /(?<key>(?<![\w./-])[a-z_][\w./-]*(?=[ \t]*=(?![=>])))/;
const quoted = /(?<![\\\w])(?<string>"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*')/;
const scalar = /(?<![\w.:-])(?<literal>true|false|none|null|nan|[+-]?inf(?:inity)?)(?!\w)/;
const numeric = /(?<![\w./\\-]|\d:)(?<number>[+-]?(?:\d+\.\d+|\d+|\.\d+)(?:e[+-]?\d+)?%?)(?![\w/\\]|\.\w|[:-]\d)/;
const token = new RegExp(
  [assignment, quoted, scalar, numeric].map((re) => re.source).join('|'),
  'gi',
);

// Use significant digits so small values such as learning rates stay nonzero.
// Keep integer counters and identifiers exact.
export function roundLogNumber(value: number): number {
  if (!Number.isFinite(value) || Number.isInteger(value)) return value;
  return Number(value.toPrecision(4));
}

const messageValues = new RegExp(quoted.source + '|' + numeric.source, 'gi');

export function formatLogMessage(text: string): string {
  if (!text.includes('.')) return text;
  // Reuse the highlighter's boundaries, including its quoted-string handling.
  return text.replace(messageValues, (match, _quoted, number: string | undefined) => {
    if (!number?.includes('.')) return match;
    const percent = number.endsWith('%');
    const literal = percent ? number.slice(0, -1) : number;
    const value = Number(literal);
    if (!Number.isFinite(value)) return match;
    const rounded = roundLogNumber(value);
    if (rounded === value) {
      const mantissa = literal.split(/[eE]/, 1)[0];
      // Keep short spellings (.5, 1.0, 1.2e-5) and out-of-range values intact.
      if (mantissa.length <= 6 || (value === 0 && /[1-9]/.test(mantissa))) return match;
    }
    const sign = literal.startsWith('+') ? '+' : Object.is(rounded, -0) ? '-' : '';
    const compact = sign + String(rounded) + (percent ? '%' : '');
    return rounded === value && compact.length >= number.length ? match : compact;
  });
}

export function highlightMessage(text: string): MessagePart[] {
  const parts: MessagePart[] = [];
  let cursor = 0;
  // Bound the number of styled nodes even for large array dumps.
  for (const match of text.matchAll(token)) {
    if (match.index > cursor) parts.push({ text: text.slice(cursor, match.index) });
    const group = match.groups!;
    const tone = group.key ? 'key' : group.string ? 'string' : group.literal ? 'literal' : 'number';
    parts.push({ text: match[0], tone });
    cursor = match.index + match[0].length;
    if (parts.length >= 256) break;
  }
  if (cursor < text.length || !parts.length) parts.push({ text: text.slice(cursor) });
  return parts;
}
