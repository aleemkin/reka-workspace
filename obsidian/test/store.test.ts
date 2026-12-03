import assert from 'node:assert/strict';
import { test } from 'node:test';
import { RekaApi } from '../src/api/client';
import { conceptState, conceptStateLabel, readConcepts } from '../src/features/library/map-data';
import { enforceRekaTabLimit, MAX_REKA_TABS, touchRekaLeaf } from '../src/features/tab-limit';
import {
  collectMarkdownPaths,
  computePausedTreePaths,
  formatEnrollmentResult,
  noteDisplayState,
  summarizeEnrollment,
} from '../src/features/library/enrollment';
import { RekaStore } from '../src/state/store';
import type RekaPlugin from '../src/main';
import type { Workspace, WorkspaceLeaf } from 'obsidian';

test('readConcepts parses rich concept metadata and computes state labels', async () => {
  const now = 1_700_000_000_000;
  const api = new RekaApi(async request => {
    const url = new URL(request.url);
    assert.equal(url.pathname, '/api/v1/vaults/v1/concepts');
    return {
      status: 200,
      json: {
        concepts: [
          {
            id: 'c1',
            note_id: 'n1',
            note_title: 'Spaced Repetition',
            note_path: 'Notes/Spaced Repetition.md',
            title: 'Testing Effect',
            statement: 'Active retrieval strengthens memory more than passive rereading.',
            kind: 'principle',
            importance: 'core',
            position: 2,
            key_terms: ['retrieval', { term: 'desirable difficulty' }],
            anchors: [{ quote: 'Recall strengthens retention.' }],
            missing_prerequisites: ['Working memory basics'],
            mastered: true,
            schedule: {
              due_at: now + 86_400_000,
              last_reviewed_at: now - 86_400_000,
              reps: 5,
              lapses: 1,
              stability: 72.5,
              active_misconception: false,
              misconception_clear_streak: 2,
            },
          },
          {
            id: 'c2',
            note_id: 'n1',
            title: 'Spacing Interval',
            statement: 'Distributing reviews over time improves recall.',
            schedule: { reps: 1, due_at: now - 1000, active_misconception: true },
          },
        ],
        next_cursor: '',
      },
    };
  }, () => 'rk_live_token');

  const concepts = await readConcepts(api, 'v1');
  assert.equal(concepts.length, 2);
  const [c1, c2] = concepts;
  assert.equal(c1!.kind, 'principle');
  assert.equal(c1!.importance, 'core');
  assert.equal(c1!.position, 2);
  assert.deepEqual(c1!.keyTerms, ['retrieval', 'desirable difficulty']);
  assert.deepEqual(c1!.anchors, ['Recall strengthens retention.']);
  assert.deepEqual(c1!.missingPrerequisites, ['Working memory basics']);
  assert.equal(c1!.mastered, true);
  assert.equal(c1!.stabilityDays, 72.5);
  assert.equal(c1!.lapses, 1);
  assert.equal(conceptState(c1!, now), 'reviewed');
  assert.equal(conceptStateLabel(c1!, now), 'Mastered');

  assert.equal(conceptState(c2!, now), 'revisit');
  assert.equal(conceptStateLabel(c2!, now), 'Needs another look');
});

