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
