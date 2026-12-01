import { type ViewStateResult, WorkspaceLeaf } from 'obsidian';
import type RekaPlugin from '../../main';
import { RekaTabView } from '../base-view';
import { AnswerHistory } from '../practice/history';
import { ANSWERS_VIEW, type AnswersViewState, type RekaViewType } from '../workspace';
import { buildAnswerActions } from './actions';

export class AnswersView extends RekaTabView {
  private history?: AnswerHistory;
  private pendingOpenId?: string;
  private builtAccount?: string;

  constructor(leaf: WorkspaceLeaf, plugin: RekaPlugin) {
    super(leaf, plugin);
  }

  getViewType(): RekaViewType {
    return ANSWERS_VIEW;
  }

  getIcon(): string {
    return 'message-square-text';
  }

  getDisplayText(): string {
    return 'Answers';
  }

  getState(): Record<string, unknown> {
    return this.pendingOpenId ? { attemptId: this.pendingOpenId } : {};
  }

  async setState(state: unknown, result: ViewStateResult): Promise<void> {
    const raw = (state && typeof state === 'object' ? state : {}) as Partial<AnswersViewState>;
    this.pendingOpenId = typeof raw.attemptId === 'string' ? raw.attemptId : undefined;
    result.history = true;
    await super.setState(state, result);
    if (!this.closed) this.renderView();
  }

  protected override onBeforeClose(): void {
    this.history = undefined;
    this.builtAccount = undefined;
  }

  protected renderContent(pane: HTMLElement): void {
    const store = this.plugin.store;
    if (!this.history || this.builtAccount !== store.account) {
      pane.empty();
      pane.addClass('reka-answers-pane');
      this.builtAccount = store.account;
      this.history = new AnswerHistory(pane, {
        practice: () => { void this.plugin.openHomeTab(); },
        reload: () => { void store.refreshAnswers(); },
        stopReading: () => store.stopPlayback(),
        ...buildAnswerActions(this.plugin, this.leaf),
      });
    }

    const entries = store.answerEntries();
    this.history.update(entries, {
      error: store.historyError || store.pollError,
      loading: store.historyLoading || (!entries.length && store.attemptIds().length > 0 && !store.pollInitialized),
      retry: !!store.historyError || !!store.pollError,
    });

    if (this.pendingOpenId && entries.some(entry => entry.id === this.pendingOpenId)) {
      const target = this.pendingOpenId;
      this.pendingOpenId = undefined;
      this.history.open(target);
    }
  }
}
