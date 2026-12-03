import { Notice, WorkspaceLeaf } from 'obsidian';
import type RekaPlugin from '../../main';
import { messageOf } from '../../api/client';
import { RekaTabView } from '../base-view';
import { action, pageHeading } from '../ui';
import { LIBRARY_VIEW, type RekaViewType } from '../workspace';
import { noteLabels, renderLibraryEntries, type LibraryFilter, type LibrarySearch } from './notes';

const filters: { key: LibraryFilter; label: string }[] = [
  { key: 'all', label: 'All notes' },
  { key: 'done', label: noteLabels.done },
  { key: 'pending', label: noteLabels.pending },
  { key: 'failed', label: noteLabels.failed },
  { key: 'paused', label: noteLabels.paused },
];

export class LibraryView extends RekaTabView {
  private search: LibrarySearch = { query: '', filter: 'all' };
  private builtAccount?: string;
  private searchInput?: HTMLInputElement;
  private filterButtons = new Map<LibraryFilter, HTMLButtonElement>();
  private statusEl!: HTMLElement;
  private listEl!: HTMLUListElement;
  private emptyEl!: HTMLParagraphElement;

  constructor(leaf: WorkspaceLeaf, plugin: RekaPlugin) {
    super(leaf, plugin);
  }

  getViewType(): RekaViewType {
    return LIBRARY_VIEW;
  }

  getIcon(): string {
    return 'book-open';
  }

  getDisplayText(): string {
    return 'Library';
  }

  protected override onMounted(): void {
    const store = this.plugin.store;
    if (this.plugin.connection) {
      if (!store.notes && !store.notesError) void store.refreshNotes();
      if (!store.concepts) void store.refreshLearning();
    }
  }

  protected override onBeforeClose(): void {
    this.builtAccount = undefined;
    this.searchInput = undefined;
    this.filterButtons.clear();
  }

  protected renderContent(pane: HTMLElement): void {
    const store = this.plugin.store;
    const binding = this.plugin.connection;
    if (!binding) return;

    if (!this.searchInput || !pane.contains(this.searchInput) || this.builtAccount !== store.account) {
      pane.empty();
      pane.addClass('reka-library');
      this.builtAccount = store.account;
      this.filterButtons.clear();

      const header = pageHeading(pane, 'Library', 'book-open', binding.localName);
      action(header, 'Sync and preparation', () => { void this.plugin.openSyncTab(); }, {
        icon: 'refresh-cw', focus: 'library-sync',
      });

      const controls = pane.createDiv({ cls: 'reka-library-controls-stack' });
      const searchRow = controls.createDiv({ cls: 'reka-library-controls' });
      this.searchInput = searchRow.createEl('input', {
        attr: { type: 'search', placeholder: 'Search notes by title or folder…', 'aria-label': 'Search notes' },
      });
      this.searchInput.dataset.rekaFocus = 'library-search';
      this.searchInput.value = this.search.query;
      this.searchInput.oninput = () => {
        this.search.query = this.searchInput!.value;
        this.updateList();
      };

      const chips = controls.createDiv({ cls: 'reka-filter-chips', attr: { role: 'group', 'aria-label': 'Filter by preparation status' } });
      for (const { key, label } of filters) {
        const btn = action(chips, label, () => {
          this.search.filter = key;
          this.updateFilterButtons();
          this.updateList();
        }, { subtle: true, focus: `library-filter-${key}` });
        btn.addClass('reka-filter-chip');
        this.filterButtons.set(key, btn);
      }

      this.statusEl = pane.createDiv({ cls: 'reka-library-status' });
      this.listEl = pane.createEl('ul', { cls: 'reka-entry-list', attr: { 'aria-label': 'Vault notes' } });
      this.emptyEl = pane.createEl('p', { cls: 'reka-list-empty', attr: { role: 'status' } });
    }

    this.updateFilterButtons();
    this.statusEl.empty();
    if (store.notesError) {
      this.statusEl.createEl('p', { cls: 'reka-inline-error', text: store.notesError, attr: { role: 'status' } });
    } else if (store.notesLoading && !store.notes) {
      this.statusEl.createEl('p', { cls: 'reka-help', text: 'Checking preparation status…', attr: { role: 'status' } });
    }

    this.updateList();
  }

  private updateFilterButtons(): void {
    for (const [key, btn] of this.filterButtons) {
      btn.setAttribute('aria-pressed', String(this.search.filter === key));
      btn.toggleClass('is-active', this.search.filter === key);
    }
  }

  private updateList(): void {
    const store = this.plugin.store;
    renderLibraryEntries(this.listEl, this.emptyEl, this.plugin, store.notes, store.concepts, this.search, {
      openNote: path => { void this.plugin.openNoteTab(path); },
      practiceNote: (noteId, title) => { void this.plugin.openPracticeTab(noteId, title); },
      openSource: path => {
        void this.plugin.openSourceNote(path, this.leaf).catch(error => new Notice(messageOf(error)));
      },
    });
  }
}
