import { RemoteNote, RemoteVault, SERVER, User } from './models';

export interface HttpRequest {
  url: string; method: string; headers: Record<string, string>; body?: string | ArrayBuffer;
}
export interface HttpResponse { status: number; json: unknown }
export type Transport = (request: HttpRequest) => Promise<HttpResponse>;
export class ApiError extends Error {
  constructor(public readonly status: number, message: string, public readonly data?: Record<string, unknown>) { super(message); }
}
export function object(value: unknown): Record<string, unknown> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) {
    throw new Error('Reka returned an unexpected response. Please update the plugin and server.');
  }
  return value as Record<string, unknown>;
}
export function text(value: unknown): string {
  if (typeof value !== 'string' || !value) throw new Error('Reka returned an incomplete response.');
  return value;
}
export function userFrom(value: unknown): User {
  const row = object(value);
  return { id: text(row.id), email: text(row.email), name: typeof row.name === 'string' ? row.name : '' };
}
function noteFrom(value: unknown): RemoteNote {
  const row = object(value);
  if (typeof row.enrolled !== 'boolean') throw new Error('Invalid note enrollment from Reka.');
  const state = row.extraction_state;
  return {
    id: text(row.id),
    path: text(row.path),
    lifecycle: text(row.lifecycle),
    enrolled: row.enrolled,
    ...(state === 'pending' || state === 'done' || state === 'skipped' || state === 'failed' ? { extractionState: state } : {}),
  };
}
/**
 * RekaApi handles authenticated REST requests to the Reka Gateway API server,
 * providing bearer token injection, timeout handling, and typed error transformations.
 */
export class RekaApi {
  constructor(private transport: Transport, private token: () => string | null,
    private expired: (token: string) => void = () => {}, private timeoutMs = 120_000) {}

