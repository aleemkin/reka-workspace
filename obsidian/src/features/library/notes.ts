import { Notice } from 'obsidian';
import type RekaPlugin from '../../main';
import notebook from '../../assets/practice-notebook.webp';
import { messageOf } from '../../api/client';
import { RemoteNote } from '../../api/models';
import { action, iconLabel, pageHeading, pill } from '../ui';
import { validPath } from '../../sync/vault';
import { formatEnrollmentResult, noteDisplayState, noteLabels, type LibraryFilter } from './enrollment';
import { conceptState, type LearningConcept } from './map-data';

export function renderConnection(parent: HTMLElement, plugin: RekaPlugin): void {
  const panel = parent.createEl('section', { cls: 'reka-setup' });
  const art = panel.createDiv({ cls: 'reka-setup-art', attr: { 'aria-hidden': 'true' } });
  art.createEl('img', { attr: { alt: '', src: notebook, decoding: 'async' } });
  const copy = panel.createDiv({ cls: 'reka-setup-copy' });
  iconLabel(copy, plugin.app.vault.getName(), 'folder');
  if (plugin.restoring) {
    copy.createEl('h2', { text: 'Opening your notebook…', attr: { role: 'status' } });
    return;
  }
  const signedIn = !!plugin.auth.token();
  copy.createEl('h2', { text: signedIn ? 'Connect your vault.' : 'Bring your notes to mind.' });
  copy.createEl('p', {
    cls: 'reka-intro',
    text: signedIn
      ? 'Connect this vault to make its notes available for practice.'
      : 'Practice recalling what you’ve written. Answer questions aloud, then compare your answer with the source.',
  });
  action(copy, signedIn ? 'Connect vault' : 'Continue with Google', () => {
    void (signedIn ? plugin.connect() : plugin.signIn()).catch(error => plugin.fail(error));
  }, { primary: true, icon: signedIn ? 'folder-sync' : 'arrow-right', disabled: plugin.busy, focus: 'connection' });
  copy.createEl('p', { cls: 'reka-help', text: 'Use Sync now to prepare your first notes, or enable automatic two-way sync in Obsidian Settings → Reka → Sync.' });
  copy.createEl('p', { cls: 'reka-plugin-status', attr: { role: 'status' }, text: plugin.status });
}

export { noteLabels, type LibraryFilter };
export interface LibrarySearch { query: string; filter: LibraryFilter }

export function renderLibraryEntries(
  list: HTMLElement,
  empty: HTMLElement,
  plugin: RekaPlugin,
  notes: RemoteNote[] | undefined,
  concepts: LearningConcept[] | undefined,
  search: LibrarySearch,
  handlers: {
    openNote: (path: string) => void;
    practiceNote: (noteId: string, title: string) => void;
    openSource: (path: string) => void;
  },
): void {
  const binding = plugin.connection;
  if (!binding) return;

  const paths = new Map(binding.renames.map(move => [move.noteId, move.to]));
  const remote = new Map((notes ?? []).filter(note => note.lifecycle !== 'archived')
    .map(note => [paths.get(note.id) ?? note.path, note]));
  const visible = new Set([...plugin.app.vault.getMarkdownFiles().map(file => file.path).filter(validPath), ...remote.keys()]);

  const now = Date.now();
  const conceptCounts = new Map<string, { total: number; due: number }>();
  for (const concept of concepts ?? []) {
    const bucket = conceptCounts.get(concept.noteId) ?? { total: 0, due: 0 };
    bucket.total++;
    const state = conceptState(concept, now);
    if (state === 'due' || state === 'revisit') bucket.due++;
    conceptCounts.set(concept.noteId, bucket);
  }

  const entries = Array.from(visible).sort((a, b) => a.localeCompare(b)).map(path => {
    const note = remote.get(path);
    const state = noteDisplayState(note, !!notes);
    return { path, note, state };
  });

  list.empty();
  const query = search.query.trim().toLocaleLowerCase();
  for (const { path, note, state } of entries) {
    if (!path.toLocaleLowerCase().includes(query) || (search.filter !== 'all' && state !== search.filter)) continue;
    const slash = path.lastIndexOf('/');
    const name = path.slice(slash + 1).replace(/\.md$/i, '');
    const li = list.createEl('li', { cls: 'reka-library-row' });

    const row = action(li, name, () => handlers.openNote(path), { icon: 'file-text', focus: `library-note-${path}` });
    row.addClass('reka-entry');
    const detailParts: string[] = [];
    if (slash >= 0) detailParts.push(path.slice(0, slash));
    const stats = note ? conceptCounts.get(note.id) : undefined;
    if (stats?.total) {
      detailParts.push(`${stats.total} ${stats.total === 1 ? 'concept' : 'concepts'}${stats.due ? ` · ${stats.due} due` : ''}`);
    }
    if (detailParts.length) {
      row.children[1]!.createEl('small', { text: detailParts.join(' · ') });
    }
    if (state) {
      const badge = pill(row, noteLabels[state], state);
      badge.dataset.state = state;
    }

    const rowActions = li.createDiv({ cls: 'reka-library-row-actions' });
    if (note?.lifecycle === 'active' && note.enrolled && note.extractionState === 'done') {
      action(rowActions, 'Practice', () => handlers.practiceNote(note.id, name), {
        icon: 'mic', subtle: true, title: `Practice ${name}`, focus: `library-practice-${path}`,
      }).addClass('reka-icon-action');
    }
    if (note?.lifecycle === 'active') {
      const targetEnrolled = !note.enrolled;
      const updating = plugin.store.updatingNoteIds.has(note.id);
      action(rowActions, targetEnrolled ? 'Resume' : 'Pause', () => {
        void plugin.store.setNotesEnrollment([note.id], targetEnrolled)
          .then(result => {
            if (result.failed) new Notice(formatEnrollmentResult(targetEnrolled, result));
          })
          .catch(error => new Notice(messageOf(error)));
      }, {
        icon: targetEnrolled ? 'play' : 'pause',
        subtle: true,
        disabled: updating,
        title: targetEnrolled ? `Resume practice for ${name}` : `Pause practice for ${name}`,
        focus: `library-toggle-${path}`,
      }).addClass('reka-icon-action');
    }
    action(rowActions, 'Open file', () => handlers.openSource(path), {
      icon: 'external-link', subtle: true, title: `Open ${name} in Markdown editor`, focus: `library-open-${path}`,
    }).addClass('reka-icon-action');
  }

  empty.hidden = !!list.childElementCount;
  empty.textContent = entries.length ? 'No notes match your search and filter.' : 'Add a Markdown note to this vault to get started.';
}

