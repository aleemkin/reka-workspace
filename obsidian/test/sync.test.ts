import assert from 'node:assert/strict';
import { test } from 'node:test';
import PouchDB from 'pouchdb-browser';
import { RekaApi } from '../src/api/client';
import { VaultSync, MarkdownDocument, DatabaseFactory, validPath } from '../src/sync/vault';
import { MemoryVault } from './sync-fixtures';

const api = new RekaApi(async () => { throw new Error('Network is injected by the replication fixture.'); }, () => 'session');
function setup() {
  const namespace = crypto.randomUUID();
  const databases = new Set<string>();
  const factory: DatabaseFactory = name => {
    const id = `${namespace}-${name.startsWith('https:') ? 'server' : name}`;
    databases.add(id); return new PouchDB<MarkdownDocument>(id);
  };
  const first = new MemoryVault(), second = new MemoryVault();
  const sync = (vault: MemoryVault, device: string, moves: { from: string; to: string; noteId: string }[] = []) => new VaultSync(vault.app(), api, device, moves, factory);
  const clean = async () => { for (const name of databases) await new PouchDB(name).destroy(); };
  return { first, second, sync, clean, factory };
}

test('offline divergent revisions preserve both edits as real conflict notes', async () => {
  const f = setup();
  try {
    f.first.contents.set('Recall.md', 'Original');
    await f.sync(f.first, 'first').run('owner', 'vault');
    await f.sync(f.second, 'second').run('owner', 'vault');
    f.first.contents.set('Recall.md', 'Laptop offline edit');
    f.second.contents.set('Recall.md', 'Phone offline edit');
    await f.sync(f.first, 'first').run('owner', 'vault');
    const result = await f.sync(f.second, 'second').run('owner', 'vault');
    assert(result.conflicts > 0);
    await f.sync(f.first, 'first').run('owner', 'vault');
    const texts = [...f.first.contents].filter(([path]) => path.endsWith('.md')).map(([, text]) => text);
    assert(texts.includes('Laptop offline edit'));
    assert(texts.includes('Phone offline edit'));
  } finally { await f.clean(); }
});

test('unsynced initial local files survive restore and owner changes are rejected', async () => {
  const f = setup();
  try {
    f.first.contents.set('Recall.md', 'Remote content');
    await f.sync(f.first, 'first').run('owner', 'vault');
    f.second.contents.set('Recall.md', 'Existing local content');
    const result = await f.sync(f.second, 'second').run('owner', 'vault');
    assert(result.conflicts > 0);
    const texts = [...f.second.contents].filter(([path]) => path.endsWith('.md')).map(([, text]) => text);
    assert(texts.includes('Remote content')); assert(texts.includes('Existing local content'));
    await assert.rejects(f.sync(f.second, 'second').run('different-owner', 'vault'), /account/);
    assert(!validPath('../private.md')); assert(!validPath('_design/reka')); assert(validPath('界/one.md'));
  } finally { await f.clean(); }
});

test('a remote deletion preserves a new local edit instead of silently discarding it', async () => {
  const f = setup();
  try {
    f.first.contents.set('Recall.md', 'Original');
    await f.sync(f.first, 'first').run('owner', 'vault');
    await f.sync(f.second, 'second').run('owner', 'vault');
    f.first.contents.delete('Recall.md');
    await f.sync(f.first, 'first').run('owner', 'vault');
    f.second.contents.set('Recall.md', 'Local work after remote deletion');
    await f.sync(f.second, 'second').run('owner', 'vault');
    const texts = [...f.second.contents].filter(([path]) => path.endsWith('.md')).map(([, text]) => text);
    assert(texts.includes('Local work after remote deletion'));
  } finally { await f.clean(); }
});