test('RekaStore shares state across subscribers, resolves renames, and resets on account switch', async () => {
  const api = new RekaApi(async request => {
    const path = new URL(request.url).pathname;
    if (path.endsWith('/practice/pending')) return { status: 200, json: { done: true } };
    if (path.endsWith('/practice/summary')) return { status: 200, json: { total_available: 3, reviewed_today: 1, next_due_at: 0 } };
    if (path.endsWith('/notes')) {
      return {
        status: 200,
        json: { notes: [{ id: 'n1', path: 'Old.md', lifecycle: 'active', enrolled: true, extraction_state: 'done' }] },
      };
    }
    if (path.endsWith('/practice/history')) return { status: 200, json: { reviews: [] } };
    if (path.endsWith('/concepts')) {
      return {
        status: 200,
        json: {
          concepts: [{ id: 'c1', note_id: 'n1', title: 'Concept One', statement: 'Explanation', schedule: { reps: 0 } }],
        },
      };
    }
    if (path.endsWith('/analytics')) return { status: 200, json: { total_reviews: 4, forecast_7d: [], top_struggling_concepts: [] } };
    return { status: 200, json: {} };
  }, () => 'rk_live_token');

  const fakePlugin = {
    api,
    restoring: false,
    connection: {
      ownerId: 'u1',
      vaultId: 'v1',
      localName: 'Vault',
      connected: true,
      receipts: {},
      renames: [{ from: 'Old.md', to: 'New.md', noteId: 'n1' }],
    },
    settings: {
      appearance: 'obsidian',
      installationId: '00000000-0000-0000-0000-000000000000',
      autoSync: false,
      binding: null,
      lastSyncedAt: 123,
      practiceAttempts: {},
    },
    speechPlayback: { play: () => {} },
    save: async () => {},
  } as unknown as RekaPlugin;

  const store = new RekaStore(fakePlugin, () => {});
  let notifications = 0;
  const unsubscribe = store.subscribe(() => { notifications++; });

  store.syncWithPlugin();
  await store.startup;
  await store.refreshLearning(true);

  assert.equal(store.account, 'u1:v1');
  assert.ok(notifications > 0);
  assert.equal(store.summary?.available, 3);
  assert.equal(store.findNoteForPath('New.md')?.id, 'n1');
  assert.equal(store.findConcept('c1')?.title, 'Concept One');

  await store.refreshAnswers();
  assert.equal(store.pollInitialized, true);

  store.results.set('att1', { id: 'eval1', completed: true, transcript: 'spoken' });
  store.prompts.set('att1', { title: 'New', question: 'Why?', conceptId: 'c1' });
  assert.equal(store.findEvaluation('eval1')?.id, 'att1');

  // Account switch resets cached state cleanly
  (fakePlugin as { connection: unknown }).connection = null;
  store.syncWithPlugin();
  assert.equal(store.account, undefined);
  assert.equal(store.pollInitialized, false);
  assert.equal(store.findConcept('c1'), undefined);
  assert.equal(store.findEvaluation('eval1'), undefined);

  unsubscribe();
  store.dispose();
});

test('enforceRekaTabLimit keeps at most 15 tabs by closing oldest unpinned tabs', () => {
  assert.equal(MAX_REKA_TABS, 15);
  const leaves: Array<{
    type: string;
    pinned?: boolean;
    detached: boolean;
    getViewState: () => { type: string; pinned?: boolean };
    detach: () => void;
  }> = [];

  for (let i = 0; i < 17; i++) {
    const type = i === 0 ? 'reka-practice' : 'reka-concept';
    const leaf = {
      type,
      pinned: i === 1,
      detached: false,
      getViewState() { return { type: this.type, pinned: this.pinned }; },
      detach() { this.detached = true; },
    };
    leaves.push(leaf);
    touchRekaLeaf(leaf as unknown as WorkspaceLeaf);
  }

  // Touch tab 2 so tab 3 becomes the oldest unpinned concept tab after practice (0) and pinned (1)
  touchRekaLeaf(leaves[2] as unknown as WorkspaceLeaf);

  const workspace = {
    getLeavesOfType: (type: string) => leaves.filter(l => !l.detached && l.type === type) as unknown as WorkspaceLeaf[],
  } as unknown as Workspace;

  const closed = enforceRekaTabLimit(workspace, ['reka-practice', 'reka-concept'], {
    keepLeaf: leaves[16] as unknown as WorkspaceLeaf,
    protectedTypes: ['reka-practice'],
  });

  assert.equal(closed, 2);
  assert.equal(leaves.filter(l => !l.detached).length, 15);
  assert.equal(leaves[0]!.detached, false); // protected active practice
  assert.equal(leaves[1]!.detached, false); // pinned
  assert.equal(leaves[2]!.detached, false); // recently touched
  assert.equal(leaves[3]!.detached, true);  // oldest unpinned
  assert.equal(leaves[4]!.detached, true);  // second oldest unpinned
  assert.equal(leaves[16]!.detached, false); // keepLeaf
});

