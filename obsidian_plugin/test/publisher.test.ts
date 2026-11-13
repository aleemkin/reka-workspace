import assert from 'node:assert/strict';
import { test } from 'node:test';
import { fixture } from './fakes';
import { MAX_NOTE_BYTES } from '../src/models';
import { queueRename } from '../src/publisher';

test('preview is read-only; incremental uploads preserve text, Unicode paths and enrollment', async () => {
  const f = fixture();
  const path = "Study/أعصاب & John's notes.md";
  const content = '# Memory\n\nOriginal  spacing.\n';
  f.source.set(path, content);
  f.server.seed(path, false);
  f.source.set('New.md', 'A new concept.');
  const plan = await f.publisher.prepare();
  assert(f.server.calls.every(call => call.method === 'GET'));
  const report = await f.publisher.publish(plan, false);
  assert.equal(report.uploaded, 2);
  assert.equal(f.server.notes.get(path)?.content, content);
  assert.equal(f.server.notes.get(path)?.enrolled, false, 'mobile enrollment choices must survive a publish');
  assert.equal(f.server.notes.get('New.md')?.enrolled, true);
  assert.equal(f.settings.binding!.receipts[path]?.noteId, f.server.notes.get(path)?.id);
  const uploadCount = f.server.calls.filter(call => call.url.endsWith('/sync/notes')).length;
  const again = await f.publish();
  assert.equal(again.unchanged, 2);
  assert.equal(f.server.notes.get('New.md')?.enrolled, true, 'omitting enrollment must preserve an enrolled existing note');
  assert.equal(f.server.calls.filter(call => call.url.endsWith('/sync/notes')).length, uploadCount);
});

test('folder boundaries, hidden files and opt-outs never send private content', async () => {
  const f = fixture();
  f.settings.includeFolders = ['Study'];
  f.settings.excludeFolders = ['Study/Private'];
  f.source.set('Study/Public.md', 'Publish this concept.');
  f.source.set('Study/Private/Secret.md', 'private one');
  f.source.set('Studyish/Wrong.md', 'private two');
  f.source.set('Study/.hidden.md', 'private three');
  f.source.set('Study/Optout.md', '---\nreka: false\n---\nprivate four');
  f.source.set('Study/Tagged.md', 'private five #reka/ignore\n');
  const plan = await f.publisher.prepare();
  assert.equal(plan.notes.length, 1);
  assert.equal(plan.excluded.length, 2);
  await f.publisher.publish(plan, false);
  const sent = JSON.stringify(f.server.calls);
  assert(!sent.includes('private'));
  assert.deepEqual([...f.server.notes.keys()], ['Study/Public.md']);
});

test('UTF-8 byte cap, empty notes and read failures are reported without archiving existing content', async () => {
  const f = fixture();
  f.source.set('Limit.md', 'x'.repeat(MAX_NOTE_BYTES));
  f.source.set('Large.md', '界'.repeat(Math.floor(MAX_NOTE_BYTES/3)+1));
  f.source.set('Empty.md', ' \n');
  f.source.set('Unreadable.md', 'content');
  f.source.unreadable.add('Unreadable.md');
  f.settings.binding!.receipts['Large.md'] = { hash: 'old', noteId: 'large' };
  const plan = await f.publisher.prepare();
  assert.equal(plan.notes.length, 1);
  assert.equal(plan.skipped.length, 3);
  assert.deepEqual(plan.archives, []);
  const report = await f.publisher.publish(plan, true);
  assert.equal(report.uploaded, 1);
  assert.equal(report.issues.length, 3);
});

test('file edits after preview are never uploaded under the previewed hash', async () => {
  const f = fixture();
  f.source.set('File.md', 'Original note.');
  const plan = await f.publisher.prepare();
  f.source.set('File.md', 'Changed and private #reka/ignore\n', 20);
  const report = await f.publisher.publish(plan, false);
  assert.equal(report.uploaded, 0);
  assert.equal(report.issues.length, 1);
  assert.equal(f.server.notes.size, 0);
});

