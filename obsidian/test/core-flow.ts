import './environment';

import assert from 'node:assert/strict';
import { RekaApi } from '../src/api/client';
import { Auth } from '../src/auth/session';
import { MemorySecrets } from './fakes';
import { MemoryVault } from './sync-fixtures';
import { VaultSync } from '../src/sync/vault';

const fixture = process.env.REKA_FIXTURE_URL;
assert(fixture && /^http:\/\/127\.0\.0\.1:\d+$/.test(fixture), 'Local Core fixture is required.');
const local = (url: string) => new URL(new URL(url).pathname + new URL(url).search, fixture);
const secrets = new MemorySecrets();
const auth = new Auth(secrets, 'reka-integration', () => {});
const api = new RekaApi(async request => {
  const target = local(request.url);
  const response = await fetch(target, { method: request.method, headers: request.headers,
    body: request.body, redirect: 'error' });
  return { status: response.status, json: response.status === 204 ? {} : await response.json() };
}, () => auth.token(), token => auth.expire(token));

const login = await fetch(local(await auth.begin()), { redirect: 'manual' });
assert.equal(login.status, 302);
const cookie = login.headers.get('set-cookie')!.split(';')[0]!;
const googleState = new URL(login.headers.get('location')!).searchParams.get('state')!;
const callback = await fetch(`${fixture}/api/v1/auth/google/callback?code=fake-google&state=${encodeURIComponent(googleState)}`,
  { redirect: 'manual', headers: { Cookie: cookie } });
assert.equal(callback.status, 302);
const redirect = new URL(callback.headers.get('location')!);
assert.equal(`${redirect.protocol}//${redirect.host}${redirect.pathname}`, 'obsidian://reka/auth');
assert.equal(await auth.callback(Object.fromEntries(redirect.searchParams), api), true);
const owner = auth.session!.user.id;
assert.equal(auth.session!.user.email, 'plugin@example.test');
await assert.rejects(api.notes('foreign-vault'), /unavailable/);
const syncedVault = await api.connect('replication-vault', 'Synced notes');
const firstDevice = new MemoryVault();
firstDevice.contents.set('Folder/one.md', '# 細胞\n\nCells produce ATP. 🙂');
const firstSync = new VaultSync(firstDevice.app(), api, 'device-first');
const initialReplication = await firstSync.run(owner, syncedVault.id);
const secondDevice = new MemoryVault();
const secondSync = new VaultSync(secondDevice.app(), api, 'device-second');
await secondSync.run(owner, syncedVault.id);
assert.equal(secondDevice.contents.get('Folder/one.md'), firstDevice.contents.get('Folder/one.md'));
const originalIdentity = initialReplication.files['Folder/one.md']!.note_id;
firstDevice.contents.set('Folder/renamed.md', firstDevice.contents.get('Folder/one.md')!);
firstDevice.contents.delete('Folder/one.md');
await new VaultSync(firstDevice.app(), api, 'device-first', [{ from: 'Folder/one.md', to: 'Folder/renamed.md', noteId: originalIdentity }]).run(owner, syncedVault.id);
await secondSync.run(owner, syncedVault.id);
assert(!secondDevice.contents.has('Folder/one.md'));
assert.equal(secondDevice.contents.get('Folder/renamed.md'), firstDevice.contents.get('Folder/renamed.md'));
assert.equal((await secondSync.run(owner, syncedVault.id)).files['Folder/renamed.md']!.note_id, originalIdentity);
await api.request('POST', 'auth/logout');
await assert.rejects(api.me(), /expired/);
assert.equal(auth.token(), null);
console.log('Actual plugin/gateway flow passed: signed login and logout, tenant isolation, two-device CouchDB replication and stable renames.');
