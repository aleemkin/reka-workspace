import { rawHash } from './crypto';
import { Inventory, MAX_NOTE_BYTES, NoteSource, Settings } from './models';

export function foldersFrom(value: string): string[] {
  return [...new Set(value.split('\n').map(line => line.trim().replace(/^\/+|\/+$/g, '')).filter(Boolean))];
}
export function inFolder(path: string, folder: string): boolean {
  return path === folder || path.startsWith(`${folder}/`);
}
export function selected(path: string, settings: Pick<Settings, 'includeFolders' | 'excludeFolders'>): boolean {
  if (!path.toLowerCase().endsWith('.md') || path.split('/').some(part => !part || part.startsWith('.') || part === '..') || path.includes('\\')) return false;
  return (!settings.includeFolders.length || settings.includeFolders.some(folder => inFolder(path, folder))) &&
    !settings.excludeFolders.some(folder => inFolder(path, folder));
}
// Match Core's source-level opt-outs. Excluded text is never sent to the server.
export function ignored(content: string): boolean {
  if (/(?:^|\s)#(?:reka|vr)\/ignore(?:\s|$)/u.test(content)) return true;
  const frontmatter = /^---\s*\n[\s\S]*?\n---\s*\n?/u.exec(content)?.[0];
  return !!frontmatter && /^(?:reka|voice-recall):\s*false\s*$/mu.test(frontmatter);
}
export async function scan(source: NoteSource, settings: Settings, check: () => void = () => {}): Promise<Inventory> {
  const inventory: Inventory = { notes: [], excluded: [], skipped: [] };
  for (const file of source.list().sort((a, b) => a.path.localeCompare(b.path))) {
    check();
    if (!selected(file.path, settings)) continue;
    if (file.size > MAX_NOTE_BYTES) {
      inventory.skipped.push({ path: file.path, message: `Larger than ${MAX_NOTE_BYTES.toLocaleString()} bytes. Split this note to publish it.` });
      continue;
    }
    let content: string | null;
    try { content = await source.read(file.path); }
    catch { inventory.skipped.push({ path: file.path, message: 'Could not read this file. It was left unchanged on Reka.' }); continue; }
    if (content === null) { inventory.skipped.push({ path: file.path, message: 'File moved during the scan. Retry publishing.' }); continue; }
    const size = new TextEncoder().encode(content).length;
    if (ignored(content)) { inventory.excluded.push({ path: file.path, message: 'Excluded by a Reka opt-out.' }); continue; }
    if (size > MAX_NOTE_BYTES || content.trim().length === 0) {
      inventory.skipped.push({ path: file.path, message: size > MAX_NOTE_BYTES ? 'Exceeds the 32,768-byte content limit.' : 'Empty note.' });
      continue;
    }
    inventory.notes.push({ ...file, size, hash: await rawHash(content) });
  }
  return inventory;
}
