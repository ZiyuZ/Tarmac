import assert from 'node:assert/strict';
import test from 'node:test';
import { canKeepCredentials, connectionTestPayload } from '../src/hooks/nodeConnection.ts';

const direct = { id: 'worker', kind: 'direct', worker_url: 'https://worker.invalid:7701' };
const ssh = {
  id: 'worker',
  kind: 'ssh',
  ssh_host: 'ssh.invalid',
  ssh_user: 'person',
  ssh_port: 2222,
  auth_mode: 'password',
};

test('a retained Worker token requires the same saved direct endpoint', () => {
  assert.equal(canKeepCredentials(direct, direct), true);
  assert.equal(canKeepCredentials(null, direct), false);
  assert.equal(canKeepCredentials(ssh, direct), false);
  assert.equal(canKeepCredentials(direct, ssh), false);
  for (const worker_url of [
    'https://another.invalid:7701', 'http://worker.invalid:7701', 'https://worker.invalid:7702', '',
  ]) {
    assert.equal(canKeepCredentials(direct, { ...direct, worker_url }), false);
  }
});

test('retained SSH passwords belong to a specific user, host, port and auth method', () => {
  assert.equal(canKeepCredentials(ssh, ssh), true);
  for (const field of [
    { ssh_host: 'other.invalid' }, { ssh_user: 'another' }, { ssh_port: 22 }, { auth_mode: 'key' },
  ]) {
    assert.equal(canKeepCredentials(ssh, { ...ssh, ...field }), false);
    assert.equal(canKeepCredentials({ ...ssh, ...field }, ssh), false);
  }
  assert.equal(canKeepCredentials(
    { ...ssh, ssh_port: 0, ssh_user: undefined }, { ...ssh, ssh_port: 22, ssh_user: '' },
  ), true);
});

test('only an explicit retain request can look up a saved token during a test', () => {
  assert.equal(connectionTestPayload(direct, true).id, direct.id);
  assert.equal(connectionTestPayload(direct, false).id, undefined);
  assert.equal(connectionTestPayload(ssh, true).id, undefined);
  const password = { ...direct, password: 'test secret', rotate_token: true };
  const probe = connectionTestPayload(password, false);
  assert.equal(probe.id, undefined);
  assert.equal(probe.password, password.password);
  assert.equal(probe.rotate_token, undefined);
  assert.equal(password.rotate_token, true);
  assert.equal(connectionTestPayload(password, true).id, undefined);
  assert.equal(connectionTestPayload({ ...direct, token: 'test token' }, true).id, undefined);
});
