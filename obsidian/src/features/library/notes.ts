import type RekaPlugin from '../../main';
import notebook from '../../assets/practice-notebook.webp';
import { RemoteNote } from '../../api/models';
import { action, iconLabel, pageHeading } from '../ui';
import { validPath } from '../../sync/vault';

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
  copy.createEl('p', { cls: 'reka-intro', text: signedIn
    ? 'Connect this vault to make its notes available for practice.'
    : 'Practice recalling what you’ve written. Answer questions aloud, then compare your answer with the source.' });
  action(copy, signedIn ? 'Connect vault' : 'Continue with Google', () => {
    void (signedIn ? plugin.connect() : plugin.signIn()).catch(error => plugin.fail(error));
  }, { primary: true, icon: signedIn ? 'folder-sync' : 'arrow-right', disabled: plugin.busy, focus: 'connection' });
  copy.createEl('p', { cls: 'reka-help', text: 'Use Sync now to prepare your first notes, or enable automatic two-way sync in Obsidian Settings → Reka → Sync.' });
  copy.createEl('p', { cls: 'reka-plugin-status', attr: { role: 'status' }, text: plugin.status });
}

const noteLabels = {
  done: 'Ready', pending: 'Preparing', failed: 'Needs attention', skipped: 'Excluded', unsynced: 'Not synced',
};
type Filter = 'all' | 'done' | 'pending' | 'failed';
export interface LibrarySearch { query: string; filter: Filter }

export function renderNoteLibrary(parent: HTMLElement, plugin: RekaPlugin, notes: RemoteNote[] | undefined,
  search: LibrarySearch, status: { loading: boolean; error: string }, openNote: (path: string) => void, openSync: () => void): void {
  const binding = plugin.connection;
  if (!binding) return;
  const header = pageHeading(parent, 'Library', 'book-open', binding.localName);
  action(header, 'Sync and preparation', openSync, { icon: 'refresh-cw', focus: 'library-sync' });
  const controls = parent.createDiv({ cls: 'reka-library-controls' });
  const field = controls.createEl('input', { attr: { type: 'search', placeholder: 'Search notes', 'aria-label': 'Search notes' } });
  field.dataset.rekaFocus = 'library-search';
  field.value = search.query;
  const filter = controls.createEl('select', { attr: { 'aria-label': 'Filter by preparation status' } });
  filter.dataset.rekaFocus = 'library-filter';
  for (const key of ['all', 'done', 'pending', 'failed'] as const) {
    filter.createEl('option', { text: key === 'all' ? 'All notes' : noteLabels[key], attr: { value: key } });
  }
  filter.value = search.filter;

  if (status.error) parent.createEl('p', { cls: 'reka-inline-error', text: status.error, attr: { role: 'status' } });
  else if (status.loading) parent.createEl('p', { cls: 'reka-help', text: 'Checking preparation status…', attr: { role: 'status' } });
  const list = parent.createEl('ul', { cls: 'reka-entry-list', attr: { 'aria-label': 'Vault notes' } });
  const empty = parent.createEl('p', { cls: 'reka-list-empty', attr: { role: 'status' } });
  const paths = new Map(binding.renames.map(move => [move.noteId, move.to]));
  const remote = new Map((notes ?? []).filter(note => note.lifecycle !== 'archived')
    .map(note => [paths.get(note.id) ?? note.path, note]));
  const visible = new Set([...plugin.app.vault.getMarkdownFiles().map(file => file.path).filter(validPath), ...remote.keys()]);
  const entries = Array.from(visible).sort((a, b) => a.localeCompare(b)).map(path => {
    const note = remote.get(path);
    const state: keyof typeof noteLabels | undefined = note && (!note.enrolled || note.lifecycle === 'excluded')
      ? 'skipped' : note?.extractionState ?? (notes ? 'unsynced' : undefined);
    return { path, state };
  });

  function update(): void {
    list.empty();
    const query = search.query.trim().toLocaleLowerCase();
    for (const { path, state } of entries) {
      if (!path.toLocaleLowerCase().includes(query) || (search.filter !== 'all' && state !== search.filter)) continue;
      const slash = path.lastIndexOf('/');
      const name = path.slice(slash + 1).replace(/\.md$/i, '');
      const row = action(list.createEl('li'), name, () => openNote(path), { icon: 'file-text', focus: `library-note-${path}` });
      row.addClass('reka-entry');
      if (slash >= 0) row.children[1]!.createEl('small', { text: path.slice(0, slash) });
      if (state) row.createSpan({ cls: 'reka-pill', text: noteLabels[state], attr: { 'data-state': state } });
    }
    empty.hidden = !!list.childElementCount;
    empty.textContent = entries.length ? 'No notes match your search and filter.' : 'Add a Markdown note to this vault to get started.';
  }
  field.oninput = () => { search.query = field.value; update(); };
  filter.onchange = () => { search.filter = filter.value as Filter; update(); };
  update();
}

export function renderSyncStatus(parent: HTMLElement, plugin: RekaPlugin, notes: RemoteNote[] | undefined,
  status: { loading: boolean; error: string }, refresh: () => void): void {
  const binding = plugin.connection;
  if (!binding) return;
  const panel = parent.createEl('section', { cls: 'reka-library' });
  pageHeading(panel, 'Sync and preparation', 'refresh-cw', binding.localName);
  panel.createEl('p', { cls: 'reka-help', text: plugin.settings.autoSync
    ? 'Automatic two-way Markdown sync is on.'
    : 'Automatic sync is off. Sync now applies remote edits and deletions and uploads local changes.' });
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
    return;
  }
  const active = notes.filter(note => note.lifecycle === 'active' && note.enrolled);
  const ready = active.filter(note => note.extractionState === 'done').length;
  const pending = active.filter(note => note.extractionState === 'pending');
  const failed = active.filter(note => note.extractionState === 'failed');
  sheet.createEl('p', { cls: 'reka-help', text: active.length
    ? `${ready} ready · ${pending.length} preparing · ${failed.length} need attention`
    : 'Add a Markdown note in Obsidian and sync to prepare questions.' });
  const paths = new Map(binding.renames.map(move => [move.noteId, move.to]));
  if (pending.length || failed.length) {
    action(sheet, 'Review interrupted AI requests', () => plugin.openAiRecovery(),
      { icon: 'rotate-cw', focus: 'ai-recovery' });
  }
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
          message.textContent = error instanceof Error ? error.message : 'Couldn’t retry preparation.';
          retry.disabled = false;
        });
      }, { disabled: plugin.busy || status.loading, focus: `retry-${note.id}` });
    }
  }
  if (pending.length) {
    const details = sheet.createEl('details', { cls: 'reka-preparing-notes' });
    details.createEl('summary', { text: 'Preparing notes' });
    const list = details.createEl('ul', { cls: 'reka-preparation-list' });
    for (const note of pending) list.createEl('li', { text: paths.get(note.id) ?? note.path });
  }
}