test('per-item rejection and stale modification conflicts never become local acknowledgments', async () => {
  const f = fixture();
  f.source.set('Good.md', 'Accepted text');
  f.source.set('Bad.md', 'Rejected text');
  f.source.set('Conflict.md', 'Old client text');
  f.server.seed('Conflict.md');
  f.server.reject.add('Bad.md');
  f.server.conflicts.add('Conflict.md');
  const report = await f.publish();
  assert.equal(report.uploaded, 1);
  assert.equal(report.issues.length, 2);
  assert.deepEqual(Object.keys(f.settings.binding!.receipts), ['Good.md']);
  assert(!JSON.stringify(report).includes('private database error'));
  assert(f.saved.every(saved => !saved.binding!.receipts['Bad.md'] && !saved.binding!.receipts['Conflict.md']));
});

test('response loss after server commit reconciles without uploading the accepted note again', async () => {
  const f = fixture();
  f.source.set('Retry.md', 'Survives interruption.');
  f.server.timeoutAfterCommit = true;
  await assert.rejects(f.publish(), /did not respond/);
  assert(f.server.notes.has('Retry.md'));
  assert(!f.settings.binding!.receipts['Retry.md']);
  const report = await f.publish();
  assert.equal(report.unchanged, 1);
  assert.equal(f.server.calls.filter(call => call.url.endsWith('/sync/notes')).length, 1);
  assert(f.settings.binding!.receipts['Retry.md']);
});

test('archiving is explicit, managed-path-only, and correctly encodes punctuation', async () => {
  const f = fixture();
  const path = "Folder/John's & #1.md";
  f.source.set(path, 'First note');
  await f.publish();
  f.server.seed('Other device.md');
  f.source.files.delete(path);
  const plan = await f.publisher.prepare();
  assert.deepEqual(plan.archives, [path]);
  await f.publisher.publish(plan, false);
  assert.equal(f.server.notes.get(path)?.lifecycle, 'active');
  const report = await f.publish(true);
  assert.equal(report.archived, 1);
  assert.equal(f.server.notes.get(path)?.lifecycle, 'archived');
  assert.equal(f.server.notes.get('Other device.md')?.lifecycle, 'active');
  assert.deepEqual(f.settings.binding!.receipts, {});
});

test('restored files and replacement server identities are protected from stale archive previews', async () => {
  const f = fixture();
  f.source.set('Restore.md', 'Content');
  f.source.set('Replaced.md', 'Other');
  await f.publish();
  f.source.files.clear();
  const plan = await f.publisher.prepare();
  f.source.set('Restore.md', 'Restored content', 30);
  f.server.notes.get('Replaced.md')!.id = 'different-note';
  const report = await f.publisher.publish(plan, true);
  assert.equal(report.archived, 0);
  assert.equal(report.issues.length, 2);
  assert.equal(f.server.calls.filter(call => call.method === 'DELETE').length, 0);
});

test('folder renames coalesce offline moves and retain server note identity', async () => {
  const f = fixture();
  f.source.set('A/File.md', 'Keep my progress.');
  await f.publish();
  const id = f.server.notes.get('A/File.md')!.id;
  queueRename(f.settings.binding!, 'A', 'B');
  queueRename(f.settings.binding!, 'B', 'C');
  assert.deepEqual(f.settings.binding!.renames, [{ from: 'A/File.md', to: 'C/File.md', noteId: id }]);
  f.source.files.clear();
  f.source.set('C/File.md', 'Keep my progress.');
  const report = await f.publish();
  assert.equal(report.renamed, 1);
  assert.equal(report.uploaded, 0);
  assert.equal(f.server.notes.get('C/File.md')?.id, id);
  assert(!f.settings.binding!.receipts['A/File.md']);
  assert.equal(f.settings.binding!.renames.length, 0);
});

