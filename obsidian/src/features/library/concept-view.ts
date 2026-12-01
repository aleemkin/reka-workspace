import { Notice, type ViewStateResult, WorkspaceLeaf, setIcon } from 'obsidian';
import type RekaPlugin from '../../main';
import { messageOf } from '../../api/client';
import { RekaTabView } from '../base-view';
import { action, copyAction, pill, renderMarkdownOrText } from '../ui';
import { CONCEPT_VIEW, type ConceptViewState, type RekaViewType } from '../workspace';
import { conceptState, conceptStateLabel, type LearningConcept } from './map-data';

export class ConceptView extends RekaTabView {
  private state: ConceptViewState = { conceptId: '' };

  constructor(leaf: WorkspaceLeaf, plugin: RekaPlugin) {
    super(leaf, plugin);
  }

  getViewType(): RekaViewType {
    return CONCEPT_VIEW;
  }

  getIcon(): string {
    return 'lightbulb';
  }

  getDisplayText(): string {
    const concept = this.state.conceptId ? this.plugin.store.findConcept(this.state.conceptId) : undefined;
    return concept?.title || this.state.title || 'Concept';
  }

  getState(): Record<string, unknown> {
    return { ...this.state };
  }

  async setState(state: unknown, result: ViewStateResult): Promise<void> {
    const raw = (state && typeof state === 'object' ? state : {}) as Partial<ConceptViewState>;
    this.state = {
      conceptId: typeof raw.conceptId === 'string' ? raw.conceptId : '',
      notePath: typeof raw.notePath === 'string' ? raw.notePath : undefined,
      title: typeof raw.title === 'string' ? raw.title : undefined,
    };
    result.history = true;
    await super.setState(state, result);
    if (this.plugin.connection) void this.plugin.store.refreshLearning();
    if (!this.closed) this.renderView();
  }

  protected override onMounted(): void {
    if (this.plugin.connection) void this.plugin.store.refreshLearning();
  }

  protected override paneClass(): string {
    return 'reka-pane reka-reader-pane';
  }