test('enrollment helpers expand folders, compute folder pause badges, and classify note states', () => {
  const folder = {
    path: 'kubernetes',
    children: [
      { path: 'kubernetes/Architecture.md', extension: 'md' },
      { path: 'kubernetes/image.png', extension: 'png' },
      {
        path: 'kubernetes/sub',
        children: [
          { path: 'kubernetes/sub/Helm.md', extension: 'md' },
          { path: '.obsidian/ignored.md', extension: 'md' },
        ],
      },
    ],
  };

  const paths = collectMarkdownPaths([
    folder,
    { path: 'kubernetes/Architecture.md', extension: 'md' },
    { path: 'Standalone.md', extension: 'md' },
  ]);
  assert.deepEqual(paths, [
    'kubernetes/Architecture.md',
    'kubernetes/sub/Helm.md',
    'Standalone.md',
  ]);

  const notes = [
    { id: 'n1', path: 'kubernetes/Architecture.md', lifecycle: 'active', enrolled: false, extractionState: 'done' as const },
    { id: 'n2', path: 'kubernetes/sub/Helm.md', lifecycle: 'active', enrolled: false, extractionState: 'done' as const },
    { id: 'n3', path: 'Standalone.md', lifecycle: 'active', enrolled: true, extractionState: 'done' as const },
    { id: 'n4', path: 'Excluded.md', lifecycle: 'excluded', enrolled: true, extractionState: 'skipped' as const },
  ];
  const resolved = new Map(notes.map(note => [note.id, note.path]));

  const summary = summarizeEnrollment(paths, notes, resolved);
  assert.equal(summary.tracked, 3);
  assert.equal(summary.enrolledCount, 1);
  assert.equal(summary.pausedCount, 2);

  const tree = computePausedTreePaths(notes, resolved);
  assert.deepEqual([...tree.pausedFiles].sort(), ['kubernetes/Architecture.md', 'kubernetes/sub/Helm.md']);
  assert.deepEqual([...tree.pausedFolders].sort(), ['kubernetes', 'kubernetes/sub']);

  assert.equal(noteDisplayState(notes[0], true), 'paused');
  assert.equal(noteDisplayState(notes[2], true), 'done');
  assert.equal(noteDisplayState(notes[3], true), 'skipped');
  assert.equal(noteDisplayState(undefined, true), 'unsynced');
  assert.equal(formatEnrollmentResult(false, { updated: 2, failed: 0, tracked: 2 }), 'Paused practice for 2 notes.');
});

test('RekaStore setPathsEnrollment patches active notes and preserves cached extractionState', async () => {
  const patchedCalls: Array<{ id: string; enrolled: boolean }> = [];
  let summaryCount = 2;
  const api = new RekaApi(async request => {
    const url = new URL(request.url);
    if (request.method === 'PATCH' && url.pathname.startsWith('/api/v1/notes/')) {
      const id = decodeURIComponent(url.pathname.slice('/api/v1/notes/'.length));
      const payload = JSON.parse(String(request.body)) as { enrolled: boolean };
      patchedCalls.push({ id, enrolled: payload.enrolled });
      summaryCount = payload.enrolled ? 2 : 1;
      return {
        status: 200,
        json: { id, path: id === 'n1' ? 'kubernetes/A.md' : 'kubernetes/B.md', lifecycle: 'active', enrolled: payload.enrolled },
      };
    }
    if (url.pathname.endsWith('/practice/summary')) {
      return { status: 200, json: { total_available: summaryCount, reviewed_today: 0, next_due_at: 0 } };
    }
    if (url.pathname.endsWith('/practice/pending')) return { status: 200, json: { done: true } };
    if (url.pathname.endsWith('/practice/history')) return { status: 200, json: { reviews: [] } };
    if (url.pathname.endsWith('/notes')) {
      return {
        status: 200,
        json: {
          notes: [
            { id: 'n1', path: 'kubernetes/A.md', lifecycle: 'active', enrolled: true, extraction_state: 'done' },
            { id: 'n2', path: 'kubernetes/B.md', lifecycle: 'active', enrolled: false, extraction_state: 'done' },
          ],
        },
      };
    }
    return { status: 200, json: {} };
  }, () => 'rk_live_token');

  const fakePlugin = {
    api,
    restoring: false,
    connection: {
      ownerId: 'u1',
      vaultId: 'v1',
      localName: 'Vault',
      connected: true,
      receipts: {},
      renames: [],
    },
    settings: {
      appearance: 'obsidian',
      installationId: '00000000-0000-0000-0000-000000000000',
      autoSync: false,
      binding: null,
      lastSyncedAt: 123,
      practiceAttempts: {},
    },
    speechPlayback: { play: () => {} },
    save: async () => {},
  } as unknown as RekaPlugin;

  const store = new RekaStore(fakePlugin, () => {});
  store.syncWithPlugin();
  await store.startup;
  await store.refreshNotes();

  const pauseRes = await store.setPathsEnrollment(['kubernetes/A.md', 'kubernetes/B.md'], false);
  assert.deepEqual(pauseRes, { updated: 1, failed: 0, tracked: 2 });
  assert.deepEqual(patchedCalls, [{ id: 'n1', enrolled: false }]);
  assert.equal(store.notes?.find(n => n.id === 'n1')?.enrolled, false);
  assert.equal(store.notes?.find(n => n.id === 'n1')?.extractionState, 'done');

  const resumeRes = await store.setPathsEnrollment(['kubernetes/A.md', 'kubernetes/B.md'], true);
  assert.deepEqual(resumeRes, { updated: 2, failed: 0, tracked: 2 });
  assert.equal(store.notes?.every(n => n.enrolled), true);

  store.dispose();
});
