import { ItemView, WorkspaceLeaf } from 'obsidian';
import type RekaPlugin from '../main';
import { renderConnection } from './library/notes';
import { PRACTICE_VIEW, renderWorkspaceHeader, type RekaViewType } from './workspace';

/**
 * Shared base ItemView for all Reka workspace tabs.
 * Provides consistent theming, top workspace navigation, reactive store updates,
 * connection setup fallback, and focus preservation.
 */
export abstract class RekaTabView extends ItemView {
  override navigation = true;

  protected closed = true;
  protected headerEl!: HTMLElement;
  protected viewportEl!: HTMLElement;
  protected paneEl!: HTMLElement;
  private unsubscribe?: () => void;

  constructor(leaf: WorkspaceLeaf, protected plugin: RekaPlugin) {
    super(leaf);
  }

  abstract override getViewType(): RekaViewType;

  protected requiresConnection(): boolean {
    return true;
  }

  protected showStatusInHeader(): boolean {
    return true;
  }

  protected paneClass(): string {
    return 'reka-pane';
  }

  protected updateTabTitle(): void {
    (this.leaf as unknown as { updateHeader?: () => void }).updateHeader?.();
  }

  closeTab(): void {
    if (this.isSessionLocked()) return;
    this.leaf.detach();
  }

  handleSystemBack(): boolean {
    if (this.getViewType() === PRACTICE_VIEW) return false;
    if (this.isSessionLocked()) return true;
    this.closeTab();
    return true;
  }

  async onOpen(): Promise<void> {
    this.closed = false;
    this.buildShell();
    const doc = this.contentEl.ownerDocument;
    this.registerDomEvent(doc, 'visibilitychange', () => {
      if (doc.hidden) this.plugin.store.onWindowHidden();
      else this.plugin.store.onWindowVisible();
    });
    this.unsubscribe = this.plugin.store.subscribe(() => {
      this.onStoreUpdate();
    });
    this.onMounted();
    this.renderView();
  }

  async onClose(): Promise<void> {
    this.closed = true;
    this.unsubscribe?.();
    this.unsubscribe = undefined;
    this.onBeforeClose();
    this.contentEl.empty();
  }

  protected onMounted(): void {}
  protected onBeforeClose(): void {}
  protected onStoreUpdate(): void {
    this.renderView();
  }

  protected abstract renderContent(pane: HTMLElement): void;

  protected isSessionLocked(): boolean {
    const store = this.plugin.store;
    return store.recording || (store.busy && !!store.question);
  }

  protected buildShell(): void {
    const el = this.contentEl;
    el.empty();
    el.addClass('reka-practice');
    el.dataset.rekaTheme = this.plugin.settings.appearance;
    const shell = el.createDiv({ cls: 'reka-shell' });
    shell.createDiv({ cls: 'reka-top-reveal', attr: { 'aria-hidden': 'true' } });
    const headerSlot = shell.createDiv({ cls: 'reka-header-slot' });
    this.headerEl = headerSlot.createEl('header', { cls: 'reka-workspace-header' });
    this.viewportEl = shell.createEl('main', { cls: 'reka-viewport', attr: { tabindex: '-1' } });
    this.paneEl = this.viewportEl.createDiv({ cls: this.paneClass() });
  }

  renderView(): void {
    if (this.closed) return;
    this.contentEl.dataset.rekaTheme = this.plugin.settings.appearance;
    this.updateTabTitle();

    renderWorkspaceHeader(this.headerEl, this.plugin, this.getViewType(), {
      showStatus: this.showStatusInHeader(),
      locked: this.isSessionLocked(),
      onCloseTab: this.getViewType() !== PRACTICE_VIEW ? () => this.closeTab() : undefined,
    });

    const connected = !this.plugin.restoring && !!this.plugin.connection;
    if (this.requiresConnection() && !connected) {
      this.paneEl.className = 'reka-pane reka-setup-pane';
      this.replacePreservingFocus(this.paneEl, () => renderConnection(this.paneEl, this.plugin));
      return;
    }
    this.paneEl.className = this.paneClass();
    this.renderContent(this.paneEl);
  }

  protected replacePreservingFocus(parent: HTMLElement, render: () => void): void {
    const active = parent.ownerDocument.activeElement;
    const focus = active instanceof HTMLElement && parent.contains(active) ? active.dataset.rekaFocus : undefined;
    const scroll = this.viewportEl.scrollTop;
    parent.empty();
    render();
    this.viewportEl.scrollTop = scroll;
    if (!focus) return;
    const replacement = Array.from(parent.querySelectorAll<HTMLElement>('[data-reka-focus]:not(:disabled)'))
      .find(element => element.dataset.rekaFocus === focus);
    replacement?.focus({ preventScroll: true });
  }
}
