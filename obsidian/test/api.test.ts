import assert from 'node:assert/strict';
import { test } from 'node:test';
import { RekaApi } from '../src/api/client';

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

test('setNoteEnrollment patches /notes/{id} with enrolled boolean and parses response', async () => {
  let method = '';
  let pathname = '';
  let body = '';
  const api = new RekaApi(async request => {
    method = request.method;
    pathname = new URL(request.url).pathname;
    body = String(request.body ?? '');
    return {
      status: 200,
      json: { id: 'n/1', path: 'kubernetes/Pod.md', lifecycle: 'active', enrolled: false },
    };
  }, () => 'rk_live_token');

  const updated = await api.setNoteEnrollment('n/1', false);
  assert.equal(method, 'PATCH');
  assert.equal(pathname, '/api/v1/notes/n%2F1');
  assert.deepEqual(JSON.parse(body), { enrolled: false });
  assert.deepEqual(updated, { id: 'n/1', path: 'kubernetes/Pod.md', lifecycle: 'active', enrolled: false });
});
