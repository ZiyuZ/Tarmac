import { parseLogLine, logSeverity } from '../src/logRecord.ts';
import assert from 'node:assert/strict';
import test from 'node:test';
import { LogBuffer, indexMatches, lineForMatch, ESTIMATED_HEIGHT, LogHeights, logWindow } from '../src/logViewer.ts';

test('log pages merge partial lines, color escapes, carriage returns and UTF-8 byte cursors', () => {
  const buffer = new LogBuffer();
  let next = 0;
  for (const data of ['进度 1%\r', '进度 2%\r', '\n\x1b[3', '1mERROR\x1b[0m\n\n中', '文']) {
    next += Buffer.byteLength(data);
    const page = { data, next_offset: next, eof: false };
    assert.equal(buffer.append(page), true);
    assert.equal(buffer.append(page), false);
    assert.equal(buffer.offset, next);
  }
  assert.deepEqual(buffer.snapshot().lines, ['进度 2%', 'ERROR', '', '中文']);
  const prior = buffer.snapshot().lines;
  buffer.append({ data: '\r完成\n', next_offset: next + 8, eof: true });
  assert.deepEqual(buffer.snapshot().lines, ['进度 2%', 'ERROR', '', '完成']);
  assert.equal(prior.at(-1), '中文');
});

test('literal search tracks repeated matches across distant lines without interpreting regex', () => {
  const lines = Array(100_000).fill('hello');
  lines[3] = 'foo[a].* FOO[A].*';
  lines[4] = 'fooa';
  lines[99_999] = 'foo[a].*';
  const { counts, total } = indexMatches(lines, 'Foo[a].*');
  assert.equal(total, 3);
  assert.deepEqual(
    [0, 1, 2].map((match) => lineForMatch(counts, match)),
    [3, 3, 99_999],
  );
  assert.equal(indexMatches(lines, ''), null);
  assert.equal(indexMatches(lines, 'missing').total, 0);
});

test('multi-million-line logs reach the last page without exceeding browser height limits', () => {
  const rows = 2_000_000;
  const viewport = 427;
  const start = logWindow(rows, viewport, 0, new LogHeights());
  const end = logWindow(rows, viewport, start.height - viewport, new LogHeights());
  assert.equal(start.first, 0);
  assert(start.height < rows * ESTIMATED_HEIGHT);
  assert(end.first < rows && end.last >= rows);
  assert(end.last - end.first < 50);
  assert.equal(end.top + (rows - end.first) * ESTIMATED_HEIGHT, end.height);
});

test('structured lines preserve raw data, searchable fields and explicit severity', async () => {
  const { displayLine, matchesLevel } = await import('../src/logViewer.ts');
  const record = JSON.stringify({
    tarmac_log: 1,
    time: '2026-06-01T12:34:00Z',
    logger: 'train',
    level: 'INFO',
    message: 'ERROR count\nreset',
    fields: { epoch: 3 },
  });
  const line = parseLogLine(record);
  assert.equal(displayLine(line, true), record);
  assert.equal(
    displayLine(line, false),
    '12:34:00.000Z  INFO  train  ERROR count\nreset  epoch=3',
  );
  assert.equal(matchesLevel(line, 'ERROR'), false);
  assert.equal(matchesLevel('ERROR classic', 'ERROR'), true);
  for (const raw of ['hello', '{"message":"old"}', '{"tarmac_log":1}', '{"tarmac_log":1,']) {
    assert.equal(parseLogLine(raw), raw);
  }
});

test('logger and exact level filters compose without treating messages as severity', async () => {
  const { filterLogs, displayLine } = await import('../src/logViewer.ts');
  const row = (logger, level, fields) => parseLogLine(JSON.stringify({
    tarmac_log: 1, time: '2026-06-01T20:34:00+08:00', logger, level, message: 'ERROR count', fields,
  }));
  const lines = [
    row('train', 'info', { epoch: 7, tags: ['val'] }),
    row('eval', 'warn'), row('train', 'ERROR'), 'WARNING classic', 'text', row('plain', 'custom'),
  ];
  const buffer = new LogBuffer();
  const data = lines.map((line) => displayLine(line, true)).join('\n');
  buffer.append({ data, next_offset: Buffer.byteLength(data), eof: true });
  assert.deepEqual(buffer.snapshot().options, {
    plain: true, levels: ['INFO', 'WARNING', 'ERROR', 'CUSTOM'], loggers: ['eval', 'plain', 'train'],
  });
  assert.deepEqual(filterLogs(lines, { level: 'warn', source: 'all' }), lines.slice(1, 4));
  assert.deepEqual(filterLogs(lines, { level: 'ERROR', source: 'logger:train' }), [lines[2]]);
  assert.deepEqual(filterLogs(lines, { level: 'all', source: 'plain' }), lines.slice(3, 5));
  assert.deepEqual(filterLogs(lines, { level: 'CUSTOM', source: 'logger:plain' }), [lines[5]]);
  assert.equal(displayLine(lines[0], false), '12:34:00.000Z  INFO  train  ERROR count  epoch=7  tags=["val"]');
  assert.equal(typeof row('train', 'INFO', [1, 2]), 'string');
  assert.equal(typeof row('train', '', {}), 'string');
});

