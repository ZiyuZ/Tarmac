import assert from 'node:assert/strict';
import test from 'node:test';
import {
  externalURL, filterResourceRows, resourceRows, resourceExpression, resourceURL, validExternalPath, validResourceName,
} from '../src/resources.ts';

const project = (...parts) => ({ node: 'gpu#1', scope: 'project', parts });
const shared = (...parts) => ({ node: 'gpu#1', scope: 'shared', parts });
const params = (target, action) => Object.fromEntries(
  new URL(resourceURL(target, action), 'https://example.invalid').searchParams,
);

test('project index, project root and shared root are separate locations', () => {
  assert.equal(resourceURL(project()), '/api/nodes/gpu%231/resources?scope=projects');
  assert.deepEqual(params(project('vision'), { mkdir: '1' }), {
    scope: 'project', project: 'vision', path: '', mkdir: '1',
  });
  assert.deepEqual(params(shared()), { scope: 'shared', path: '' });
  assert.equal(resourceExpression(project()), '');
  assert.equal(resourceExpression(project('vision')), '"$TARMAC_PROJECT_RESOURCES_DIR"');
  assert.equal(resourceExpression(shared()), '"$TARMAC_RESOURCES_DIR"');
});

test('paths and deletion tokens survive URL encoding without changing scope', () => {
  const file = 'data + 图片 #1&scope=shared.png';
  const token = 'a+b/#&path=other';
  assert.deepEqual(params(project('vision', 'images', file), { token }), {
    scope: 'project', project: 'vision', path: 'images/' + file, token,
  });
  assert.deepEqual(params(shared(file), { download: '1' }), {
    scope: 'shared', path: file, download: '1',
  });
});

test('copying a shell path expands only the resource root variable', () => {
  assert.equal(
    resourceExpression(project('vision', 'weights', 'model v2.pt')),
    '"$TARMAC_PROJECT_RESOURCES_DIR/weights/model v2.pt"',
  );
  assert.equal(
    resourceExpression(shared('a"$var`date`.tar')),
    '"$TARMAC_RESOURCES_DIR/a\\"\\$var\\`date\\`.tar"',
  );
});

test('one folder component at a time, with narrower project names', () => {
  for (const name of ['', '.', '..', 'a/b', 'a\\b', 'C:', 'f.', 'a\nb', ' name', '.tarmac-upload-tmp']) {
    assert.equal(validResourceName(name, false), false, name);
  }
  for (const name of ['-prefix', 'end-', 'new model', '数据集']) {
    assert.equal(validResourceName(name, false), true, name);
    assert.equal(validResourceName(name, true), false, name);
  }
  assert.equal(validResourceName('Model_2.0-training', true), true);
});

test('recursive sizes are opt-in on each listing, including the projects index', () => {
  for (const target of [project(), project('vision', 'models'), shared('images')]) {
    const normal = params(target);
    assert.equal(normal.sizes, undefined);
    assert.deepEqual(params(target, { sizes: '1' }), { ...normal, sizes: '1' });
    assert.deepEqual(params(target), normal);
  }
});

test('external references use a separate controller endpoint and absolute POSIX paths', () => {
  assert.equal(externalURL('gpu #1'), '/api/nodes/gpu%20%231/resources/external');
  for (const value of ['', 'dataset.pt', './data', '~/datasets', 'C:\\data', '/', '//./', '/../x', '/x/..', '/data\nset', '/x\u0085']) {
    assert.equal(validExternalPath(value), false, value);
  }
  for (const value of ['/mnt/data', '/mnt/models v2/模型.pt', '/mnt/..other', '/not/mounted/yet']) {
    assert.equal(validExternalPath(value), true, value);
  }
});

const references = [
  { project: 'shared', name: 'Checkpoint', path: '/mnt/run' },
  { project: '', name: 'Checkpoint', path: '/mnt/backup' },
  { project: 'vision', name: 'Inputs', path: '/data/Training' },
  { project: 'shared', name: 'Labels', path: '/data/labels' },
];

test('projects with only references appear once, without fictitious file metadata', () => {
  const vision = { name: 'vision', is_dir: true, mod_time: 1, size: 42 };
  const rows = resourceRows(project(), [vision], references);
  assert.deepEqual(rows, [{ name: 'shared' }, { name: 'vision', managed: vision }]);
  assert.deepEqual(resourceRows(project(), [], references).map(row => row.name), ['shared', 'vision']);
  assert.deepEqual(filterResourceRows(resourceRows(project(), [], references), ' /data/train ', references), [{ name: 'vision' }]);
  assert.deepEqual(filterResourceRows(rows, 'backup', references), []);
});

test('references belong only to their own root, including a project named shared', () => {
  const refs = (loc, query) => filterResourceRows(resourceRows(loc, [], references), query).map(row => row.reference);
  assert.deepEqual(refs(project('shared')), [references[0], references[3]]);
  assert.deepEqual(refs(shared()), [references[1]]);
  assert.deepEqual(refs(project('vision'), 'INP'), [references[2]]);
  assert.deepEqual(refs(project('vision'), 'train'), [references[2]]);
  assert.deepEqual(refs(project('vision', 'nested')), []);
  assert.deepEqual(refs(shared('nested')), []);
});

test('folders sort first and references never inherit managed file actions or tokens', () => {
  const file = { name: 'Checkpoint', token: 'file-token', is_dir: false };
  const folder = { name: 'Models', is_dir: true };
  const rows = resourceRows(shared(), [file, folder], references);
  assert.deepEqual(rows, [
    { name: 'Models', managed: folder },
    { name: 'Checkpoint', managed: file },
    { name: 'Checkpoint', reference: references[1] },
  ]);
  assert.equal(filterResourceRows(rows, '  '), rows);
  assert.deepEqual(filterResourceRows(rows, 'models'), [rows[0]]);
  assert.deepEqual(filterResourceRows(rows, 'checkpoint'), rows.slice(1));
  assert.deepEqual(filterResourceRows(rows, 'backup'), [rows[2]]);
});
