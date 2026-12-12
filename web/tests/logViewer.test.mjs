import assert from 'node:assert/strict';
import test from 'node:test';
import { LogBuffer, indexMatches, lineForMatch, ROW_HEIGHT, logWindow } from '../src/logViewer.ts';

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
  const start = logWindow(rows, viewport, 0);
  const end = logWindow(rows, viewport, start.height - viewport);
  assert.equal(start.first, 0);
  assert(start.height < rows * ROW_HEIGHT);
  assert(end.first < rows && end.last >= rows);
  assert(end.last - end.first < 50);
  assert.equal(end.top + (rows - end.first) * ROW_HEIGHT, end.height);
});

test('structured lines preserve raw data, searchable fields and explicit severity', async () => {
  const { displayLine, parseLogLine, matchesLevel } = await import('../src/logViewer.ts');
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
    '12:34:00.000Z  INFO  train  ERROR count\\nreset  epoch=3',
  );
  assert.equal(matchesLevel(line, 'ERROR'), false);
  assert.equal(matchesLevel('ERROR classic', 'ERROR'), true);
  for (const raw of ['hello', '{"message":"old"}', '{"tarmac_log":1}', '{"tarmac_log":1,']) {
    assert.equal(parseLogLine(raw), raw);
  }
});

test('logger and exact level filters compose without treating messages as severity', async () => {
  const { parseLogLine, filterLogs, displayLine } = await import('../src/logViewer.ts');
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