test('exact offline file moves are recovered, while ambiguous duplicate content is never guessed', async () => {
  const f = fixture();
  f.source.set('Old.md', 'Unique text.');
  await f.publish();
  f.source.files.clear();
  f.source.set('New.md', 'Unique text.');
  const plan = await f.publisher.prepare();
  assert.equal(plan.renames.length, 1);
  assert.equal(plan.archives.length, 0);
  await f.publisher.publish(plan, false);
  f.source.files.clear();
  f.source.set('Copy1.md', 'Unique text.');
  f.source.set('Copy2.md', 'Unique text.');
  assert.equal((await f.publisher.prepare()).renames.length, 0);
});

test('completed but uncheckpointed renames reconcile by note ID, and collisions stop publication', async () => {
  const f = fixture();
  f.source.set('Old.md', 'Preserve identity.');
  await f.publish();
  queueRename(f.settings.binding!, 'Old.md', 'New.md');
  f.source.files.clear(); f.source.set('New.md', 'Preserve identity.');
  const original = f.server.notes.get('Old.md')!;
  f.server.notes.delete('Old.md');
  f.server.notes.set('New.md', { ...original, path: 'New.md' });
  const report = await f.publish();
  assert.equal(report.renamed, 1);
  assert.equal(f.settings.binding!.receipts['New.md']?.noteId, original.id);
  queueRename(f.settings.binding!, 'New.md', 'Taken.md');
  f.source.files.clear(); f.source.set('Taken.md', 'Preserve identity.');
  f.server.seed('Taken.md');
  await assert.rejects(f.publish(), /already exists/);
  assert(f.settings.binding!.receipts['New.md']);
});

test('large vault publishes use bounded partial manifests and upload requests', async () => {
  const f = fixture();
  for (let i = 0; i < 105; i++) f.source.set(`${i}.md`, '\u0001'.repeat(32768));
  const report = await f.publish();
  assert.equal(report.uploaded, 105);
  const manifests = f.server.calls.filter(call => call.url.endsWith('/manifest'));
  assert.deepEqual(manifests.map(call => JSON.parse(call.body!).notes.length), [0, 100, 5]);
  for (const call of f.server.calls.filter(call => call.url.endsWith('/sync/notes'))) {
    assert(JSON.parse(call.body!).notes.length <= 20);
    assert(Buffer.byteLength(call.body!) < 4 * 1024 * 1024);
  }
});

test('reenabling a previously archived note restores the active lifecycle', async () => {
  const f = fixture();
  f.source.set('Reactivate.md', 'Same text.');
  await f.publish();
  f.source.files.clear();
  await f.publish(true);
  assert.equal(f.server.notes.get('Reactivate.md')?.lifecycle, 'archived');
  f.source.set('Reactivate.md', 'Same text.');
  await f.publish();
  assert.equal(f.server.notes.get('Reactivate.md')?.lifecycle, 'active');
});

test('a second local rename arriving during an in-flight move remains queued', async () => {
  const f = fixture();
  f.source.set('A.md', 'Continuous edits.');
  await f.publish();
  queueRename(f.settings.binding!, 'A.md', 'B.md');
  f.source.files.clear(); f.source.set('B.md', 'Continuous edits.');
  const transport = f.server.transport.bind(f.server);
  f.server.transport = async request => {
    const response = await transport(request);
    if (request.url.endsWith('/notes/rename')) {
      queueRename(f.settings.binding!, 'B.md', 'C.md');
      f.source.files.clear(); f.source.set('C.md', 'Continuous edits.');
    }
    return response;
  };
  await f.publish();
  assert.equal(f.settings.binding!.renames[0]?.from, 'B.md');
  assert.equal(f.settings.binding!.renames[0]?.to, 'C.md');
  f.server.transport = transport;
  await f.publish();
  assert.equal(f.settings.binding!.renames.length, 0);
  assert(f.server.notes.has('C.md'));
});
