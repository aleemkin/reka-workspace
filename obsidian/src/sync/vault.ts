import type { App, TAbstractFile, TFile } from 'obsidian';
import PouchDB from 'pouchdb-browser';
import { RekaApi } from '../api/client';
import { rawHash } from '../auth/crypto';
import { MAX_NOTE_BYTES, type Binding } from './types';

export interface MarkdownDocument { _id: string; _rev?: string; _deleted?: boolean; note_id: string; content: string; _conflicts?: string[] }
interface FileVersion { hash: string; note_id: string; source_id?: string; deleted: boolean }
interface State { _id: string; _rev?: string; files: Record<string, FileVersion> }
interface Marker { engine: 'couchdb'; vault_id: string; owner_id: string }
export type DatabaseFactory = (name: string, options?: PouchDB.Configuration.DatabaseConfiguration) => PouchDB.Database<MarkdownDocument>;
const markerPath = '.reka.json';
export function validPath(path: string): boolean {
  return new TextEncoder().encode(path).length <= 1024 && path.toLowerCase().endsWith('.md') && path.split('/').every(part => !!part && !part.startsWith('.')) && !/[\\\x00\r\n]/u.test(path);
}
function isFile(file: TAbstractFile | null): file is TFile { return file !== null && 'extension' in file; }
function missing(error: unknown): boolean { return (error as { status?: number })?.status === 404; }
export function queueRename(binding: Binding, from: string, to: string): void {
  for (const [path, receipt] of Object.entries(binding.receipts)) {
    const pending = binding.renames.find(move => move.noteId === receipt.noteId);
    const current = pending?.to ?? path;
    if (current !== from && !current.startsWith(`${from}/`)) continue;
    const target = to + current.slice(from.length);
    if (pending) pending.to = target;
    else binding.renames.push({ from: path, to: target, noteId: receipt.noteId });
  }
  binding.renames = binding.renames.filter(move => move.from !== move.to);
}

async function conflictPath(path: string, identity: string): Promise<string> {
  const parts = path.split('/');
  const base = [...parts.pop()!.slice(0, -3)].slice(0, 40).join('');
  const name = `${base} (Conflict ${identity}).md`;
  const candidate = [...parts, name].join('/');
  return validPath(candidate) ? candidate : `Reka Conflicts/${(await rawHash(path)).slice(0, 12)} ${name}`;
}

/**
 * VaultSync manages two-way synchronization between the local Obsidian markdown vault
 * and the remote CouchDB/PouchDB database, handling move queues and conflict resolution.
 */
export class VaultSync {
  private stopped = false;
  private replication?: PouchDB.Replication.Sync<MarkdownDocument>;
  constructor(private app: App, private api: RekaApi, private deviceId: string,
    private moves: readonly { from: string; to: string; noteId: string }[] = [],
    private database: DatabaseFactory = (name, options) => new PouchDB<MarkdownDocument>(name, { auto_compaction: false, ...options })) {}