  protected renderContent(pane: HTMLElement): void {
    this.replacePreservingFocus(pane, () => {
      const store = this.plugin.store;
      if (!this.state.conceptId) {
        this.renderMissing(pane, 'No concept selected', 'Choose a concept from your Library or Progress dashboard to read it here.');
        return;
      }

      const concept = store.findConcept(this.state.conceptId);
      if (!concept) {
        if (store.learningLoading || !store.concepts) {
          const loading = pane.createEl('section', { cls: 'reka-centered' });
          loading.createEl('p', { cls: 'reka-stage-loader', text: 'Loading concept…', attr: { role: 'status' } });
          return;
        }
        this.renderMissing(pane, 'Concept not found', 'This concept may have been updated or removed when its note was re-prepared.');
        return;
      }

      if (this.state.title !== concept.title) {
        this.state.title = concept.title;
        this.updateTabTitle();
      }

      const paths = store.resolvedNotePaths();
      const notePath = paths.get(concept.noteId) ?? (concept.notePath ? store.localSourcePath(concept.notePath) : this.state.notePath);
      const noteTitle = notePath
        ? notePath.split('/').at(-1)?.replace(/\.md$/i, '') ?? concept.noteTitle
        : concept.noteTitle || 'Source note';
      const note = store.notes?.find(item => item.id === concept.noteId);
      const enrolled = note?.lifecycle === 'active' && note.enrolled;
      const now = Date.now();
      const state = conceptState(concept, now);

      // Breadcrumb & refresh bar
      const breadcrumbBar = pane.createDiv({ cls: 'reka-breadcrumb-bar' });
      const crumbs = breadcrumbBar.createEl('nav', { cls: 'reka-breadcrumbs', attr: { 'aria-label': 'Breadcrumb' } });
      action(crumbs, 'Library', () => { void this.plugin.openLibraryTab(); }, { icon: 'book-open', subtle: true, focus: 'crumb-library' });
      if (notePath) {
        crumbs.createSpan({ cls: 'reka-breadcrumb-sep', text: '/' });
        action(crumbs, noteTitle, () => { void this.plugin.openNoteTab(notePath, concept.id); }, { icon: 'file-text', subtle: true, focus: 'crumb-note' });
      }
      action(breadcrumbBar, 'Refresh', () => { void store.refreshLearning(true); }, {
        icon: 'refresh-cw', subtle: true, disabled: store.learningLoading, focus: 'concept-refresh',
      });

      // Hero header
      const hero = pane.createEl('header', { cls: 'reka-concept-hero' });
      const badges = hero.createDiv({ cls: 'reka-badge-row' });
      if (enrolled || !store.notes) {
        pill(badges, conceptStateLabel(concept, now), concept.mastered && state === 'reviewed' ? 'done' : state);
      }
      if (concept.kind) pill(badges, formatTag(concept.kind));
      if (concept.importance) pill(badges, `${formatTag(concept.importance)} importance`);

      hero.createEl('h2', {
        cls: 'reka-page-title',
        text: concept.title,
        attr: { tabindex: '-1', 'data-reka-focus': 'page-heading' },
      });

      const primaryActions = hero.createDiv({ cls: 'reka-actions reka-concept-actions' });
      action(primaryActions, 'Ask a follow-up', () => {
        void this.plugin.openChatTab({ concept_id: concept.id }, concept.title, {
          conceptId: concept.id,
          notePath,
        });
      }, { primary: true, icon: 'message-square', focus: 'concept-chat' });

      if (note && enrolled && note.extractionState === 'done') {
        action(primaryActions, 'Practice this note', () => {
          void this.plugin.openPracticeTab(note.id, noteTitle);
        }, { icon: 'mic', focus: 'concept-practice' });
      }

      if (notePath) {
        action(primaryActions, 'Open source note', () => {
          void this.plugin.openSourceNote(notePath, this.leaf).catch(error => new Notice(messageOf(error)));
        }, { icon: 'file-text', focus: 'concept-source' });
      }

      // Misconception banner
      if (concept.revisit) {
        const alert = pane.createEl('section', { cls: 'reka-callout-card reka-callout-warn' });
        const alertHeader = alert.createDiv({ cls: 'reka-callout-header' });
        setIcon(alertHeader.createSpan({ cls: 'reka-icon', attr: { 'aria-hidden': 'true' } }), 'alert-triangle');
        alertHeader.createEl('strong', { text: 'Flagged for another look' });
        alert.createEl('p', {
          text: 'A recent answer showed a misconception on this concept. Review the explanation below or talk it through with Reka.',
        });
      }

      // Core statement card
      const bodyCard = pane.createEl('section', { cls: 'reka-concept-section reka-reading-surface' });
      const bodyHeader = bodyCard.createDiv({ cls: 'reka-section-heading' });
      bodyHeader.createEl('h3', { text: 'Concept explanation' });
      if (concept.statement) {
        copyAction(bodyHeader, () => concept.statement, 'Copy', 'copy-statement');
      }
      if (concept.statement) {
        const statementEl = bodyCard.createDiv({ cls: 'reka-concept-statement' });
        void renderMarkdownOrText(this.plugin.app, statementEl, concept.statement, notePath ?? '', this);
      } else {
        bodyCard.createEl('p', { cls: 'reka-help', text: 'No concept statement is recorded for this item.' });
      }

      // Key terms
      if (concept.keyTerms.length) {
        const termsSection = pane.createEl('section', { cls: 'reka-concept-section' });
        termsSection.createEl('h3', { text: 'Key terms' });
        const chips = termsSection.createDiv({ cls: 'reka-chip-list' });
        for (const term of concept.keyTerms) {
          chips.createSpan({ cls: 'reka-term-chip', text: term });
        }
      }

      // Prerequisites
      if (concept.missingPrerequisites.length) {
        const prereqSection = pane.createEl('section', { cls: 'reka-concept-section reka-callout-card' });
        prereqSection.createEl('h3', { text: 'Helpful prerequisites' });
        const list = prereqSection.createEl('ul', { cls: 'reka-plain-list' });
        for (const prereq of concept.missingPrerequisites) {
          list.createEl('li', { text: prereq });
        }
      }

      // Source excerpts
      if (concept.anchors.length) {
        const excerptsSection = pane.createEl('section', { cls: 'reka-concept-section' });
        const excerptsHeader = excerptsSection.createDiv({ cls: 'reka-section-heading' });
        excerptsHeader.createEl('h3', { text: 'Source excerpts' });
        if (notePath) {
          action(excerptsHeader, 'Open note', () => {
            void this.plugin.openSourceNote(notePath, this.leaf).catch(error => new Notice(messageOf(error)));
          }, { icon: 'external-link', subtle: true, focus: 'excerpt-source' });
        }
        const quotes = excerptsSection.createDiv({ cls: 'reka-excerpt-list' });
        for (const quote of concept.anchors) {
          const quoteCard = quotes.createEl('blockquote', { cls: 'reka-excerpt-quote' });
          void renderMarkdownOrText(this.plugin.app, quoteCard, quote, notePath ?? '', this);
        }
      }

      // Recall & schedule metrics
      const scheduleSection = pane.createEl('section', { cls: 'reka-concept-section reka-schedule-card' });
      scheduleSection.createEl('h3', { text: 'Recall schedule' });
      const metrics = scheduleSection.createEl('dl', { cls: 'reka-answer-metrics' });
      this.metric(metrics, 'Reviews', String(concept.reviews));
      this.metric(metrics, 'Lapses', String(concept.lapses));
      if (concept.reviews > 0) {
        this.metric(metrics, 'Stability', `${concept.stabilityDays.toLocaleString(undefined, { maximumFractionDigits: 1 })} days`);
      }
      this.metric(metrics, 'Last reviewed', concept.lastReviewedAt
        ? new Date(concept.lastReviewedAt).toLocaleDateString(undefined, { dateStyle: 'medium' })
        : 'Not yet');
      this.metric(metrics, 'Next review', concept.dueAt > 0
        ? (concept.dueAt <= now ? 'Due now' : new Date(concept.dueAt).toLocaleDateString(undefined, { dateStyle: 'medium' }))
        : 'Ready for first recall');

      // Sibling concept navigation
      const siblings = (store.concepts ?? [])
        .filter(item => item.noteId === concept.noteId)
        .sort((a, b) => a.position - b.position || a.title.localeCompare(b.title));
      if (siblings.length > 1) {
        this.renderSiblings(pane, concept, siblings, notePath);
      }
    });
  }