export function renderSyncStatus(
  parent: HTMLElement,
  plugin: RekaPlugin,
  notes: RemoteNote[] | undefined,
  status: { loading: boolean; error: string },
  refresh: () => void,
  renderRecovery?: (sheet: HTMLElement) => void,
): void {
  const binding = plugin.connection;
  if (!binding) return;
  const panel = parent.createEl('section', { cls: 'reka-library' });
  const header = pageHeading(panel, 'Sync and preparation', 'refresh-cw', binding.localName);
  action(header, plugin.busy ? 'Syncing…' : 'Sync now', () => plugin.syncNow(), {
    primary: true, icon: 'refresh-cw', disabled: plugin.busy, focus: 'sync-now-inline',
  });
  panel.createEl('p', {
    cls: 'reka-help',
    text: plugin.settings.autoSync
      ? 'Automatic two-way Markdown sync is on.'
      : 'Automatic sync is off. Sync now applies remote edits and deletions and uploads local changes.',
  });
  const lastSync = plugin.settings.lastSyncedAt;
  if (lastSync) panel.createEl('p', { cls: 'reka-help', text: `Last synced ${new Date(lastSync).toLocaleString()}.` });
  panel.createEl('p', { cls: 'reka-plugin-status', attr: { role: 'status' }, text: plugin.status });

  const sheet = panel.createEl('section', { cls: 'reka-library-sheet' });
  const heading = sheet.createEl('header', { cls: 'reka-section-heading' });
  heading.createEl('h3', { text: 'Note preparation' });
  action(heading, 'Refresh status', refresh, { icon: 'rotate-cw', disabled: status.loading, focus: 'refresh-preparation' });
  if (status.error) sheet.createEl('p', { cls: 'reka-inline-error', text: status.error, attr: { role: 'status' } });
  if (!notes) {
    if (!status.error) sheet.createEl('p', { cls: 'reka-help', text: 'Checking synced notes…', attr: { role: 'status' } });
  } else {
    const active = notes.filter(note => note.lifecycle === 'active' && note.enrolled);
    const ready = active.filter(note => note.extractionState === 'done').length;
    const pending = active.filter(note => note.extractionState === 'pending');
    const failed = active.filter(note => note.extractionState === 'failed');
    sheet.createEl('p', {
      cls: 'reka-help',
      text: active.length
        ? `${ready} ready · ${pending.length} preparing · ${failed.length} need attention`
        : 'Add a Markdown note in Obsidian and sync to prepare questions.',
    });
    const paths = new Map(binding.renames.map(move => [move.noteId, move.to]));
    if (failed.length) {
      const failures = sheet.createEl('ul', { cls: 'reka-preparation-list', attr: { 'aria-label': 'Notes that need attention' } });
      for (const note of failed) {
        const row = failures.createEl('li');
        row.createEl('p', { text: paths.get(note.id) ?? note.path });
        const message = row.createEl('p', { cls: 'reka-help', attr: { role: 'status' } });
        const retry = action(row, 'Retry preparation', () => {
          if (plugin.connection !== binding) return;
          retry.disabled = true;
          message.textContent = '';
          void plugin.api.request('POST', `notes/${encodeURIComponent(note.id)}/extraction/retry`, {}).then(refresh, error => {
            message.textContent = messageOf(error);
            retry.disabled = false;
            new Notice(message.textContent);
          });
        }, { disabled: plugin.busy || status.loading, focus: `retry-${note.id}` });
      }
    }
    if (pending.length) {
      const details = sheet.createEl('details', { cls: 'reka-preparing-notes' });
      details.createEl('summary', { text: `Preparing notes (${pending.length})` });
      const list = details.createEl('ul', { cls: 'reka-preparation-list' });
      for (const note of pending) list.createEl('li', { text: paths.get(note.id) ?? note.path });
    }
  }

  if (renderRecovery) {
    renderRecovery(panel);
  }
}