test('tagged JSON streams can split within a field and finish without a newline', () => {
  const raw = ' {"tarmac_log":1,"time":"2026-06-01T12:34:00Z","logger":"训练","level":"INFO","message":"done","fields":{"step":3}}';
  const buf = new LogBuffer();
  const head = raw.slice(0, -3);
  buf.append({data: head, next_offset: Buffer.byteLength(head), eof:false});
  assert.deepEqual(buf.snapshot().lines, [head]);
  buf.append({data: raw.slice(-3), next_offset: Buffer.byteLength(raw), eof:true});
  assert.equal(buf.snapshot().lines[0].raw, raw);
  assert.deepEqual(buf.snapshot().lines[0].fields, [['step','3']]);
});

test('timestamped Loguru rows use the header, retain raw text and work across SSE pages', async () => {
  const { displayLine, filterLogs } = await import('../src/logViewer.ts');
  const raw = '2026-12-12 22:57:45.530 +08:00 | INFO     | job.metrics:append:116 - ERROR count=0 | mAP=0.3';
  const logs = new LogBuffer();
  logs.append({ data: raw.slice(0, 40), next_offset: 40, eof: false });
  logs.append({ data: raw.slice(40) + '\n', next_offset: raw.length + 1, eof: false });
  const { options, lines } = logs.snapshot();
  assert.deepEqual(options, { levels: ['INFO'], loggers: ['job.metrics'], plain: false });
  assert.equal(filterLogs(lines, { level: 'INFO', source: 'logger:job.metrics' }).length, 1);
  assert.equal(displayLine(lines[0], true), raw);
  assert.equal(lines[0].location, 'append:116');
  assert.equal(lines[0].message, 'ERROR count=0 | mAP=0.3');
  assert.equal(parseLogLine('2026-12-12 22:57:45.530 | SUCCESS | x:<module>:1 - ok').level, 'SUCCESS');
  assert.equal(parseLogLine('abc | INFO | anything'), 'abc | INFO | anything');
});

test('wrapped blocks retain accurate positions through resize, appends and large jumps', () => {
  const sizes = new LogHeights();
  const heights = Array.from({length: 500}, (_, i) => i % 13 === 0 ? 2048 : i % 5 === 0 ? 66 : 24);
  for (const i of heights.keys()) {
    sizes.measure(i, 32);
    sizes.measure(i, heights[i]);
    assert.equal(sizes.measure(i, heights[i]), false);
  }
  let y = 0;
  for (const [i, h] of heights.entries()) {
    assert.equal(sizes.offset(i), y);
    assert.equal(sizes.rowAt(y, heights.length), i);
    assert.equal(sizes.rowAt(y + h - 1, heights.length), i);
    const view = logWindow(heights.length, 300, y + h - 1, sizes);
    assert.ok(view.first <= i && view.last > i);
    y += h;
  }
  assert.equal(sizes.offset(501), y + 24);
  sizes.measure(1_999_999, 600);
  const last = logWindow(2_000_000, 420, Infinity, sizes);
  assert.equal(last.anchor, 1_999_999);
  assert.equal(last.last, 2_000_000);
  assert.ok(Math.abs(last.top + sizes.offset(last.last) - sizes.offset(last.first) - last.height) < 1e-6);
});

test('the viewer and CLI use the same log classification samples', async () => {
  const { readFileSync } = await import('node:fs');
  const url = new URL('../../internal/logpage/testdata/records.json', import.meta.url);
  for (const { line, level, logger } of JSON.parse(readFileSync(url, 'utf8'))) {
    const buffer = new LogBuffer();
    buffer.append({ data: line + '\n', next_offset: Buffer.byteLength(line) + 1, eof: true });
    const [record] = buffer.snapshot().lines;
    assert.equal(logSeverity(record), level, line);
    assert.equal(record.logger, logger, line);
  }
});

test('formatted logs hide whitespace blocks without losing raw lines or indentation', async () => {
  const { allLogs, filterLogs } = await import('../src/logViewer.ts');
  const lines = ['', 'one', ' ', '\t', '  two', '', ''];
  assert.deepEqual(filterLogs(lines, allLogs), ['one', '  two']);
  assert.deepEqual(filterLogs(lines, allLogs, true), lines);
});

