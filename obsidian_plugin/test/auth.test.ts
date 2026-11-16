import assert from 'node:assert/strict';
import { test } from 'node:test';
import { Auth } from '../src/auth';
import { RekaApi } from '../src/api';
import { challenge } from '../src/crypto';
import { MemorySecrets } from './fakes';

test('PKCE uses the RFC 7636 S256 reference vector', async () => {
  assert.equal(await challenge('dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk'),
    'E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM');
});

test('browser login is bound to the originating vault, state and single-use verifier', async () => {
  const secrets = new MemorySecrets();
  let changed = 0;
  let exchanges = 0;
  const auth = new Auth(secrets, 'reka-test', () => { changed++; }, () => 1000);
  const url = new URL(await auth.begin());
  assert.equal(url.origin, 'https://reka.aleemk.in');
  assert.equal(url.searchParams.get('client_id'), 'obsidian');
  assert.equal(url.searchParams.get('redirect_uri'), 'obsidian://reka/auth');
  assert.equal(url.searchParams.get('code_challenge_method'), 'S256');
  const api = new RekaApi(async request => {
    exchanges++;
    assert.equal(request.headers.Authorization, undefined);
    const data = JSON.parse(String(request.body));
    assert.equal(data.client_id, 'obsidian');
    assert.equal(await challenge(data.verifier), url.searchParams.get('code_challenge'));
    assert.equal(data.redirect_uri, 'obsidian://reka/auth');
    return { status: 200, json: { token: 'rk_live_session', expires_in: 86400,
      user: { id: 'one', name: 'Learner', email: 'learner@example.test' } } };
  }, () => auth.token());
  assert.equal(await auth.callback({ code: 'stolen-code', state: 'forged' }, api), false);
  assert.equal(exchanges, 0);
  const params = { code: 'valid-code', state: url.searchParams.get('client_state')! };
  assert.equal(await auth.callback(params, api), true);
  assert.equal(auth.token(), 'rk_live_session');
  assert.equal(changed, 1);
  assert.equal(await auth.callback(params, api), false);
  assert.equal(exchanges, 1);
  assert(secrets.get('reka-test'));
  assert(!secrets.get('reka-test-pending'));
});

test('expired callbacks and expired saved sessions never authenticate', async () => {
  let now = 1000;
  const secrets = new MemorySecrets();
  const auth = new Auth(secrets, 'test', () => {}, () => now);
  const url = new URL(await auth.begin());
  now += 600_001;
  const api = new RekaApi(async () => { throw new Error('must not exchange'); }, () => auth.token());
  await assert.rejects(auth.callback({ code: 'code', state: url.searchParams.get('client_state')! }, api), /timed out/);
  secrets.set('test', JSON.stringify({ token: 'rk_live_expired', expiresAt: now - 1, user: { id: 'x', email: 'x@example.test' } }));
  await auth.restore(api);
  assert.equal(auth.token(), null);
  assert(!secrets.get('test'));
});

test('session survives an offline restart and clears only a matching unauthorized token', async () => {
  const secrets = new MemorySecrets();
  secrets.set('session', JSON.stringify({ token: 'rk_live_saved', expiresAt: Date.now() + 100_000,
    user: { id: 'x', name: 'User', email: 'x@example.test' } }));
  const auth = new Auth(secrets, 'session', () => {});
  const offline = new RekaApi(async () => { throw new Error('offline'); }, () => auth.token());
  await assert.rejects(auth.restore(offline), /did not respond/);
  assert.equal(auth.token(), 'rk_live_saved');
  auth.expire('old-unrelated-token');
  assert.equal(auth.token(), 'rk_live_saved');
  const unauthorized = new RekaApi(async () => ({ status: 401, json: null }), () => auth.token(), token => auth.expire(token));
  await assert.rejects(unauthorized.me(), /expired/);
  assert.equal(auth.token(), null);
  assert(!secrets.get('session'));
});

test('a sign-out during code exchange cannot restore the session', async () => {
  const auth = new Auth(new MemorySecrets(), 'race', () => {});
  const url = new URL(await auth.begin());
  let finish!: (value: { status: number; json: unknown }) => void;
  const api = new RekaApi(() => new Promise(resolve => { finish = resolve; }), () => auth.token());
  const pending = auth.callback({ code: 'code', state: url.searchParams.get('client_state')! }, api);
  auth.clear();
  finish({ status: 200, json: { token: 'rk_live_late', expires_in: 86400, user: { id: 'x', email: 'x@example.test' } } });
  assert.equal(await pending, false);
  assert.equal(auth.token(), null);
});
