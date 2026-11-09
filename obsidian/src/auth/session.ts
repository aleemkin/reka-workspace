import { challenge, nonce } from './crypto';
import { RekaApi, text, userFrom } from '../api/client';
import { SERVER, type User } from '../api/models';

export const CLIENT_ID = 'obsidian';
export const REDIRECT_URI = 'obsidian://reka/auth';

export interface Session { token: string; expiresAt: number; user: User }

export interface Secrets { get(key: string): string | null; set(key: string, value: string): void }
interface PendingLogin { verifier: string; state: string; expiresAt: number }

/**
 * Auth coordinates user authentication sessions, storing tokens securely via SecretStorage
 * and executing Google OAuth PKCE flows for desktop and mobile clients.
 */
export class Auth {
  session: Session | null = null;
  private generation = 0;
  constructor(private secrets: Secrets, private key: string, private changed: () => void,
    private now: () => number = Date.now) {}
  token(): string | null {
    return this.session && this.session.expiresAt > this.now() ? this.session.token : null;
  }
  async restore(api: RekaApi): Promise<void> {
    const raw = this.secrets.get(this.key);
    if (!raw) return;
    try {
      const session = JSON.parse(raw) as Session;
      if (!validSessionToken(session.token) || !Number.isFinite(session.expiresAt) ||
        session.expiresAt <= this.now()) { this.clear(); return; }
      this.session = { token: session.token, expiresAt: session.expiresAt, user: userFrom(session.user) };
    } catch { this.clear(); return; }

    const current = this.session;
    const user = await api.me();
    if (this.session === current) {
      this.session = { ...current, user };
      this.persist();
    }
  }
  async development(api: RekaApi): Promise<void> {
    if (!['localhost', '127.0.0.1', '[::1]'].includes(new URL(SERVER).hostname)) throw new Error('Development login requires a loopback build.');
    const data = await api.request('POST', 'auth/development', {}, false);
    this.session = { token: text(data.token), expiresAt: this.now() + 86400_000, user: userFrom(data.user) };
    this.persist(); this.changed();
  }
  async begin(): Promise<string> {
    const pending: PendingLogin = { verifier: nonce(), state: nonce(), expiresAt: this.now() + 10 * 60_000 };
    const pkce = await challenge(pending.verifier);
    this.secrets.set(`${this.key}-pending`, JSON.stringify(pending));
    const url = new URL(`${SERVER}/api/v1/auth/google/login`);
    url.search = new URLSearchParams({ client_id: CLIENT_ID, redirect_uri: REDIRECT_URI,
      client_state: pending.state, code_challenge: pkce, code_challenge_method: 'S256' }).toString();
    return url.toString();
  }
  async callback(params: Record<string, string>, api: RekaApi): Promise<boolean> {
    const raw = this.secrets.get(`${this.key}-pending`);
    if (!raw) return false;
    let pending: PendingLogin;
    try { pending = JSON.parse(raw) as PendingLogin; } catch { return false; }
    if (pending.state !== params.state) return false;
    this.secrets.set(`${this.key}-pending`, '');
    if (pending.expiresAt <= this.now()) throw new Error('Sign-in timed out. Start sign-in again.');
    if (params.error || !params.code) throw new Error('Google sign-in was cancelled or rejected. Please try again.');
    const generation = ++this.generation;
    const data = await api.request('POST', 'auth/exchange', {
      code: params.code, client_id: CLIENT_ID, redirect_uri: REDIRECT_URI, verifier: pending.verifier,
    }, false);
    const token = text(data.token);
    if (!validSessionToken(token) || typeof data.expires_in !== 'number' ||
      !Number.isFinite(data.expires_in) || data.expires_in <= 0 || data.expires_in > 86400) {
      throw new Error('Reka returned an invalid session.');
    }
    const session = { token, expiresAt: this.now() + data.expires_in * 1000, user: userFrom(data.user) };
    if (generation !== this.generation) return false;
    this.session = session;
    this.persist();
    this.changed();
    return true;
  }
  expire(token: string): void {
    if (this.session?.token === token) { this.clear(); this.changed(); }
  }
  clear(): void {
    this.generation++;
    this.session = null;
    this.secrets.set(this.key, '');
    this.secrets.set(`${this.key}-pending`, '');
  }
  private persist(): void { this.secrets.set(this.key, JSON.stringify(this.session)); }
}

function validSessionToken(value: unknown): value is string {
  return typeof value === 'string' && value.length <= 8192 &&
    /^[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+$/.test(value);
}
