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
const numeric = /(?<![\w.:-])(?<number>[+-]?(?:\d+\.\d+|\d+|\.\d+)(?:e[+-]?\d+)?%?)(?!\w|[.:-]\d)/;
const token = new RegExp(
  [assignment, quoted, scalar, numeric].map((re) => re.source).join('|'),
  'gi',
);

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