  private renderSiblings(
    pane: HTMLElement,
    current: LearningConcept,
    siblings: LearningConcept[],
    notePath?: string,
  ): void {
    const index = siblings.findIndex(item => item.id === current.id);
    const prev = index > 0 ? siblings[index - 1] : undefined;
    const next = index >= 0 && index < siblings.length - 1 ? siblings[index + 1] : undefined;

    const nav = pane.createEl('section', { cls: 'reka-concept-section reka-sibling-nav' });
    const header = nav.createDiv({ cls: 'reka-section-heading' });
    header.createEl('h3', { text: `More from this note (${index + 1} of ${siblings.length})` });
    if (notePath) {
      action(header, 'View all in note', () => {
        void this.plugin.openNoteTab(notePath, current.id);
      }, { subtle: true, focus: 'view-all-note' });
    }

    const pager = nav.createDiv({ cls: 'reka-sibling-pager' });
    if (prev) {
      action(pager, `← ${prev.title}`, () => {
        void this.plugin.openConceptTab(prev.id, notePath, prev.title, { newTab: true });
      }, { focus: 'sibling-prev', title: `Open "${prev.title}" in a new tab` });
    }
    if (next) {
      action(pager, `${next.title} →`, () => {
        void this.plugin.openConceptTab(next.id, notePath, next.title, { newTab: true });
      }, { focus: 'sibling-next', title: `Open "${next.title}" in a new tab` });
    }
  }

  private renderMissing(pane: HTMLElement, title: string, detail: string): void {
    const empty = pane.createEl('section', { cls: 'reka-centered' });
    empty.createEl('h2', { text: title, attr: { tabindex: '-1', 'data-reka-focus': 'page-heading' } });
    empty.createEl('p', { cls: 'reka-help', text: detail });
    const controls = empty.createDiv({ cls: 'reka-actions' });
    action(controls, 'Open Library', () => { void this.plugin.openLibraryTab(); }, { primary: true, icon: 'book-open' });
    action(controls, 'Open Progress', () => { void this.plugin.openProgressTab(); }, { icon: 'chart-no-axes-column' });
  }

  private metric(list: HTMLElement, label: string, value: string): void {
    const cell = list.createDiv();
    cell.createEl('dt', { text: label });
    cell.createEl('dd', { text: value });
  }
}

function formatTag(raw: string): string {
  const clean = raw.replaceAll('_', ' ').trim();
  return clean ? clean.charAt(0).toUpperCase() + clean.slice(1) : '';
}