  async request(method: string, route: string, body?: unknown, authenticated = true): Promise<Record<string, unknown>> {
    const url = this.url(route);
    const bearer = authenticated ? this.bearer() : null;
    const headers: Record<string, string> = { Accept: 'application/json' };
    if (bearer) headers.Authorization = `Bearer ${bearer}`;
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    let response: HttpResponse;
    try {
      response = await this.sendTransport({ url: url.toString(), method, headers,
        ...(body === undefined ? {} : { body: JSON.stringify(body) }) });
    } catch {
      throw new Error('Reka did not respond. Check your connection and retry; reopen the view to reconcile accepted work.');
    }
    this.checkSession(response.status, bearer);
    if (response.status < 200 || response.status >= 300) {
      const messages: Record<number, string> = {
        400: 'Reka rejected the request. Check the deployed API and native OAuth registration.',
        403: 'This account cannot access the selected vault.',
        404: 'This vault or note is unavailable to your account.',
        409: 'This note changed elsewhere. Review it and retry.',
        413: 'The request is too large for the server.',
        429: 'Reka is busy. Wait a moment before trying again.',
      };
      throw new ApiError(response.status, messages[response.status] ?? 'Reka could not complete the request. Try again later.', response.json && typeof response.json === 'object' && !Array.isArray(response.json) ? object(response.json) : undefined);
    }
    return response.status === 204 ? {} : object(response.json);
  }
  private async sendTransport(request: HttpRequest, timeoutMs = this.timeoutMs): Promise<HttpResponse> {
    let timer: ReturnType<typeof setTimeout> | undefined;
    try {
      return await Promise.race([
        this.transport(request),
        new Promise<never>((_, reject) => { timer = setTimeout(() => reject(new Error('timeout')), timeoutMs); }),
      ]);
    } finally { if (timer !== undefined) clearTimeout(timer); }
  }
  async uploadRecording(route: string, blob: Blob): Promise<Record<string, unknown>> {
    const bytes = await blob.arrayBuffer();
    const digest = await crypto.subtle.digest('SHA-256', bytes);
    const sha256 = Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, '0')).join('');
    const grant = await this.request('POST', `${route}/recording`, { size: bytes.byteLength, sha256 });
    const upload = new URL(text(grant.url));
    const loopback = ['localhost', '127.0.0.1', '[::1]'];
    const local = loopback.includes(new URL(SERVER).hostname) && loopback.includes(upload.hostname);
    const cloud = upload.protocol === 'https:' && /^[a-f0-9]{32}\.r2\.cloudflarestorage\.com$/u.test(upload.hostname);
    if ((!cloud && !(local && ['http:', 'https:'].includes(upload.protocol))) || upload.username || upload.password ||
      upload.hash || !upload.searchParams.has('X-Amz-Signature')) throw new Error('Invalid recording upload destination.');
    const headers = { 'If-None-Match': '*' };
    const deadline = Date.now() + this.timeoutMs;
    const controller = new AbortController();
    let timedOut = false;
    const timer = setTimeout(() => { timedOut = true; controller.abort(); }, this.timeoutMs);
    let status: number | null = null;
    try {
      status = (await fetch(upload, {
        method: 'PUT', body: bytes, headers,
        redirect: 'error', credentials: 'omit', signal: controller.signal,
      })).status;
    } catch {
      const remaining = deadline - Date.now();
      if (!timedOut && remaining > 0) {
        try {
          status = (await this.sendTransport({ url: upload.toString(), method: 'PUT', headers, body: bytes }, remaining)).status;
        } catch (err) {
          if (err instanceof Error && err.message === 'timeout') timedOut = true;
        }
      }
    } finally { clearTimeout(timer); }
    if (status !== null && (status < 200 || status >= 300) && status !== 412) throw new Error('Recording upload failed. Try again.');
    try {
      return await this.request('POST', `${route}/recording/confirm`, { key: text(grant.key) });
    } catch (error) {
      if (status !== null) {
        if (error instanceof ApiError && error.status === 409) {
          throw new ApiError(409, error.data?.error === 'recording is not available yet'
            ? 'Recording upload could not be verified by storage. Try again.'
            : 'This question was already submitted or skipped.', error.data);
        }
        throw error;
      }
      throw new Error(timedOut
        ? 'The recording upload was interrupted. Submit the same recording again.'
        : 'Recording upload failed. Check your connection and try again.');
    }
  }

  async openStream(route: string, body: unknown, signal: AbortSignal): Promise<Response> {
    const url = this.url(route);
    const bearer = this.bearer();
    const response = await fetch(url, {
      method: 'POST',
      headers: { Accept: 'text/event-stream', 'Content-Type': 'application/json', Authorization: `Bearer ${bearer}` },
      body: JSON.stringify(body), signal, redirect: 'error', credentials: 'omit', cache: 'no-store',
    });
    this.checkSession(response.status, bearer);
    if (!response.ok) {
      const data: unknown = await response.json().catch(() => null);
      throw new ApiError(response.status, 'Reka could not start the reply.',
        data && typeof data === 'object' && !Array.isArray(data) ? object(data) : undefined);
    }
    if (!response.body || !response.headers.get('Content-Type')?.startsWith('text/event-stream')) {
      throw new Error('Reka returned an invalid reply stream.');
    }
    return response;
  }

  async openSpeech(route: string, body: unknown, signal: AbortSignal): Promise<Response> {
    const response = await this.audioRequest(route, signal, body);
    if (!response.body || !response.headers.get('Content-Type')?.startsWith('application/x-ndjson')) {
      throw new Error('Reka returned an invalid speech stream.');
    }
    return response;
  }

  async speechRevision(route: string, signal: AbortSignal): Promise<string> {
    const response = await this.audioRequest(route, signal);
    return text(object(await response.json()).revision);
  }

  async speechPreview(voice: string, signal: AbortSignal): Promise<Blob> {
    const response = await this.audioRequest(`speech/previews/english_2026-10/${encodeURIComponent(voice)}`, signal);
    return response.blob();
  }

  private async audioRequest(route: string, signal: AbortSignal, body?: unknown): Promise<Response> {
    const bearer = this.bearer();
    const response = await fetch(this.url(route), {
      method: body ? 'POST' : 'GET',
      headers: { Authorization: `Bearer ${bearer}`, ...(body ? { 'Content-Type': 'application/json' } : {}) },
      body: body ? JSON.stringify(body) : undefined, signal, redirect: 'error', credentials: 'omit',
      cache: body ? 'no-store' : 'default',
    }).catch(error => {
      if (signal.aborted) throw error;
      throw new Error('Could not connect to Reka for audio. Check your connection and retry.');
    });
    this.checkSession(response.status, bearer);
    if (!response.ok) {
      const messages: Record<number, string> = {
        404: 'This question, feedback, or preview is unavailable.',
        422: 'There is no supported text to read for this item.',
        429: 'Read aloud is busy or rate limited. Wait a moment and try again.',
      };
      throw new ApiError(response.status, messages[response.status] ?? 'The Reka speech service is unavailable. Try again later.');
    }
    return response;
  }

  private url(route: string): URL {
    const url = new URL(route, `${SERVER}/api/v1/`);
    if (url.origin !== SERVER || !url.pathname.startsWith('/api/v1/') ||
      !/^[a-z]/i.test(route) || /[\\#\u0000-\u0020]/u.test(route) || route.includes('..')) throw new Error('Invalid API route.');
    return url;
  }

  private bearer(): string {
    const token = this.token();
    if (!token) throw new ApiError(401, 'Sign in to Reka to continue.');
    return token;
  }

  private checkSession(status: number, bearer: string | null): void {
    if (status !== 401) return;
    if (bearer) this.expired(bearer);
    throw new ApiError(401, 'Your Reka session has expired. Sign in again; your vault connection is saved.');
  }

  replicationURL(vault: string): string { return `${SERVER}/api/v1/vaults/${encodeURIComponent(vault)}/sync`; }
  replicationFetch(vault: string): typeof fetch {
    const root = this.replicationURL(vault);
    return (async (input: RequestInfo | URL, options?: RequestInit) => {
      const url = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url;
      if (url !== root && !url.startsWith(`${root}/`) && !url.startsWith(`${root}?`)) throw new Error('Invalid replication destination.');
      const bearer = this.token();
      if (!bearer) throw new ApiError(401, 'Sign in to sync your notes.');
      const response = await this.transport({ url, method: options?.method ?? 'GET',
        headers: { Accept: 'application/json', 'Content-Type': 'application/json', Authorization: `Bearer ${bearer}` },
        ...(typeof options?.body === 'string' ? { body: options.body } : {}) });
      if (response.status === 401) this.expired(bearer);
      return new Response(options?.method === 'HEAD' ? null : JSON.stringify(response.json), { status: response.status, headers: { 'Content-Type': 'application/json' } });
    }) as typeof fetch;
  }
  async me(): Promise<User> { return userFrom((await this.request('GET', 'auth/me')).user); }
  async vaults(): Promise<RemoteVault[]> {
    const data = await this.request('GET', 'vaults');
    if (!Array.isArray(data.vaults)) throw new Error('Invalid vault list from Reka.');
    return data.vaults.map(value => {
      const row = object(value);
      return { id: text(row.id), name: text(row.name), user_id: text(row.user_id) };
    });
  }
  async connect(vaultId: string, name: string): Promise<RemoteVault> {
    const row = object((await this.request('POST', 'vaults', { vault_id: vaultId, name })).vault);
    return { id: text(row.id), name: text(row.name), user_id: text(row.user_id) };
  }
  async notes(vaultId: string): Promise<RemoteNote[]> {
    const notes: RemoteNote[] = [];
    const cursors = new Set<string>();
    let cursor = '';
    do {
      const data = await this.request('GET', `vaults/${encodeURIComponent(vaultId)}/notes?lifecycle=all&limit=200${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}`);
      if (!Array.isArray(data.notes) && data.notes !== null) throw new Error('Invalid note list from Reka.');
      for (const value of (data.notes ?? []) as unknown[]) {
        notes.push(noteFrom(value));
      }
      cursor = typeof data.cursor === 'string' ? data.cursor : '';
      if (cursor && cursors.has(cursor)) throw new Error('Reka repeated a note cursor. Sync stopped safely.');
      cursors.add(cursor);
    } while (cursor);
    return notes;
  }
  async setNoteEnrollment(noteId: string, enrolled: boolean): Promise<RemoteNote> {
    const data = await this.request('PATCH', `notes/${encodeURIComponent(noteId)}`, { enrolled });
    return noteFrom(data);
  }
}

export function messageOf(error: unknown): string {
  return error instanceof Error ? error.message : 'Something went wrong. Please try again.';
}
