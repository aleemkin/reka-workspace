import assert from 'node:assert/strict';
import { test } from 'node:test';
import { RekaApi } from '../src/api';

test('authenticated requests cannot target an external origin or escape the API prefix', async () => {
  let requests = 0;
  const api = new RekaApi(async () => { requests++; return { status: 200, json: {} }; }, () => 'rk_live_token');
  for (const route of ['https://evil.example/x', '//evil.example/x', '../auth', 'vaults/../../x', 'auth/me#fragment', 'auth\\me']) {
    await assert.rejects(api.request('GET', route), /Invalid API route/);
  }
  assert.equal(requests, 0);
});

test('pagination rejects cursor loops instead of publishing an incomplete inventory', async () => {
  const api = new RekaApi(async () => ({ status: 200, json: { notes: [], cursor: 'repeat' } }), () => 'rk_live_token');
  await assert.rejects(api.notes('vault'), /repeated a note cursor/);
});

test('manifest responses cannot request content outside the submitted inventory', async () => {
  const api = new RekaApi(async () => ({ status: 200, json: { need_upload: ['Private.md'] } }), () => 'rk_live_token');
  await assert.rejects(api.manifest('vault', [{ path: 'Allowed.md', raw_hash: 'hash' }]), /unknown note/);
});

test('HTTP errors omit server diagnostics and hanging requests time out', async () => {
  const bad = new RekaApi(async () => ({ status: 500, json: { error: 'database password secret' } }), () => 'rk_live_token');
  await assert.rejects(bad.me(), error => error instanceof Error && !error.message.includes('secret'));
  const hanging = new RekaApi(async () => new Promise(() => {}), () => 'rk_live_token', () => {}, 10);
  await assert.rejects(hanging.me(), /did not respond/);
});

test('old Core deployments fail a side-effect-free capability check before note publication', async () => {
  const api = new RekaApi(async request => {
    assert.deepEqual(JSON.parse(String(request.body)), { full: false, notes: [] });
    return { status: 200, json: { need_upload: [], unchanged: 0 } };
  }, () => 'rk_live_token');
  await assert.rejects(api.requirePublishingContract('vault'), /Update and restart Core/);
});
