// Invoked only by Core's disposable HTTP fixture; never contacts the deployed service.
import assert from 'node:assert/strict';
import { RekaApi, object } from '../src/api';
import { Auth } from '../src/auth';
import { defaultSettings } from '../src/models';
import { Publisher, queueRename } from '../src/publisher';
import { MemorySecrets, Source } from './fakes';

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
// Exercise the plugin's real S256 login and exchange against Core, with only upstream Google faked.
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
const vault = await api.connect('plugin-vault', 'Obsidian Study');
assert.equal(vault.user_id, owner);
const source = new Source();
const path = "Biology/أعصاب & John's notes.md";
const text = '# Recall\n\nSynapses transmit signals between neurons.\n';
source.set(path, text, Date.now());
source.set('Private.md', '---\nreka: false\n---\nDo not upload.');
const settings = { ...defaultSettings(), binding: { ownerId: owner, vaultId: vault.id,
  localName: 'Obsidian Study', receipts: {}, renames: [], published: false } };
let checkpoints = 0;
const publisher = new Publisher(api, source, settings, async () => { checkpoints++; });
const first = await publisher.publish(await publisher.prepare(), false);
assert.equal(first.uploaded, 1);
assert.equal(first.issues.length, 0);
let notes = await api.notes(vault.id);
assert.equal(notes.length, 1);
const note = notes[0]!;
assert.equal(note.path, path);
assert.equal(note.enrolled, true);
assert.equal((await api.request('GET', `notes/${note.id}/content`)).content, text);

const preserved = await publisher.publish(await publisher.prepare(), false);
assert.equal(preserved.unchanged, 1);
assert.equal((await api.notes(vault.id))[0]?.enrolled, true);

await api.request('PATCH', `notes/${note.id}`, { enrolled: false });
const second = await publisher.publish(await publisher.prepare(), false);
assert.equal(second.uploaded, 0);
assert.equal(second.unchanged, 1);
assert.equal((await api.notes(vault.id))[0]?.enrolled, false);

const renamed = 'Biology/Synapses.md';
queueRename(settings.binding, path, renamed);
source.files.delete(path); source.set(renamed, text, Date.now());
const moved = await publisher.publish(await publisher.prepare(), false);
assert.equal(moved.renamed, 1);
assert.equal(moved.uploaded, 0);
notes = await api.notes(vault.id);
assert.equal(notes[0]?.id, note.id);
assert.equal(notes[0]?.path, renamed);

source.files.delete(renamed);
const preview = await publisher.prepare();
assert.deepEqual(preview.archives, [renamed]);
await publisher.publish(preview, false);
assert.equal((await api.notes(vault.id))[0]?.lifecycle, 'active');
const archived = await publisher.publish(await publisher.prepare(), true);
assert.equal(archived.archived, 1);
assert.equal((await api.notes(vault.id))[0]?.lifecycle, 'archived');
source.set(renamed, text, Date.now());
await publisher.publish(await publisher.prepare(), false);
assert.equal((await api.notes(vault.id))[0]?.lifecycle, 'active');
assert.equal((await api.notes(vault.id))[0]?.id, note.id);
assert(checkpoints > 0);
const listed = await api.vaults();
assert.equal(listed.find(item => item.id === vault.id)?.name, 'Obsidian Study');
const concepts = await api.request('GET', `vaults/${vault.id}/concepts?limit=200`);
assert(Array.isArray(concepts.concepts) || concepts.concepts === null);
assert.equal(object((await api.request('GET', 'auth/me')).user).id, owner);
const restored = new Auth(secrets, 'reka-integration', () => {});
await restored.restore(api);
assert.equal(restored.session?.user.id, owner);
await api.request('POST', 'auth/logout');
await assert.rejects(api.me(), /expired/);
assert.equal(auth.token(), null);
console.log('Actual plugin/Core flow passed: browser/PKCE exchange, session restore/logout, tenant isolation, original content, opt-outs, incremental publishing, enrollment, renames, archiving, and republishing.');
