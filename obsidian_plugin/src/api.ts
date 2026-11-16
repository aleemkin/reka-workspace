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
export interface UploadItem { path: string; content: string; raw_hash: string; mtime: number; enrolled?: boolean }
export interface UploadResult { path: string; status: string; note_id: string; error?: string }

export class RekaApi {
  constructor(private transport: Transport, private token: () => string | null,
    private expired: (token: string) => void = () => {}, private timeoutMs = 120_000) {}

  async request(method: string, route: string, body?: unknown, authenticated = true, binary?: { data: ArrayBuffer; type: string; key: string }): Promise<Record<string, unknown>> {
    // Only relative routes can be supplied; credentials always go to the fixed Reka origin.
    const url = new URL(route, `${SERVER}/api/v1/`);
    if (url.origin !== SERVER || !url.pathname.startsWith('/api/v1/') ||
      !/^[a-z]/i.test(route) || /[\\#\u0000-\u0020]/u.test(route) || route.includes('..')) throw new Error('Invalid API route.');
    const bearer = authenticated ? this.token() : null;
    if (authenticated && !bearer) throw new ApiError(401, 'Sign in to Reka to continue.');
    const headers: Record<string, string> = { Accept: 'application/json' };
    if (bearer) headers.Authorization = `Bearer ${bearer}`;
    if (body !== undefined) headers['Content-Type'] = 'application/json';
    if (binary) { headers['Content-Type'] = binary.type; headers['Idempotency-Key'] = binary.key; }
    let response: HttpResponse;
    let timer: ReturnType<typeof setTimeout> | undefined;
    try {
      response = await Promise.race([
        this.transport({ url: url.toString(), method, headers,
          ...(binary ? { body: binary.data } : body === undefined ? {} : { body: JSON.stringify(body) }) }),
        new Promise<never>((_, reject) => { timer = setTimeout(() => reject(new Error('timeout')), this.timeoutMs); }),
      ]);
    } catch {
      throw new Error('Reka did not respond. Check your connection and retry; reopen the view to reconcile accepted work.');
    } finally { if (timer !== undefined) clearTimeout(timer); }
    if (response.status === 401) {
      if (bearer) this.expired(bearer);
      throw new ApiError(401, 'Your Reka session has expired. Sign in again; your publishing connection is saved.');
    }
    if (response.status < 200 || response.status >= 300) {
      const messages: Record<number, string> = {
        400: 'Reka rejected the request. Check the deployed API and native OAuth registration.',
        403: 'This account cannot access the selected vault.',
        404: 'This vault or note is unavailable to your account.',
        409: 'This note changed elsewhere. Review it and retry.',
        413: 'The request is too large for the server.',
        429: 'Reka is busy. Wait a moment before trying again.',
      };
      throw new ApiError(response.status, messages[response.status] ?? 'Reka could not complete the request. Try again later.', response.json && typeof response.json === 'object' ? object(response.json) : undefined);
    }
    return response.status === 204 ? {} : object(response.json);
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
        const row = object(value);
        if (typeof row.enrolled !== 'boolean') throw new Error('Invalid note enrollment from Reka.');
        notes.push({ id: text(row.id), path: text(row.path), lifecycle: text(row.lifecycle), enrolled: row.enrolled });
      }
      cursor = typeof data.cursor === 'string' ? data.cursor : '';
      if (cursor && cursors.has(cursor)) throw new Error('Reka repeated a note cursor. Publishing stopped safely.');
      cursors.add(cursor);
    } while (cursor);
    return notes;
  }
  async manifest(vaultId: string, notes: unknown[]): Promise<string[]> {
    const data = await this.request('POST', `vaults/${encodeURIComponent(vaultId)}/sync/manifest`, { full: false, notes });
    if (!Array.isArray(data.need_upload) || data.need_upload.some(path => typeof path !== 'string')) {
      throw new Error('Invalid manifest response from Reka.');
    }
    const sent = new Set(notes.map(note => object(note).path));
    if (data.need_upload.some(path => !sent.has(path))) throw new Error('Reka requested an unknown note. Publishing stopped.');
    return data.need_upload as string[];
  }
  async requirePublishingContract(vaultId: string): Promise<void> {
    // An empty partial comparison cannot change notes on either the old or new server.
    // Check before sending real manifests, whose omitted enrollment the old server treated as false.
    const data = await this.request('POST', `vaults/${encodeURIComponent(vaultId)}/sync/manifest`, { full: false, notes: [] });
    if (data.preserves_enrollment !== true) {
      throw new Error('Update and restart Core before publishing. This server does not yet preserve practice preferences during sync.');
    }
  }
  async upload(vaultId: string, notes: UploadItem[]): Promise<UploadResult[]> {
    const data = await this.request('POST', `vaults/${encodeURIComponent(vaultId)}/sync/notes`, { notes });
    if (!Array.isArray(data.results) || data.results.length !== notes.length) throw new Error('Incomplete upload results. Retry publishing to reconcile.');
    const paths = new Set(notes.map(note => note.path));
    return data.results.map(value => {
      const row = object(value);
      const path = text(row.path);
      if (!paths.delete(path)) throw new Error('Invalid upload result path.');
      return { path, status: text(row.status), note_id: typeof row.note_id === 'string' ? row.note_id : '',
        ...(typeof row.error === 'string' && row.error ? { error: friendlyAdmission(row.error) } : {}) };
    });
  }
  async rename(vaultId: string, from: string, to: string): Promise<void> {
    await this.request('POST', `vaults/${encodeURIComponent(vaultId)}/notes/rename`, { old_path: from, new_path: to });
  }
  async archive(vaultId: string, path: string): Promise<void> {
    await this.request('DELETE', `vaults/${encodeURIComponent(vaultId)}/notes?path=${encodeURIComponent(path)}`);
  }
  async activate(noteId: string): Promise<void> {
    await this.request('PATCH', `notes/${encodeURIComponent(noteId)}`, { lifecycle: 'active' });
  }
}

function friendlyAdmission(message: string): string {
  if (message.includes('chatgpt_connection_required') || message.includes('chatgpt_reconnect_required')) return 'Connect your ChatGPT account in Reka, then publish again.';
  if (message.includes('exceeds_model_token_budget')) return 'This note exceeds the selected model’s token budget. Split it or choose a supported model with more context.';
  if (message.includes('usage_limit')) return 'Check ChatGPT settings → Usage, then retry when allowance is available.';
  return message.startsWith('conflict:') ? 'conflict:' : 'Reka did not accept this note. It remains pending; retry publishing.';
}