  stop(): void { this.stopped = true; this.replication?.cancel(); }
  async run(owner: string, vault: string): Promise<{ files: Record<string, FileVersion>; conflicts: number; skipped: number }> {
    this.check();
    const adapter = this.app.vault.adapter;
    const connected = await this.connection(owner);
    if (connected && connected !== vault) throw new Error('This vault belongs to a different Reka connection.');
    const marker: Marker = { engine: 'couchdb', vault_id: vault, owner_id: owner };
    await adapter.write(markerPath, JSON.stringify(marker));
    const local = this.database(`reka-${owner}-${vault}-${this.deviceId}`);
    const remote = this.database(this.api.replicationURL(vault), { skip_setup: true, fetch: this.api.replicationFetch(vault) });
    try {
      let state: State = { _id: '_local/files', files: {} };
      try { state = await local.get('_local/files') as unknown as State; } catch (error) { if (!missing(error)) throw error; }
      const rows = await local.allDocs({ include_docs: true, conflicts: true });
      const docs = new Map(rows.rows.flatMap(row => row.doc && validPath(row.id) ? [[row.id, row.doc] as const] : []));
      const paths = new Set<string>();
      let skipped = 0, conflicts = 0;
      const writes: MarkdownDocument[] = [];
      for (const file of this.app.vault.getMarkdownFiles()) {
        if (!validPath(file.path)) continue;
        paths.add(file.path);
        const content = await this.app.vault.read(file);
        if (new TextEncoder().encode(content).length > MAX_NOTE_BYTES) { skipped++; continue; }
        let doc = docs.get(file.path);

        if (!doc) {
          const tombstone = await local.allDocs({ keys: [file.path] });
          const row = tombstone.rows[0];
          if (row && 'value' in row && row.value.deleted) doc = { _id: file.path, _rev: row.value.rev, note_id: state.files[file.path]?.source_id ?? crypto.randomUUID(), content: '' };
        }
        if ((!doc || doc.content !== content) && (!state.files[file.path] || state.files[file.path]!.deleted || await rawHash(content) !== state.files[file.path]!.hash)) {
          const move = this.moves.find(item => item.to === file.path);
          const source = move && docs.get(move.from);
          writes.push({ _id: file.path, ...(doc?._rev ? { _rev: doc._rev } : {}),
            note_id: source?.note_id ?? doc?.note_id ?? crypto.randomUUID(), content });
        }
      }
      for (const [path, previous] of Object.entries(state.files)) {
        const doc = docs.get(path);
        if (!previous.deleted && !paths.has(path) && doc) writes.push({ ...doc, _deleted: true });
      }
      this.check();

      if (writes.length) {
        const result = await local.bulkDocs(writes);
        if (result.some(row => 'error' in row)) throw new Error('A note changed during sync. Sync will retry.');
      }
      this.replication = local.sync(remote, { batch_size: 1, batches_limit: 2 });
      await this.replication;
      this.check();
      const replicated = await local.allDocs({ include_docs: true, conflicts: true });
      const next: State = { ...state, files: {} };
      for (const row of replicated.rows) {
        if (!row.doc || !validPath(row.id)) continue;
        const doc = row.doc;

        for (const rev of doc._conflicts ?? []) {
          const branch = await local.get(doc._id, { rev });
          const copy = await conflictPath(doc._id, rev.replace(/[^a-zA-Z0-9-]/g, '').slice(0, 50));
          await this.materialize(copy, branch.content, undefined);
          const existing = await local.allDocs({ keys: [copy] });
          if (!existing.rows.some(row => 'value' in row)) await local.put({ _id: copy, note_id: crypto.randomUUID(), content: branch.content });
          await local.remove(branch);
          conflicts++;
        }
        const expected = writes.find(write => write._id === doc._id)?.content;
        conflicts += await this.materialize(doc._id, doc.content, expected ?? (state.files[doc._id]?.hash ? { hash: state.files[doc._id]!.hash } : undefined));
        next.files[doc._id] = { hash: await rawHash(doc.content), note_id: await rawHash(`${vault}\0${doc.note_id}`), source_id: doc.note_id, deleted: false };
      }
      for (const [path, previous] of Object.entries(state.files)) {
        if (next.files[path] || previous.deleted) continue;
        const file = this.app.vault.getAbstractFileByPath(path);
        if (isFile(file)) {
          const content = await this.app.vault.read(file);
          if (await rawHash(content) !== previous.hash) conflicts += await this.preserve(path, content);
          this.check();
          if (await this.app.vault.read(file) !== content) throw new Error('A note changed during sync. Sync will retry.');
          await this.app.vault.trash(file, true);
        }
        next.files[path] = { ...previous, deleted: true };
      }
      this.check();
      await local.put(next as unknown as MarkdownDocument);
      if (conflicts) await local.replicate.to(remote, { batch_size: 1 });
      return { files: next.files, conflicts, skipped };
    } finally { this.replication = undefined; await Promise.all([local.close(), remote.close()]); }
  }

  private check(): void { if (this.stopped) throw new Error('Sync stopped because the connection changed.'); }
  private async preserve(path: string, content: string): Promise<number> {
    const copy = await conflictPath(path, `${this.deviceId.slice(0, 8)} ${crypto.randomUUID()}`);
    await this.materialize(copy, content); return 1;
  }
  private async materialize(path: string, content: string, expected?: string | { hash: string }): Promise<number> {
    this.check();
    if (!validPath(path) || typeof content !== 'string' || new TextEncoder().encode(content).length > MAX_NOTE_BYTES) throw new Error('Reka returned an invalid Markdown document.');
    const vault = this.app.vault;
    const file = vault.getAbstractFileByPath(path);
    if (file && !isFile(file)) throw new Error(`A folder occupies ${path}.`);
    if (isFile(file)) {
      const current = await vault.read(file);
      if (current === content) return 0;
      const matches = typeof expected === 'string' ? current === expected : expected && await rawHash(current) === expected.hash;
      const preserved = matches ? 0 : await this.preserve(path, current);
      this.check();
      await vault.process(file, latest => { if (latest !== current) throw new Error('A note changed during sync. Sync will retry.'); return content; });
      return preserved;
    }
    let folder = '';
    for (const part of path.split('/').slice(0, -1)) {
      folder = folder ? `${folder}/${part}` : part;
      if (!await vault.adapter.exists(folder)) await vault.createFolder(folder);
    }
    this.check(); await vault.create(path, content); return 0;
  }
  watch(owner: string, vault: string, changed: () => void, failed: (error: unknown) => void): () => void {
    const local = this.database(`reka-${owner}-${vault}-${this.deviceId}`);
    const remote = this.database(this.api.replicationURL(vault), { skip_setup: true, fetch: this.api.replicationFetch(vault) });
    const live = local.sync(remote, { live: true, retry: true, batch_size: 1, batches_limit: 2 });
    live.on('change', changed).on('error', failed).on('denied', failed);
    return () => { live.cancel(); void Promise.all([local.close(), remote.close()]).catch(failed); };
  }
  async resetEmptyConnection(owner: string): Promise<void> {
    await this.connection(owner);
    if (this.app.vault.getMarkdownFiles().length) throw new Error('Download this vault into an empty local vault.');
    await this.app.vault.adapter.remove(markerPath);
  }
  async connection(owner: string): Promise<string | undefined> {
    if (!await this.app.vault.adapter.exists(markerPath)) return;
    const marker = JSON.parse(await this.app.vault.adapter.read(markerPath)) as Marker;
    if (marker.owner_id !== owner) throw new Error('Sign in with the Reka account connected to this vault.');
    if (marker.engine !== 'couchdb') throw new Error('This development vault uses the old sync format. Use a fresh local test vault.');
    return marker.vault_id;
  }
}
