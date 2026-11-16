import { RekaApi, UploadItem } from './api';
import { rawHash } from './crypto';
import { Binding, Issue, MAX_NOTE_BYTES, NoteSource, PublishPlan, PublishReport, Settings, Snapshot } from './models';
import { ignored, inFolder, scan, selected } from './selection';

export function queueRename(binding: Binding, from: string, to: string): void {
  // Coalesce offline A -> B -> C moves into A -> C, keeping the original server identity.
  for (const [path, receipt] of Object.entries(binding.receipts)) {
    const pending = binding.renames.find(rename => rename.noteId === receipt.noteId);
    const current = pending?.to ?? path;
    if (!inFolder(current, from)) continue;
    const target = to + current.slice(from.length);
    if (pending) pending.to = target;
    else binding.renames.push({ from: path, to: target, noteId: receipt.noteId });
  }
  binding.renames = binding.renames.filter(rename => rename.from !== rename.to);
}

export class Publisher {
  constructor(private api: RekaApi, private source: NoteSource,
    private settings: Settings, private checkpoint: () => Promise<void>,
    private check: () => void = () => {}, private progress: (message: string) => void = () => {}) {}

  async prepare(): Promise<PublishPlan> {
    this.check();
    const binding = this.binding();
    this.progress('Reading selected notes…');
    const inventory = await scan(this.source, this.settings, this.check);
    const remote = await this.api.notes(binding.vaultId);
    this.check();
    const eligible = new Set(inventory.notes.map(note => note.path));
    const skipped = new Set(inventory.skipped.map(note => note.path));
    const renames = binding.renames.filter(rename => eligible.has(rename.to)).map(rename => ({ ...rename }));
    // Recover exact-content moves made while the plugin was closed. Ambiguous copies are never guessed.
    const localPaths = new Set(this.source.list().map(file => file.path));
    const candidates = inventory.notes.filter(note => !binding.receipts[note.path] && !remote.some(item => item.path === note.path));
    const absent = Object.entries(binding.receipts).filter(([path]) => !localPaths.has(path) && !renames.some(rename => rename.from === path));
    for (const [from, receipt] of absent) {
      const matches = candidates.filter(note => note.hash === receipt.hash && !renames.some(rename => rename.to === note.path));
      if (matches.length === 1 && absent.filter(([, other]) => other.hash === receipt.hash).length === 1) {
        renames.push({ from, to: matches[0]!.path, noteId: receipt.noteId });
      }
    }
    const moving = new Set(renames.map(rename => rename.from));
    const archives = Object.keys(binding.receipts).filter(path => !eligible.has(path) && !skipped.has(path) && !moving.has(path));
    return { ...inventory, remote, archives, renames };
  }

