import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import test from 'node:test';
import { runInNewContext } from 'node:vm';

const asset = name => readFileSync(new URL('../public/' + name, import.meta.url));

test('the standalone manifest and iOS icon reference full-sized PNGs', () => {
  const manifest = JSON.parse(asset('manifest.webmanifest'));
  assert.equal(manifest.start_url, '/');
  assert.equal(manifest.scope, '/');
  assert.equal(manifest.display, 'standalone');
  function checkPNG(name, size) {
    const file = asset(name);
    assert.equal(file.toString('ascii', 1, 4), 'PNG');
    assert.equal(file.readUInt32BE(16), size);
    assert.equal(file.readUInt32BE(20), size);
  }
  for (const purpose of ['any', 'maskable']) {
    for (const size of [192, 512]) {
      const icon = manifest.icons.find(i => i.purpose === purpose && i.sizes === size + 'x' + size);
      assert.equal(icon.type, 'image/png');
      checkPNG(icon.src, size);
    }
  }
  checkPNG('apple-touch-icon.png', 180);
});

test('only dashboard navigation gets an offline retry page, never API, streams or files', async () => {
  const origin = 'https://tarmac.test';
  let handle;
  const self = {
    location: { origin },
    navigator: { language: 'en' },
    addEventListener(name, fn) { if (name === 'fetch') handle = fn; },
  };
  const fetch = async () => { throw new TypeError('offline'); };
  runInNewContext(asset('sw.js').toString(), { self, URL, Response, fetch });
  function intercept(url, mode = 'navigate', method = 'GET') {
    let result;
    handle({ request: { url: new URL(url, origin).href, mode, method }, respondWith(p) { result = p; } });
    return result;
  }
  for (const path of ['/api/jobs', '/api/events', '/api/jobs/j/files', '/assets/stale.js', 'https://elsewhere.test/']) {
    assert.equal(intercept(path), undefined);
  }
  assert.equal(intercept('/', 'navigate', 'POST'), undefined);
  assert.equal(intercept('/', 'cors'), undefined);
  const response = await intercept('/?sensitive');
  assert.equal(response.status, 503);
  assert.equal(response.headers.get('Cache-Control'), 'no-store');
  assert.doesNotMatch(await response.text(), /sensitive|<script/i);
});

test('launch sets the saved theme before loading the dashboard stylesheet', () => {
  const html = readFileSync(new URL('../dist/index.html', import.meta.url), 'utf8');
  const script = html.match(/<script>([\s\S]*?)<\/script>/);
  const style = html.match(/<link rel="stylesheet"[^>]*>/);
  assert.ok(script && style && script.index < style.index);
  assert.match(style[0], /data-launch-style/);
  assert.match(style[0], /media="not all"/);
  const settings = { 'tarmac-theme': 'dark', 'tarmac-lang': 'zh-CN' };
  const classes = new Set();
  const root = { classList: {
    toggle: (name, on) => on ? classes.add(name) : classes.delete(name),
    contains: name => classes.has(name),
  } };
  const meta = {};
  runInNewContext(script[1], {
    document: { documentElement: root, querySelector: () => meta },
    localStorage: { getItem: key => settings[key] },
    navigator: { language: 'en' },
    MutationObserver: class { observe() {} },
    window: { addEventListener() {} },
    setTimeout() {},
  });
  assert.equal(root.lang, 'zh-CN');
  assert.equal(classes.has('dark'), true);
  const css = readFileSync(new URL('../src/index.css', import.meta.url), 'utf8');
  const canvas = css.match(/\.dark\s*\{[^}]*--bg-canvas:\s*(#[a-f0-9]+);/i)?.[1];
  assert.ok(canvas);
  assert.equal(meta.content, canvas);
  assert.ok(html.includes('html.dark { background: ' + canvas));
});
