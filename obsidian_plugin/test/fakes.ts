import assert from 'node:assert/strict';
import { RekaApi, HttpRequest, HttpResponse } from '../src/api';
import { Secrets } from '../src/auth';
import { NoteSource, RemoteNote, Settings, defaultSettings } from '../src/models';
import { Publisher } from '../src/publisher';

export class MemorySecrets implements Secrets {
  values = new Map<string, string>();
  get(key: string): string | null { return this.values.get(key) || null; }
  set(key: string, value: string): void { this.values.set(key, value); }
}
export class Source implements NoteSource {
  files = new Map<string, { content: string; mtime: number }>();
  unreadable = new Set<string>();
  set(path: string, content: string, mtime = 10): this { this.files.set(path, { content, mtime }); return this; }
  list() { return [...this.files].map(([path, file]) => ({ path, mtime: file.mtime, size: new TextEncoder().encode(file.content).length })); }
  async read(path: string): Promise<string | null> {
    if (this.unreadable.has(path)) throw new Error('read failure');
    return this.files.get(path)?.content ?? null;
  }
}
export class Server {
  calls: HttpRequest[] = [];
  notes = new Map<string, RemoteNote & { hash: string; mtime: number; content: string }>();
  reject = new Set<string>();
  conflicts = new Set<string>();
  timeoutAfterCommit = false;
  nextId = 1;
  async transport(request: HttpRequest): Promise<HttpResponse> {
    this.calls.push(request);
    assert.equal(request.headers.Authorization, 'Bearer rk_live_test');
    const url = new URL(request.url);
    assert.equal(url.origin, 'https://reka.aleemk.in');
    const data = request.body ? JSON.parse(String(request.body)) : {};
    if (request.method === 'GET' && url.pathname.endsWith('/notes')) {
      return { status: 200, json: { notes: [...this.notes.values()], cursor: '' } };
    }
    if (url.pathname.endsWith('/manifest')) {
      assert.equal(data.full, false, 'a partial inventory must never archive other devices’ notes');
      const needed: string[] = [];
      for (const note of data.notes) {
        const existing = this.notes.get(note.path);
        if (existing && typeof note.enrolled === 'boolean') existing.enrolled = note.enrolled;
        if (!existing || existing.hash !== note.raw_hash || existing.lifecycle === 'archived') needed.push(note.path);
      }
      return { status: 200, json: { need_upload: needed, unchanged: data.notes.length - needed.length, preserves_enrollment: true } };
    }
    if (url.pathname.endsWith('/sync/notes')) {
      const results = data.notes.map((note: { path: string; raw_hash: string; content: string; mtime: number; enrolled?: boolean }) => {
        if (this.reject.has(note.path)) return { path: note.path, status: 'failed', error: 'private database error' };
        const previous = this.notes.get(note.path);
        if (this.conflicts.has(note.path)) return { path: note.path, status: 'unchanged', note_id: previous?.id, error: 'conflict: client modification time is older than current revision' };
        const row = { id: previous?.id ?? `note-${this.nextId++}`, path: note.path,
          lifecycle: previous?.lifecycle ?? 'active', hash: note.raw_hash,
          mtime: note.mtime, content: note.content, enrolled: note.enrolled ?? previous?.enrolled ?? false };
        this.notes.set(note.path, row);
        return { path: note.path, status: previous ? 'updated' : 'created', note_id: row.id };
      });
      if (this.timeoutAfterCommit) { this.timeoutAfterCommit = false; throw new Error('connection lost after commit'); }
      return { status: 200, json: { results } };
    }
    if (url.pathname.endsWith('/notes/rename')) {
      const row = this.notes.get(data.old_path);
      if (!row) return { status: 500, json: {} };
      assert(!this.notes.has(data.new_path));
      this.notes.delete(data.old_path);
      this.notes.set(data.new_path, { ...row, path: data.new_path });
      return { status: 200, json: { note_id: row.id, path: data.new_path, relinked: false } };
    }
    if (request.method === 'DELETE') {
      const row = this.notes.get(url.searchParams.get('path')!);
      if (row) row.lifecycle = 'archived';
      return { status: 200, json: { status: 'archived' } };
    }
    if (request.method === 'PATCH') {
      const id = url.pathname.split('/').at(-1);
      const row = [...this.notes.values()].find(note => note.id === id)!;
      row.lifecycle = data.lifecycle;
      return { status: 200, json: row };
    }
    throw new Error(`Unhandled fixture request ${request.method} ${url.pathname}`);
  }
  seed(path: string, enrolled = false): void {
    this.notes.set(path, { id: `remote-${this.nextId++}`, path, enrolled,
      lifecycle: 'active', hash: 'old', mtime: 1, content: 'Original content' });
  }
}
export function fixture() {
  const source = new Source();
  const server = new Server();
  const settings: Settings = { ...defaultSettings(), binding: {
    ownerId: 'owner', vaultId: 'vault', localName: 'Study', receipts: {}, renames: [], published: false,
  } };
  const saved: Settings[] = [];
  const api = new RekaApi(request => server.transport(request), () => 'rk_live_test');
  const publisher = new Publisher(api, source, settings, async () => { saved.push(structuredClone(settings)); });
  const publish = async (archives = false) => publisher.publish(await publisher.prepare(), archives);
  return { source, server, settings, saved, api, publisher, publish };
}
