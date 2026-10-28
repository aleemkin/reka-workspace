import { challenge, nonce } from './crypto';
import { ApiError, object, RekaApi, text } from '../api/client';

const OPENAI_AUTH = 'https://auth.openai.com';
const RESOURCE = 'https://api.openai.com/v1';
const NEW_CLIENT = 'dynamic_agent_client';
const CALLBACK = '/auth/callback';
const PLAN_SCOPES = ['offline_access', 'resource.invoke', 'chatgpt.tokens.use.direct'];

type Connection = { status: 'connected' | 'disconnected' | 'reconnect_required'; email: string };
type Authorization = { code: string; clientId: string; redirect: string };
type Exchange = (form: URLSearchParams, signal: AbortSignal) => Promise<unknown>;

/**
 * ChatGPTConnection manages OAuth 2.0 PKCE authorization with OpenAI,
 * obtaining subscription-sharing credentials and importing them into the Reka gateway.
 */
export class ChatGPTConnection {
  private attempt?: { controller: AbortController; importing: boolean };
  get connecting(): 'authorizing' | 'importing' | null {
    return this.attempt ? this.attempt.importing ? 'importing' : 'authorizing' : null;
  }

  constructor(
    private api: RekaApi,
    private token: () => string | null,
    private hostId: string,
    private openBrowser: (url: string) => void | Promise<void>,
    private changed: () => void,
    private exchange: Exchange = exchangeCode,
  ) {}

  cancel(): void { this.attempt?.controller.abort(); }

  async status(): Promise<Connection> {
    const data = await this.request('GET', 'ai/connection');
    const status = data.status;
    if (status !== 'connected' && status !== 'disconnected' && status !== 'reconnect_required') {
      throw new Error('Reka returned an unknown ChatGPT connection status.');
    }
    return { status, email: typeof data.email === 'string' ? data.email : '' };
  }

  async verify(): Promise<void> { await this.request('POST', 'ai/connection/check'); }

  async disconnect(): Promise<void> { await this.request('DELETE', 'ai/connection'); }

  async connect(): Promise<void> {
    const session = this.token();
    if (!session) throw new Error('Sign in to Reka before connecting ChatGPT.');
    if (this.attempt) return;
    const attempt = new AbortController();
    this.attempt = { controller: attempt, importing: false };
    const timeout = setTimeout(() => attempt.abort(new Error('ChatGPT sign-in timed out. Please try again.')), 9 * 60_000);
    const ensureCurrent = () => {
      attempt.signal.throwIfAborted();
      if (this.token() !== session) throw new Error('Your Reka session changed. Start ChatGPT sign-in again.');
    };

    try {
      this.changed();
      const start = await this.request('POST', 'ai/connection/start', { phone_host_id: this.hostId });
      ensureCurrent();
      if (start.phone_host_id !== this.hostId || typeof start.expires_at !== 'number' || start.expires_at <= Date.now()) {
        throw new Error('Reka returned an invalid ChatGPT sign-in attempt.');
      }
      const id = text(start.id);
      const clientId = text(start.client_id);
      const verifier = nonce();
      const state = nonce();
      const pkce = await challenge(verifier);
      ensureCurrent();

      const result = await receiveAuthorization(clientId, state, attempt.signal, redirect => {
        const url = new URL('/api/accounts/authorize', OPENAI_AUTH);
        url.search = new URLSearchParams({
          client_id: clientId, response_type: 'code', redirect_uri: redirect,
          scope: ['openid', 'profile', 'email', ...PLAN_SCOPES].join(' '), resource: RESOURCE,
          state, nonce: text(start.nonce), code_challenge_method: 'S256', code_challenge: pkce,
          ext_agent_host_id: this.hostId,
          ...(clientId === NEW_CLIENT ? { agent_name_hint: 'Reka' } : {}),
        }).toString();
        return this.openBrowser(url.toString());
      });
      ensureCurrent();
      const tokens = object(await this.exchange(new URLSearchParams({
        grant_type: 'authorization_code', client_id: result.clientId, code: result.code,
        code_verifier: verifier, redirect_uri: result.redirect, resource: RESOURCE,
      }), attempt.signal));
      ensureCurrent();

      const scope = text(tokens.scope);
      if (!PLAN_SCOPES.every(required => scope.split(/\s+/).includes(required))) {
        throw new Error('Allow ChatGPT plan usage during sign-in to connect your account.');
      }
      const expiry = tokens.expires_in;
      if (typeof expiry !== 'number' || !Number.isInteger(expiry) || expiry < 1 || expiry > 86_400) {
        throw new Error('ChatGPT returned an invalid credential expiry.');
      }
      this.attempt.importing = true;
      this.changed();
      await this.request('POST', 'ai/connection/import', {
        id, credentials: {
          client_id: result.clientId, id_token: text(tokens.id_token), access_token: text(tokens.access_token),
          refresh_token: text(tokens.refresh_token), scope, expires_in: expiry,
        },
      });
      ensureCurrent();
      try {
        await this.verify();
      } catch {
        ensureCurrent();
        throw new Error('ChatGPT is connected. Use Verify connection to check access and resume paused learning.');
      }
    } catch (error) {
      if (attempt.signal.aborted) {
        if (attempt.signal.reason instanceof Error && attempt.signal.reason.name !== 'AbortError') throw attempt.signal.reason;
        return;
      }
      throw error;
    } finally {
      clearTimeout(timeout);
      this.attempt = undefined;
      this.changed();
    }
  }