test('expanded log timestamps include a date and retain the displayed clock', () => {
  const local = parseLogLine('2026-01-01 00:15:07.100 +08:00 | INFO | metrics:train:9 - ok');
  assert.equal(local.time, '00:15:07.100');
  assert.equal(local.timestamp, '2026-01-01 00:15:07.100 +08:00');
  const sdk = parseLogLine(JSON.stringify({
    tarmac_log: 1, time: '2026-01-01T00:15:07.100+08:00', logger: 'train', level: 'INFO', message: 'ok',
  }));
  assert.equal(sdk.time, '16:15:07.100Z');
  assert.equal(sdk.timestamp, '2025-12-31T16:15:07.100Z');
});

test('inline log coloring keeps text intact and separates names, values and quoted text', async () => {
  const { highlightMessage } = await import('../src/logHighlight.ts');
  const text = 'train/loss = -0.25 lr=1e-5 step=32 (+7.2%) best=True scale=.4 note="x=3" a=None';
  const parts = highlightMessage(text);
  assert.equal(parts.map(part => part.text).join(''), text);
  assert.deepEqual(parts.filter(p => p.tone).map(p => [p.tone, p.text]), [
    ['key', 'train/loss'], ['number', '-0.25'], ['key', 'lr'], ['number', '1e-5'],
    ['key', 'step'], ['number', '32'], ['number', '+7.2%'], ['key', 'best'],
    ['literal', 'True'], ['key', 'scale'], ['number', '.4'], ['key', 'note'],
    ['string', '"x=3"'], ['key', 'a'], ['literal', 'None'],
  ]);
  const plain = 'v1.2.3  2026-04-21 03:12:18 job-5730  x==y a=>b GPU0 训练';
  assert.deepEqual(highlightMessage(plain), [{ text: plain }]);
  assert.equal(indexMatches([text], 'lr=1e-5').total, 1);
});

test('large value dumps limit styled fragments without clipping the remaining log', async () => {
  const { highlightMessage } = await import('../src/logHighlight.ts');
  const text = 'm=1 '.repeat(20000) + '最后一条';
  const parts = highlightMessage(text);
  assert.ok(parts.length < 300);
  assert.equal(parts.map(part => part.text).join(''), text);
});

test('formatted logs compact floats to four significant digits while raw searches retain full precision', async () => {
  const { displayLine, logTokens } = await import('../src/logViewer.ts');
  const raw = 'loss=0.123456789 lr:1.23456789e-8 ratio=-0.0003456789 acc=+99.987654% n=123456789';
  const compact = 'loss=0.1235 lr:1.235e-8 ratio=-0.0003457 acc=+99.99% n=123456789';
  assert.equal(displayLine(raw, false), compact);
  assert.equal(logTokens(raw).join(''), compact);
  assert.equal(displayLine(raw, true), raw);
  assert.equal(indexMatches([raw], 'loss=0.1235').total, 1);
  assert.equal(indexMatches([raw], '0.123456789').total, 0);
  assert.equal(indexMatches([raw], '0.123456789', true).total, 1);
  assert.equal(displayLine('0.30000000000000004 0.000000000 1.00000000 1.0', false), '0.3 0 1 1.0');
});

test('structured log fields round nested numbers without changing strings or message headers', async () => {
  const { displayLine } = await import('../src/logViewer.ts');
  const raw = JSON.stringify({
    tarmac_log: 1, time: '2026-12-01T03:04:05.123Z', logger: 'train', level: 'INFO',
    message: 'score=0.4567891',
    fields: { count: 12345678, loss: 0.123456789, nested: [1.23456789e-8, { label: '0.123456789', v: -12.34567 }] },
  });
  const line = parseLogLine(raw);
  assert.equal(displayLine(line, true), raw);
  assert.equal(displayLine(line, false),
    '03:04:05.123Z  INFO  train  score=0.4568  count=12345678  loss=0.1235  nested=[1.235e-8,{"label":"0.123456789","v":-12.35}]');
  assert.equal(indexMatches([line], 'loss=0.1235').total, 1);
  assert.equal(indexMatches([line], '"loss":0.123456789', true).total, 1);
  const loguru = '2026-12-12 22:57:45.123456 | INFO | train:main:8 - lr=0.000000001234567';
  assert.equal(displayLine(parseLogLine(loguru), false), '22:57:45.123456  INFO  train  lr=1.235e-9');
});

test('ordinary log timestamps, identifiers, paths and quoted strings remain readable verbatim', async () => {
  const { displayLine } = await import('../src/logViewer.ts');
  const text = '03:04:05.123456 127.0.0.1 v2.123456.7 run-12.345678 /data/1.234567/a 0.123456.bin "0.12345678" 1.2e-5 .4';
  assert.equal(displayLine(text, false), text);
});
