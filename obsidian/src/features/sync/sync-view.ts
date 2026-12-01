import { type ViewStateResult, WorkspaceLeaf } from 'obsidian';
import type RekaPlugin from '../../main';
import { RekaTabView } from '../base-view';
import { renderSyncStatus } from '../library/notes';
import { AiRecoveryPanel } from '../practice/recovery';
import { SYNC_VIEW, type RekaViewType } from '../workspace';

export class SyncView extends RekaTabView {
  private recoveryPanel?: AiRecoveryPanel;
  private focusRecovery = false;

  constructor(leaf: WorkspaceLeaf, plugin: RekaPlugin) {
    super(leaf, plugin);
  }

  getViewType(): RekaViewType {
    return SYNC_VIEW;
  }

  getIcon(): string {
    return 'refresh-cw';
  }

  getDisplayText(): string {
    return 'Sync & preparation';
  }

  async setState(state: unknown, result: ViewStateResult): Promise<void> {
    const raw = (state && typeof state === 'object' ? state : {}) as { focusRecovery?: boolean };
    this.focusRecovery = raw.focusRecovery === true;
    result.history = true;
    await super.setState(state, result);
    if (!this.closed) this.renderView();
  }

  protected override showStatusInHeader(): boolean {
    return false;
  }

  protected override onMounted(): void {
    const store = this.plugin.store;
    if (this.plugin.connection && !store.notes && !store.notesError) {
      void store.refreshNotes();
    }
  }

  protected override onBeforeClose(): void {
    this.recoveryPanel?.destroy();
    this.recoveryPanel = undefined;
  }

  protected renderContent(pane: HTMLElement): void {
    const store = this.plugin.store;
    this.replacePreservingFocus(pane, () => {
      this.recoveryPanel?.destroy();
      this.recoveryPanel = undefined;
      renderSyncStatus(
        pane,
        this.plugin,
        store.notes,
        { loading: store.notesLoading, error: store.notesError },
        () => { void store.refreshNotes(); },
        container => {
          this.recoveryPanel = new AiRecoveryPanel(container, this.plugin.learningAi, () => {
            void store.refreshNotes();
            store.invalidateLearning();
          }, this.focusRecovery);
        },
      );
    });

    if (this.focusRecovery) {
      this.focusRecovery = false;
      pane.querySelector<HTMLElement>('.reka-recovery-sheet')?.scrollIntoView({ block: 'nearest' });
    }
  }
}
