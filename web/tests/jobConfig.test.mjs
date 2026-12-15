import assert from 'node:assert/strict';
import test from 'node:test';
import {
  canEditJob, editConflict, environmentValid, formatCommand, jobCreateOptions,
  jobFields, jobOptions, jobPatch, scriptIndex,
} from '../src/jobConfig.ts';

const config = {
  command: ['python', 'train v2.py', '--fast', '--tag', '', "data's $VAR"],
  node: 'auto', max_retries: 2, gpus: 1, min_vram_mb: 0, min_disk_gb: 20,
  env: { KEY: 'secret', DROP: '1' }, require_tags: ['cuda'],
};
const job = { ...config, node_req: config.node, status: 'queued', attempt: 2, config_revision: 4 };
const expected = { expected_status: 'queued', expected_revision: 4, expected_attempt: 2 };

const configured = {
  ...job, work_dir: '/project files', clean_workspace: true, workspace_cleaned: true,
  collect_glob: '*.csv,*.png', depends_on: ['j-data', 'j-model'], inject_python: true,
  node_req: 'requested', assigned_node: 'actual',
};

test('creation omits both directories to inherit the batch project and copies safe job inputs', () => {
  const inherited = jobCreateOptions(jobOptions(jobFields()));
  assert.equal('work_dir' in inherited, false);
  assert.equal('project_dir' in inherited, false);
  const copy = jobCreateOptions(jobOptions(jobFields(configured), configured));
  assert.equal(copy.work_dir, configured.work_dir);
  assert.equal(copy.project_dir, configured.work_dir);
  assert.equal(copy.node, configured.node_req);
  assert.deepEqual(copy.depends_on, configured.depends_on);
  assert.equal(copy.collect_glob, configured.collect_glob);
  assert.equal(copy.inject_python, true);
  assert.deepEqual(copy.env, {});
  assert.equal(copy.clean_workspace, false);
  assert.equal('workspace_cleaned' in copy, false);
});

test('a failed job directory fix only patches the directory, even with missing optional fields', () => {
  const failed = { ...job, status: 'failed', assigned_node: 'worker', execution_id: 'last' };
  const fields = jobFields(failed, true);
  const draft = () => ({ ...config, ...jobOptions(fields, failed) });
  assert.equal(jobPatch(failed, draft()), undefined);
  fields.workDir = '/new project';
  assert.deepEqual(jobPatch(failed, draft()), {
    ...expected, expected_status: 'failed', work_dir: '/new project',
  });
});

test('editing replaces dependencies and distinguishes explicit clears from unchanged defaults', () => {
  const fields = jobFields(configured, true);
  const draft = () => ({ ...config, ...jobOptions(fields, configured) });
  assert.equal(jobPatch(configured, draft()), undefined);
  fields.dependsOnText = 'prepare, j-other, ';
  assert.deepEqual(jobPatch(configured, draft()), { ...expected, depends_on: ['prepare', 'j-other'] });
  Object.assign(fields, {
    workDir: '', cleanWorkspace: false, injectPython: false, collectGlob: '', dependsOnText: '',
  });
  assert.deepEqual(jobPatch(configured, draft()), {
    ...expected, work_dir: '', clean_workspace: false, inject_python: false, collect_glob: '', depends_on: [],
  });
});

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
