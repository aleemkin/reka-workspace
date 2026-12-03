import { Notice, TFile, type ViewStateResult, WorkspaceLeaf, setIcon } from 'obsidian';
import type RekaPlugin from '../../main';
import { messageOf } from '../../api/client';
import { RekaTabView } from '../base-view';
import { action, pill, renderMarkdownOrText } from '../ui';
import { NOTE_VIEW, type NoteViewState, type RekaViewType } from '../workspace';
import { formatEnrollmentResult } from './enrollment';
import { conceptState, conceptStateLabel } from './map-data';

const stateOrder = { revisit: 0, due: 1, new: 2, reviewed: 3 };

export class NoteView extends RekaTabView {
  private state: NoteViewState = { path: '' };

  constructor(leaf: WorkspaceLeaf, plugin: RekaPlugin) {
    super(leaf, plugin);
  }

  getViewType(): RekaViewType {
    return NOTE_VIEW;
  }

  getIcon(): string {
    return 'graduation-cap';
  }

  getDisplayText(): string {
    if (!this.state.path) return 'Note';
    return this.state.path.split('/').at(-1)?.replace(/\.md$/i, '') || 'Note';
  }

  getState(): Record<string, unknown> {
    return { ...this.state };
  }

  async setState(state: unknown, result: ViewStateResult): Promise<void> {
    const raw = (state && typeof state === 'object' ? state : {}) as Partial<NoteViewState>;
    this.state = {
      path: typeof raw.path === 'string' ? raw.path : '',
      conceptId: typeof raw.conceptId === 'string' ? raw.conceptId : undefined,
    };
    result.history = true;
    await super.setState(state, result);
    if (this.plugin.connection) void this.plugin.store.refreshLearning();
    if (!this.closed) this.renderView();
  }

  protected override onMounted(): void {
    if (this.plugin.connection) void this.plugin.store.refreshLearning();
  }

