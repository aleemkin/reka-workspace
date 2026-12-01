import { type ViewStateResult, WorkspaceLeaf } from 'obsidian';
import type RekaPlugin from '../../main';
import { RekaTabView } from '../base-view';
import { answerNoteTitle, renderAnswer } from '../practice/answers';
import { action } from '../ui';
import { ANSWER_VIEW, type AnswerViewState, type RekaViewType } from '../workspace';
import { buildAnswerActions } from './actions';

export class AnswerDetailView extends RekaTabView {
  private state: AnswerViewState = { attemptId: '' };
  private card?: HTMLDetailsElement;
  private renderedResult?: Record<string, unknown>;
  private renderedAttempt = '';

  constructor(leaf: WorkspaceLeaf, plugin: RekaPlugin) {
    super(leaf, plugin);
  }

  getViewType(): RekaViewType {
    return ANSWER_VIEW;
  }

  getIcon(): string {
    return 'message-square-text';
  }

  getDisplayText(): string {
    const store = this.plugin.store;
    const result = this.state.attemptId ? store.results.get(this.state.attemptId) : undefined;
    const prompt = this.state.attemptId ? store.prompts.get(this.state.attemptId) : undefined;
    if (prompt?.question) {
      return prompt.question.length > 32 ? `${prompt.question.slice(0, 31)}…` : prompt.question;
    }
    if (result) return answerNoteTitle(result, prompt);
    return this.state.title || 'Answer';
  }

  getState(): Record<string, unknown> {
    return { ...this.state };
  }

  async setState(state: unknown, result: ViewStateResult): Promise<void> {
    const raw = (state && typeof state === 'object' ? state : {}) as Partial<AnswerViewState>;
    const nextId = typeof raw.attemptId === 'string' ? raw.attemptId : '';
    if (nextId !== this.state.attemptId) {
      this.renderedAttempt = '';
      this.renderedResult = undefined;
      this.card = undefined;
    }
    this.state = {
      attemptId: nextId,
      title: typeof raw.title === 'string' ? raw.title : undefined,
    };
    result.history = true;
    await super.setState(state, result);
    if (!this.closed) this.renderView();
  }

  protected override paneClass(): string {
    return 'reka-pane reka-reader-pane';
  }

  protected override onBeforeClose(): void {
    this.card = undefined;
    this.renderedResult = undefined;
    this.renderedAttempt = '';
  }

  protected renderContent(pane: HTMLElement): void {
    const store = this.plugin.store;
    const id = this.state.attemptId;
    const result = id ? store.results.get(id) : undefined;
    const prompt = id ? store.prompts.get(id) : undefined;

    if (!id || !result) {
      this.card = undefined;
      this.renderedResult = undefined;
      this.renderedAttempt = '';
      pane.empty();
      const breadcrumbBar = pane.createDiv({ cls: 'reka-breadcrumb-bar' });
      const crumbs = breadcrumbBar.createEl('nav', { cls: 'reka-breadcrumbs' });
      action(crumbs, 'Answers', () => { void this.plugin.openAnswersTab(); }, { icon: 'message-square-text', subtle: true });

      const box = pane.createEl('section', { cls: 'reka-centered' });
      if (id && (store.historyLoading || store.attemptIds().includes(id))) {
        box.createEl('p', { cls: 'reka-stage-loader', text: 'Loading answer details…', attr: { role: 'status' } });
      } else {
        box.createEl('h2', { text: 'Answer not found', attr: { tabindex: '-1', 'data-reka-focus': 'page-heading' } });
        box.createEl('p', { cls: 'reka-help', text: 'Select an answer from your Answers archive or complete a practice question.' });
        action(box, 'Open Answers', () => { void this.plugin.openAnswersTab(); }, { primary: true, icon: 'message-square-text' });
      }
      return;
    }

    if (!this.card || !pane.contains(this.card) || this.renderedAttempt !== id) {
      pane.empty();
      const breadcrumbBar = pane.createDiv({ cls: 'reka-breadcrumb-bar' });
      const crumbs = breadcrumbBar.createEl('nav', { cls: 'reka-breadcrumbs', attr: { 'aria-label': 'Breadcrumb' } });
      action(crumbs, 'Answers', () => { void this.plugin.openAnswersTab(id); }, { icon: 'message-square-text', subtle: true, focus: 'crumb-answers' });
      this.card = pane.createEl('details', { cls: 'reka-answer' });
      this.card.open = true;
      this.renderedAttempt = id;
      this.renderedResult = undefined;
    }

    if (this.renderedResult !== result) {
      renderAnswer(this.card, id, result, prompt, buildAnswerActions(this.plugin, this.leaf, { allowOpenInTab: false }));
      this.card.open = true;
      this.renderedResult = result;
    }
  }
}
