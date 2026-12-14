import assert from 'node:assert/strict';
import test from 'node:test';
import { canEditJob, editConflict, environmentValid, formatCommand, jobPatch, scriptIndex } from '../src/jobConfig.ts';

const config = {
  command: ['python', 'train v2.py', '--fast', '--tag', '', "data's $VAR"],
  node: 'auto', max_retries: 2, gpus: 1, min_vram_mb: 0, min_disk_gb: 20,
  env: { KEY: 'secret', DROP: '1' }, require_tags: ['cuda'],
};
const job = { ...config, node_req: config.node, status: 'queued', attempt: 2, config_revision: 4 };
const expected = { expected_status: 'queued', expected_revision: 4, expected_attempt: 2 };

test('an unassigned retry can be edited until either its attempt, revision or dispatch changes', () => {
  assert.equal(canEditJob(job), true);
  assert.equal(canEditJob({ ...job, attempt: 0 }), true);
  assert.equal(editConflict(job, { ...job, priority: 5 }), false);
  for (const change of [
    { config_revision: 5 }, { attempt: 3 }, { assigned_node: 'worker' },
    { execution_id: 'sent' }, { status: 'running' }, { status: 'succeeded' },
  ]) assert.equal(editConflict(job, { ...job, ...change }), true);
});

test('an argv edit preserves empty arguments, spaces, quotes and order without sending the environment', () => {
  const command = config.command.filter((_, index) => index !== 2);
  assert.deepEqual(jobPatch(job, { ...config, command }), { ...expected, command });
  assert.equal(scriptIndex(command), -1);
  assert.equal(formatCommand(['python', 'a file', '', '$HOME']), "python 'a file' '' '$HOME'");
  assert.equal(formatCommand(["a'b", 'c']), "'a'\\''b' c");
});

test('scripts and explicit bash wrappers keep their original shape', () => {
  for (const source of [['echo 1'], ['bash', '-lc', 'echo 1']]) {
    const script = scriptIndex(source);
    assert.equal(script, source.length - 1);
    const command = source.with(script, 'echo "$VAR"\nprintf done');
    assert.deepEqual(jobPatch({ ...job, command: source }, { ...config, command }), { ...expected, command });
  }
  assert.equal(scriptIndex(['bash', '-lc', 'script', 'args']), -1);
  assert.equal(formatCommand(['echo "$HOME"']), 'echo "$HOME"');
});

test('no-op changes are omitted and cleared fields are explicit, including an empty environment', () => {
  assert.equal(jobPatch(job, { ...config, env: { DROP: '1', KEY: 'secret' } }), undefined);
  assert.deepEqual(jobPatch(job, { ...config, env: {} }), { ...expected, env: {} });
  const changed = { require_tags: [], gpus: 0, node: 'gpu', min_disk_gb: 0, min_vram_mb: 256 };
  assert.deepEqual(jobPatch(job, { ...config, ...changed }), { ...expected, ...changed });
  assert.deepEqual(jobPatch({ ...job, env: null, require_tags: null }, { ...config, env: {}, require_tags: [] }), undefined);
});

test('environment entries support empty values but reject invalid or duplicate keys before building a dictionary', () => {
  const entry = { key: 'DATASET', value: '' };
  assert.equal(environmentValid([entry]), true);
  assert.equal(environmentValid([entry, entry]), false);
  for (const key of [' ', '', 'bad=key', 'bad\0key']) assert.equal(environmentValid([{ key, value: 'x' }]), false);
  assert.equal(environmentValid([{ ...entry, value: 'bad\0value' }]), false);
});

test('failed jobs keep their execution when editing and can disable retries explicitly', () => {
  const failed = { ...job, status: 'failed', execution_id: 'last', assigned_node: 'worker' };
  assert.equal(canEditJob(failed), true);
  assert.equal(editConflict(failed, job), true);
  assert.equal(editConflict(job, failed), true);
  assert.deepEqual(jobPatch(failed, { ...config, max_retries: 0 }), { ...expected, expected_status: 'failed', max_retries: 0 });
  assert.equal(jobPatch(failed, config), undefined);
  for (const status of ['collecting', 'blocked', 'cancelled', 'succeeded']) {
    assert.equal(canEditJob({ ...failed, status }), false);
  }
});