  protected renderContent(pane: HTMLElement): void {
    this.replacePreservingFocus(pane, () => {
      const store = this.plugin.store;
      const path = this.state.path;
      const title = this.getDisplayText();

      const breadcrumbBar = pane.createDiv({ cls: 'reka-breadcrumb-bar' });
      const crumbs = breadcrumbBar.createEl('nav', { cls: 'reka-breadcrumbs', attr: { 'aria-label': 'Breadcrumb' } });
      action(crumbs, 'Library', () => { void this.plugin.openLibraryTab(); }, { icon: 'book-open', subtle: true, focus: 'crumb-library' });
      if (path) {
        const folder = path.includes('/') ? path.slice(0, path.lastIndexOf('/')) : '';
        if (folder) {
          crumbs.createSpan({ cls: 'reka-breadcrumb-sep', text: '/' });
          crumbs.createSpan({ cls: 'reka-breadcrumb-text', text: folder });
        }
      }
      action(breadcrumbBar, 'Refresh', () => { void store.refreshLearning(true); }, {
        icon: 'refresh-cw', subtle: true, disabled: store.learningLoading, focus: 'note-refresh',
      });

      const header = pane.createEl('header', { cls: 'reka-note-hero' });
      header.createEl('h2', {
        cls: 'reka-page-title',
        text: title,
        attr: { tabindex: '-1', 'data-reka-focus': 'page-heading' },
      });

      const file = path ? this.plugin.app.vault.getAbstractFileByPath(path) : null;
      if (!(file instanceof TFile)) {
        pane.createEl('p', { cls: 'reka-help', text: 'This note is missing from the local vault.' });
        action(pane, 'Sync and preparation', () => { void this.plugin.openSyncTab(); }, { primary: true, focus: 'sync-status' });
        return;
      }

      const note = store.findNoteForPath(path);
      const enrolled = note?.lifecycle === 'active' && note.enrolled;
      const topics = (store.concepts ?? []).filter(concept => concept.noteId === note?.id);

      const controls = header.createDiv({ cls: 'reka-actions reka-map-note-actions' });
      if (enrolled && note?.extractionState === 'done') {
        action(controls, 'Practice this note', () => {
          void this.plugin.openPracticeTab(note.id, file.basename);
        }, { primary: true, icon: 'mic', focus: 'practice-note' });
      }
      if (note?.lifecycle === 'active') {
        const targetEnrolled = !note.enrolled;
        action(controls, targetEnrolled ? 'Resume practice' : 'Pause practice', () => {
          void store.setNotesEnrollment([note.id], targetEnrolled)
            .then(result => {
              if (result.failed) new Notice(formatEnrollmentResult(targetEnrolled, result));
            })
            .catch(error => new Notice(messageOf(error)));
        }, {
          icon: targetEnrolled ? 'play' : 'pause',
          disabled: store.updatingNoteIds.has(note.id),
          focus: 'toggle-note-enrollment',
        });
      }
      action(controls, 'Open source note', () => {
        void this.plugin.openSourceNote(file.path, this.leaf).catch(error => new Notice(messageOf(error)));
      }, { icon: 'file-text', focus: 'open-note' });
      if (store.notes && (!note || note.extractionState === 'pending' || note.extractionState === 'failed')) {
        action(controls, 'Sync and preparation', () => {
          void this.plugin.openSyncTab();
        }, { icon: 'refresh-cw', focus: 'sync-status' });
      }

      if (store.learningLoading || store.learningUnavailable.length) {
        pane.createEl('p', {
          cls: 'reka-help reka-map-status',
          attr: { role: 'status' },
          text: store.learningLoading
            ? 'Updating learning data…'
            : `Couldn’t refresh ${store.learningUnavailable.join(', ')}.`,
        });
      }

      if (!store.notes || !note || !enrolled || note.extractionState !== 'done' || !topics.length) {
        let message = 'Reka has no reviewable concepts for this note yet.';
        if (!store.notes) message = store.learningLoading ? 'Checking note status…' : 'Sync status is unavailable.';
        else if (!note) message = 'This note has not synced to Reka yet.';
        else if (note.lifecycle === 'excluded') message = 'This note is excluded from practice.';
        else if (!enrolled) message = 'Practice is paused for this note.';
        else if (note.extractionState === 'pending') message = 'Reka is preparing concepts from this note.';
        else if (note.extractionState === 'skipped') message = 'Reka skipped preparation for this note.';
        else if (note.extractionState === 'failed') message = 'Preparation failed. You can retry it in Sync and preparation.';
        else if (!store.concepts) message = store.learningLoading ? 'Loading concepts…' : 'Concept schedules are unavailable.';
        pane.createEl('p', { cls: 'reka-help reka-callout-card', text: message });
      }

      if (note?.lifecycle !== 'active' || !topics.length) return;

      const now = Date.now();
      topics.sort((a, b) => stateOrder[conceptState(a, now)] - stateOrder[conceptState(b, now)] || a.position - b.position || a.title.localeCompare(b.title));

      const dueCount = topics.filter(item => ['revisit', 'due'].includes(conceptState(item, now))).length;
      const masteredCount = topics.filter(item => item.mastered).length;
      const summaryLine = [
        `${topics.length} ${topics.length === 1 ? 'concept' : 'concepts'}`,
        dueCount ? `${dueCount} due` : undefined,
        masteredCount ? `${masteredCount} mastered` : undefined,
      ].filter(Boolean).join(' · ');

      const listHeader = pane.createDiv({ cls: 'reka-section-heading reka-note-concepts-heading' });
      listHeader.createEl('h3', { text: 'Concepts' });
      listHeader.createSpan({ cls: 'reka-help', text: summaryLine });

      const grid = pane.createDiv({ cls: 'reka-concept-grid' });
      for (const concept of topics) {
        const state = conceptState(concept, now);
        const card = grid.createEl('article', { cls: 'reka-concept-card-item' });
        if (concept.id === this.state.conceptId) card.dataset.focused = 'true';
        card.dataset.state = state;

        const topRow = card.createDiv({ cls: 'reka-concept-card-top' });
        const titleBtn = action(topRow, concept.title, () => {
          void this.plugin.openConceptTab(concept.id, file.path, concept.title);
        }, { subtle: true, focus: `open-concept-${concept.id}` });
        titleBtn.addClass('reka-concept-card-title');

        if (enrolled) {
          pill(topRow, conceptStateLabel(concept, now), concept.mastered && state === 'reviewed' ? 'done' : state);
        }

        if (concept.statement) {
          const excerpt = card.createDiv({ cls: 'reka-concept-card-excerpt' });
          void renderMarkdownOrText(this.plugin.app, excerpt, concept.statement, file.path, this);
        }

        const metaRow = card.createDiv({ cls: 'reka-concept-card-meta' });
        if (concept.kind) metaRow.createSpan({ text: concept.kind.replaceAll('_', ' ') });
        if (concept.keyTerms.length) metaRow.createSpan({ text: `${concept.keyTerms.length} key terms` });
        if (concept.anchors.length) metaRow.createSpan({ text: `${concept.anchors.length} ${concept.anchors.length === 1 ? 'excerpt' : 'excerpts'}` });
        if (enrolled && state === 'reviewed' && concept.dueAt > now) {
          const due = new Date(concept.dueAt).toLocaleDateString(undefined, { dateStyle: 'medium' });
          metaRow.createSpan({ text: `Next review ${due}` });
        }

        const cardActions = card.createDiv({ cls: 'reka-actions reka-concept-card-actions' });
        const readBtn = action(cardActions, 'Read concept', () => {
          void this.plugin.openConceptTab(concept.id, file.path, concept.title);
        }, { icon: 'book-open', focus: `read-${concept.id}` });
        setIcon(readBtn.createSpan({ cls: 'reka-icon reka-trail-icon', attr: { 'aria-hidden': 'true' } }), 'arrow-up-right');
        action(cardActions, 'Ask a follow-up', () => {
          void this.plugin.openChatTab({ concept_id: concept.id }, concept.title, {
            conceptId: concept.id,
            notePath: file.path,
          });
        }, { icon: 'message-square', subtle: true, focus: `chat-${concept.id}` });
      }
    });
  }
}