  async publish(plan: PublishPlan, allowArchives: boolean): Promise<PublishReport> {
    this.check();
    const binding = this.binding();
    const report: PublishReport = { uploaded: 0, unchanged: 0, archived: 0, renamed: 0,
      issues: [...plan.skipped], completedAt: 0 };
    await this.api.requirePublishingContract(binding.vaultId);
    // Reconcile again after the preview: another device may have changed the library meanwhile.
    const remote = new Map((await this.api.notes(binding.vaultId)).map(note => [note.path, note]));
    this.check();
    for (const rename of plan.renames) {
      this.check();
      const old = remote.get(rename.from);
      const target = remote.get(rename.to);
      if (target && target.id !== rename.noteId) {
        throw new Error(`Cannot move “${rename.from}”: “${rename.to}” already exists on Reka. Resolve the duplicate first.`);
      }
      if (old && old.id !== rename.noteId) throw new Error('A renamed note changed identity on Reka. Reconnect and review before publishing.');
      if (old) {
        this.progress(`Moving ${rename.from}…`);
        await this.api.rename(binding.vaultId, rename.from, rename.to);
        remote.delete(rename.from);
        remote.set(rename.to, { ...old, path: rename.to });
      } else if (!target) {
        // The old remote note was removed independently. Upload the new file normally.
        report.issues.push({ path: rename.from, message: 'Original note no longer exists on Reka. The new path will be published as a new note.' });
      }
      this.check();
      const receipt = binding.receipts[rename.from];
      if (receipt && (old || target)) binding.receipts[rename.to] = receipt;
      delete binding.receipts[rename.from];
      binding.renames = binding.renames.flatMap(item => {
        if (item.noteId !== rename.noteId) return [item];
        // A second local move may arrive while the first request is in flight.
        return item.to === rename.to ? [] : [{ ...item, from: rename.to }];
      });
      await this.checkpoint();
      report.renamed++;
    }

    for (let offset = 0; offset < plan.notes.length; offset += 100) {
      this.check();
      const chunk = plan.notes.slice(offset, offset + 100);
      this.progress(`Checking notes ${offset + 1}–${offset + chunk.length} of ${plan.notes.length}…`);
      // Omit enrollment for existing notes, including during manifest comparison: a concurrent device
      // preference change must never be overwritten by a stale value fetched before this sync.
      const needed = new Set(await this.api.manifest(binding.vaultId, chunk.map(note => ({
        path: note.path, raw_hash: note.hash, mtime: note.mtime, size: note.size,
      }))));
      this.check();
      const uploads: UploadItem[] = [];
      for (const note of chunk) {
        if (!needed.has(note.path)) {
          const existing = remote.get(note.path);
          if (!existing) throw new Error('Reka omitted an unknown note from its manifest. Retry publishing.');
          if (existing.lifecycle !== 'active') await this.api.activate(existing.id);
          binding.receipts[note.path] = { noteId: existing.id, hash: note.hash };
          report.unchanged++;
          continue;
        }
        const content = await this.readUnchanged(note, report.issues);
        if (content !== null) uploads.push({ path: note.path, content, raw_hash: note.hash,
          mtime: note.mtime, ...(!remote.has(note.path) ? { enrolled: this.settings.enrollNewNotes } : {}) });
      }
      await this.checkpoint();
      for (const batch of uploadBatches(uploads)) {
        this.check();
        this.progress(`Publishing ${batch.length} note${batch.length === 1 ? '' : 's'}…`);
        const results = await this.api.upload(binding.vaultId, batch);
        this.check();
        for (const result of results) {
          if (!['created', 'updated', 'unchanged'].includes(result.status) || result.error || !result.note_id) {
            report.issues.push({ path: result.path, message: result.error?.startsWith('conflict:')
              ? 'A newer revision exists on Reka. Compare this file with your other device before retrying.'
              : result.error || 'Reka did not accept this note. It remains pending; retry publishing.' });
            continue;
          }
          // Core's whitespace-only fast path can retain an archived/excluded lifecycle.
          const existing = remote.get(result.path);
          if (existing && existing.lifecycle !== 'active') await this.api.activate(result.note_id);
          const sent = batch.find(note => note.path === result.path)!;
          binding.receipts[result.path] = { noteId: result.note_id, hash: sent.raw_hash };
          if (result.status === 'unchanged') report.unchanged++;
          else report.uploaded++;
        }
        await this.checkpoint(); // Never mark a rejected or unacknowledged upload as published.
      }
    }

    if (allowArchives && plan.archives.length) {
      // A file may have been restored while the preview was open. Never archive it from an old snapshot.
      const current = await scan(this.source, this.settings, this.check);
      const protectedPaths = new Set([...current.notes, ...current.skipped].map(note => note.path));
      for (const path of plan.archives) {
        this.check();
        if (protectedPaths.has(path)) { report.issues.push({ path, message: 'File changed after the preview. Archiving was skipped.' }); continue; }
        const receipt = binding.receipts[path];
        const existing = remote.get(path);
        if (existing && existing.id !== receipt?.noteId) {
          report.issues.push({ path, message: 'The server note changed identity. Archiving was skipped.' }); continue;
        }
        if (existing && existing.lifecycle !== 'archived') {
          this.progress(`Archiving ${path}…`);
          await this.api.archive(binding.vaultId, path);
          report.archived++;
        }
        this.check();
        delete binding.receipts[path];
        binding.renames = binding.renames.filter(rename => rename.from !== path);
        await this.checkpoint();
      }
    }
    this.check();
    report.completedAt = Date.now();
    binding.published = true;
    this.settings.lastPublishedAt = report.completedAt;
    await this.checkpoint();
    return report;
  }
  private binding(): Binding {
    const binding = this.settings.binding;
    if (!binding) throw new Error('Connect this Obsidian vault to Reka first.');
    return binding;
  }
  private async readUnchanged(note: Snapshot, issues: Issue[]): Promise<string | null> {
    this.check();
    let content: string | null;
    try { content = await this.source.read(note.path); }
    catch { content = null; }
    if (content === null || ignored(content) || !selected(note.path, this.settings) ||
      new TextEncoder().encode(content).length > MAX_NOTE_BYTES || await rawHash(content) !== note.hash) {
      issues.push({ path: note.path, message: 'File changed after the scan. It was not uploaded; publish again.' });
      return null;
    }
    return content;
  }
}

function uploadBatches(notes: UploadItem[]): UploadItem[][] {
  const batches: UploadItem[][] = [];
  let batch: UploadItem[] = [];
  let size = 0;
  for (const note of notes) {
    const bytes = new TextEncoder().encode(JSON.stringify(note)).length;
    if (batch.length && (batch.length >= 20 || size + bytes > 512 * 1024)) {
      batches.push(batch); batch = []; size = 0;
    }
    batch.push(note); size += bytes;
  }
  if (batch.length) batches.push(batch);
  return batches;
}