  private async request(method: string, route: string, data?: unknown): Promise<Record<string, unknown>> {
    try {
      return await this.api.request(method, route, data);
    } catch (error) {
      if (!(error instanceof ApiError) || error.status === 401) throw error;
      switch (error.data?.error) {
        case 'disconnect_before_switching_account':
          throw new Error('Disconnect the current ChatGPT account before connecting a different one.');
        case 'chatgpt_reconnect_required':
          throw new Error('Reconnect ChatGPT to restore learning access.');
        case 'connection_attempt_expired':
          throw new Error('ChatGPT sign-in expired. Start again.');
        case 'chatgpt_plan_permission_required':
        case 'no_eligible_models':
          throw new Error('This ChatGPT account needs plan access and an eligible model for Reka learning.');
        case 'chatgpt_not_configured':
          throw new Error('ChatGPT sign-in is unavailable on this Reka server.');
        default:
          throw new Error('Reka could not complete the ChatGPT request. Try again.');
      }
    }
  }
}

function receiveAuthorization(clientId: string, state: string, signal: AbortSignal,
  open: (redirect: string) => void | Promise<void>): Promise<Authorization> {

  const { createServer } = require('http') as typeof import('node:http');
  return new Promise((resolve, reject) => {
    let redirect = '';
    let settled = false;
    const finish = (error: unknown, result?: Authorization) => {
      if (settled) return;
      settled = true;
      signal.removeEventListener('abort', abort);
      server.close();
      server.closeAllConnections();
      if (result) resolve(result);
      else reject(error);
    };
    const abort = () => finish(signal.reason);
    const server = createServer({ requestTimeout: 10_000, headersTimeout: 5_000 }, (req, res) => {
      const send = (status: number, message: string, written?: () => void) => {
        res.writeHead(status, {
          'Content-Type': 'text/plain; charset=utf-8', 'Cache-Control': 'no-store',
          'Referrer-Policy': 'no-referrer', 'Connection': 'close',
        });
        res.end(message, written);
      };
      if (settled || !redirect || req.method !== 'GET' || !req.url?.startsWith(CALLBACK + '?') ||
        req.headers.host !== new URL(redirect).host) {
        send(404, 'This address is for the Reka sign-in callback.');
        return;
      }
      const url = new URL(req.url, redirect);
      if (url.searchParams.getAll('state').length !== 1 || url.searchParams.get('state') !== state) {
        send(400, 'This sign-in response does not match the open Reka sign-in attempt.');
        return;
      }

      const code = url.searchParams.get('code');
      const issued = url.searchParams.get('client_id');
      const registration = clientId === NEW_CLIENT ? issued : clientId;

      const callback = redirect;
      redirect = '';
      if (url.searchParams.has('error')) {
        const message = 'ChatGPT sign-in was cancelled or declined.';
        send(400, message, () => finish(new Error(message)));
      } else if (!code || !registration || registration === NEW_CLIENT || (issued && issued !== registration)) {
        const message = 'ChatGPT returned an incomplete or mismatched sign-in response.';
        send(400, message, () => finish(new Error(message)));
      } else {
        send(200, 'You can close this tab and return to Obsidian to finish connecting ChatGPT.',
          () => finish(null, { code, clientId: registration, redirect: callback }));
      }
    });
    server.on('error', () => finish(new Error('Obsidian could not open the local ChatGPT sign-in callback.')));
    signal.addEventListener('abort', abort, { once: true });
    if (signal.aborted) { abort(); return; }
    server.listen(0, '127.0.0.1', async () => {
      if (settled) return;
      const address = server.address();
      if (!address || typeof address === 'string') { finish(new Error('Could not open the ChatGPT callback.')); return; }
      redirect = `http://127.0.0.1:${address.port}${CALLBACK}`;
      try { await open(redirect); } catch { finish(new Error('Could not open your browser for ChatGPT sign-in.')); }
    });
  });
}

async function exchangeCode(form: URLSearchParams, signal: AbortSignal): Promise<unknown> {
  const { request } = require('https') as typeof import('node:https');
  const body = form.toString();
  try {
    return await new Promise((resolve, reject) => {
      const exchange = request(`${OPENAI_AUTH}/api/accounts/oauth/token`, {
        method: 'POST', signal: AbortSignal.any([signal, AbortSignal.timeout(20_000)]),
        headers: { 'Content-Type': 'application/x-www-form-urlencoded', 'Content-Length': Buffer.byteLength(body) },
      }, async response => {
        try {
          if (response.statusCode !== 200) throw new Error();
          let result = '';
          for await (const chunk of response.setEncoding('utf8')) {
            result += chunk;
            if (result.length > 1_048_576) throw new Error();
          }
          resolve(JSON.parse(result));
        } catch { response.destroy(); reject(new Error()); }
      });
      exchange.once('error', reject);
      exchange.end(body);
    });
  } catch {
    signal.throwIfAborted();
    throw new Error('ChatGPT could not exchange the sign-in code. Start sign-in again.');
  }
}
