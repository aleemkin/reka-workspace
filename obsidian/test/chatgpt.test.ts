import assert from 'node:assert/strict';
import { createRequire } from 'node:module';
import { test } from 'node:test';
import { RekaApi } from '../src/api/client';
import { ChatGPTConnection } from '../src/auth/chatgpt';
import { challenge } from '../src/auth/crypto';

Object.defineProperty(globalThis, 'require', { value: createRequire(import.meta.url), configurable: true });

const host = 'urn:uuid:fcfc3fb0-0f5b-4a2f-bc68-88df77c9bd99';
const planScopes = 'offline_access resource.invoke chatgpt.tokens.use.direct';
const issued = 'oaiapp_fixture';

function fixture(registered = 'dynamic_agent_client') {
  const requests: { route: string; body: unknown }[] = [];
  let session = 'test-session';
  const token = () => session;
  const api = new RekaApi(async request => {
    const route = new URL(request.url).pathname.replace('/api/v1/', '');
    const body = typeof request.body === 'string' ? JSON.parse(request.body) : undefined;
    requests.push({ route, body });
    return { status: 200, json: route === 'ai/connection/start' ? {
      id: 'attempt', nonce: 'server-nonce', client_id: registered, phone_host_id: host, expires_at: Date.now() + 60_000,
    } : {} };
  }, token);
  return { requests, api, token, switchSession: () => { session = 'different-session'; } };
}

function callback(url: URL, state = url.searchParams.get('state')!, clientId = issued): URL {
  const target = new URL(url.searchParams.get('redirect_uri')!);
  target.search = new URLSearchParams({ code: 'auth-code', state, client_id: clientId }).toString();
  return target;
}

function browserCallback() {
  let resolve!: (url: URL) => void;
  const promise = new Promise<URL>(receive => { resolve = receive; });
  return { promise, open: (url: string) => resolve(new URL(url)) };
}

test('ChatGPT connects through a single loopback callback with PKCE and verifies the imported connection', { timeout: 5000 }, async () => {
  const { requests, api, token } = fixture();
  const browser = browserCallback();
  const connection = new ChatGPTConnection(api, token, host, browser.open, () => {}, async form => {
    const url = await browser.promise;
    assert.equal(await challenge(form.get('code_verifier')!), url.searchParams.get('code_challenge'));
    return { access_token: 'access', refresh_token: 'refresh', id_token: 'identity', scope: planScopes, expires_in: 3600 };
  });

  const connecting = connection.connect();
  try {
    const url = await browser.promise;
    assert.equal(url.origin, 'https://auth.openai.com');
    assert.equal(callback(url).hostname, '127.0.0.1');
    assert.equal((await fetch(callback(url, 'wrong-state'))).status, 400);
    assert.equal((await fetch(callback(url))).status, 200);
    await connecting;
    assert.deepEqual(requests.map(({ route }) => route), [
      'ai/connection/start', 'ai/connection/import', 'ai/connection/check',
    ]);
    assert.equal((requests[1]?.body as { credentials: { client_id: string } }).credentials.client_id, issued);
  } finally { connection.cancel(); await connecting; }
});

test('ChatGPT reconnection rejects a different client registration before exchanging the code', { timeout: 5000 }, async () => {
  const { requests, api, token } = fixture(issued);
  const browser = browserCallback();
  const connection = new ChatGPTConnection(api, token, host, browser.open, () => {},
    async () => assert.fail('Unexpected exchange'));
  const connecting = connection.connect();
  const rejected = assert.rejects(connecting, /mismatched sign-in/);
  try {
    const url = await browser.promise;
    assert.equal(url.searchParams.get('client_id'), issued);
    assert.equal(url.searchParams.has('agent_name_hint'), false);
    assert.equal((await fetch(callback(url, undefined, 'oaiapp_different'))).status, 400);
    await rejected;
    assert.equal(requests.length, 1);
  } finally { connection.cancel(); }
});

test('ChatGPT credentials cannot be imported after switching Reka sessions', { timeout: 5000 }, async () => {
  const { requests, api, token, switchSession } = fixture();
  const browser = browserCallback();
  const connection = new ChatGPTConnection(api, token, host, browser.open, () => {}, async () => {
    switchSession();
    return { access_token: 'access', refresh_token: 'refresh', id_token: 'identity', scope: planScopes, expires_in: 3600 };
  });
  const connecting = connection.connect();
  const rejected = assert.rejects(connecting, /session changed/);
  try {
    assert.equal((await fetch(callback(await browser.promise))).status, 200);
    await rejected;
    assert.equal(requests.length, 1);
  } finally { connection.cancel(); }
});
