import assert from 'node:assert/strict';
import { test } from 'node:test';
import { Auth } from '../src/auth/session';
import { RekaApi } from '../src/api/client';
import { challenge } from '../src/auth/crypto';
import { MemorySecrets } from './fakes';

test('browser login is bound to the originating vault, state and single-use verifier', async () => {
  const secrets = new MemorySecrets();
  let changed = 0;
  let exchanges = 0;
  const auth = new Auth(secrets, 'reka-test', () => { changed++; }, () => 1000);
  const url = new URL(await auth.begin());
  assert.equal(url.origin, 'https://reka.aleemk.in');
  const api = new RekaApi(async request => {
    exchanges++;
    assert.equal(request.headers.Authorization, undefined);
    const data = JSON.parse(String(request.body));
    assert.equal(data.client_id, 'obsidian');
    assert.equal(await challenge(data.verifier), url.searchParams.get('code_challenge'));
    assert.equal(data.redirect_uri, 'obsidian://reka/auth');
    return { status: 200, json: { token: 'eyJhbGciOiJIUzI1NiJ9.session.signature', expires_in: 86400,
      user: { id: 'one', name: 'Learner', email: 'learner@example.test' } } };
  }, () => auth.token());
  assert.equal(await auth.callback({ code: 'stolen-code', state: 'forged' }, api), false);
  assert.equal(exchanges, 0);
  const params = { code: 'valid-code', state: url.searchParams.get('client_state')! };
  assert.equal(await auth.callback(params, api), true);
  assert.equal(auth.token(), 'eyJhbGciOiJIUzI1NiJ9.session.signature');
  assert.equal(changed, 1);
  assert.equal(await auth.callback(params, api), false);
  assert.equal(exchanges, 1);
  assert(secrets.get('reka-test'));
  assert(!secrets.get('reka-test-pending'));
});

test('a sign-out during code exchange cannot restore the session', async () => {
  const auth = new Auth(new MemorySecrets(), 'race', () => {});
  const url = new URL(await auth.begin());
  let finish!: (value: { status: number; json: unknown }) => void;
  const api = new RekaApi(() => new Promise(resolve => { finish = resolve; }), () => auth.token());
  const pending = auth.callback({ code: 'code', state: url.searchParams.get('client_state')! }, api);
  auth.clear();
  finish({ status: 200, json: { token: 'eyJhbGciOiJIUzI1NiJ9.late.signature', expires_in: 86400, user: { id: 'x', email: 'x@example.test' } } });
  assert.equal(await pending, false);
  assert.equal(auth.token(), null);
});
