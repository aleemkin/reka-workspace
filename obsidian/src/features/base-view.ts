import { ItemView, Platform, WorkspaceLeaf } from 'obsidian';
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
  protected shellEl!: HTMLElement;
  protected headerEl!: HTMLElement;
  protected viewportEl!: HTMLElement;
  protected paneEl!: HTMLElement;
  private topRevealEl!: HTMLElement;
  private headerSlotEl!: HTMLElement;
  private hideHeaderTimer?: ReturnType<typeof setTimeout>;
  private navObserver?: ResizeObserver;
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
    this.plugin.mobileBar?.sync();
    this.renderView();
  }

  async onClose(): Promise<void> {
    this.closed = true;
    clearTimeout(this.hideHeaderTimer);
    this.hideHeaderTimer = undefined;
    this.navObserver?.disconnect();
    this.navObserver = undefined;
    this.unsubscribe?.();
    this.unsubscribe = undefined;
    this.onBeforeClose();
    this.contentEl.empty();
  }

  override onResize(): void {
    this.updateMobileBottomInset();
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
    this.shellEl = shell;
    this.topRevealEl = shell.createDiv({ cls: 'reka-top-reveal', attr: { 'aria-hidden': 'true' } });
    this.headerSlotEl = shell.createDiv({ cls: 'reka-header-slot' });
    this.headerEl = this.headerSlotEl.createEl('header', { cls: 'reka-workspace-header' });
    this.viewportEl = shell.createEl('main', { cls: 'reka-viewport', attr: { tabindex: '-1' } });
    this.paneEl = this.viewportEl.createDiv({ cls: this.paneClass() });

    for (const target of [this.topRevealEl, this.headerSlotEl]) {
      this.registerDomEvent(target, 'mouseenter', () => this.openHeaderBar());
      this.registerDomEvent(target, 'mouseleave', () => this.scheduleHideHeaderBar());
    }

    if (Platform.isMobile) {
      this.setupMobileInsets();
    }
  }

  private setupMobileInsets(): void {
    const doc = this.contentEl.ownerDocument;
    const win = doc.defaultView;
    const navbar = doc.querySelector<HTMLElement>('.mobile-navbar');
    if (navbar && typeof ResizeObserver !== 'undefined') {
      this.navObserver = new ResizeObserver(() => this.updateMobileBottomInset());
      this.navObserver.observe(navbar);
    }
    if (win) {
      this.registerDomEvent(win, 'resize', () => this.updateMobileBottomInset());
      if (win.visualViewport) {
        const vv = win.visualViewport;
        const onViewport = () => this.updateMobileBottomInset();
        vv.addEventListener('resize', onViewport);
        this.register(() => vv.removeEventListener('resize', onViewport));
      }
    }
    this.updateMobileBottomInset();
  }

  private updateMobileBottomInset(): void {
    if (!Platform.isMobile || this.closed) return;
    const doc = this.contentEl.ownerDocument;
    const win = doc.defaultView;
    const keyboardOpen = doc.body.classList.contains('is-keyboard-open') ||
      (!!win?.visualViewport && win.innerHeight - win.visualViewport.height > 140);
    if (keyboardOpen) {
      this.contentEl.style.setProperty('--reka-mobile-bottom', '0px');
      return;
    }
    if (this.plugin.mobileBar?.integrated && !doc.body.classList.contains('reka-mobile-bar-visible')) {
      this.contentEl.style.setProperty('--reka-mobile-bottom', 'env(safe-area-inset-bottom, 0px)');
      return;
    }
    const navbar = doc.querySelector<HTMLElement>('.mobile-navbar');
    if (!navbar) return;
    const navRect = navbar.getBoundingClientRect();
    const elRect = this.contentEl.getBoundingClientRect();
    if (navRect.height > 0 && navRect.width > 0 && elRect.height > 0) {
      const overlap = Math.max(0, Math.ceil(elRect.bottom - navRect.top) + 10);
      this.contentEl.style.setProperty('--reka-mobile-bottom', `${overlap}px`);
    } else if (navRect.height === 0) {
      this.contentEl.style.setProperty('--reka-mobile-bottom', '0px');
    }
  }

  private openHeaderBar(): void {
    clearTimeout(this.hideHeaderTimer);
    this.hideHeaderTimer = undefined;
    this.shellEl.dataset.headerOpen = 'true';
  }

  private scheduleHideHeaderBar(): void {
    clearTimeout(this.hideHeaderTimer);
    this.hideHeaderTimer = setTimeout(() => {
      this.hideHeaderTimer = undefined;
      if (!this.closed) delete this.shellEl.dataset.headerOpen;
    }, 1000);
  }

  renderView(): void {
    if (this.closed) return;
    this.contentEl.dataset.rekaTheme = this.plugin.settings.appearance;
    this.updateTabTitle();
    if (Platform.isMobile) this.updateMobileBottomInset();

    renderWorkspaceHeader(this.headerEl, this.plugin, this.getViewType(), {
      showStatus: this.showStatusInHeader(),
      locked: this.isSessionLocked(),
      onCloseTab: this.getViewType() !== PRACTICE_VIEW && !Platform.isMobile ? () => this.closeTab() : undefined,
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
