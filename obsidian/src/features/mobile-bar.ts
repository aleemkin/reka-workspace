import { Menu, Platform } from 'obsidian';
import type RekaPlugin from '../main';
import { RekaTabView } from './base-view';
import {
  ANSWERS_VIEW,
  LIBRARY_VIEW,
  PRACTICE_VIEW,
  PROGRESS_VIEW,
  SETTINGS_VIEW,
  SYNC_VIEW,
} from './workspace';

const ACTIVE_CLASS = 'reka-mobile-active';
const BAR_VISIBLE_CLASS = 'reka-mobile-bar-visible';
const ACTION_CLASS = 'reka-mobile-nav-action';
const PINCH_THRESHOLD_PX = 24;
const TAP_MAX_MS = 300;
const TAP_MAX_MOVE_PX = 16;

/**
 * Manages mobile-only integration with Obsidian's bottom `.mobile-navbar`:
 * - Injects an `R` menu button into `.mobile-navbar` while a Reka tab is active.
 * - Hides the bottom bar by default on Reka views and reveals/toggles it via two-finger pinch or two-finger tap.
 * - Falls back cleanly if `.mobile-navbar` is unavailable so navigation is never locked out.
 */
export class MobileNavbarController {
  private observer?: MutationObserver;
  private observedNavbar?: HTMLElement;
  private actionEl?: HTMLElement;
  private active = false;
  private disposed = false;

  private trackingTwoFinger = false;
  private pinchTriggered = false;
  private startTime = 0;
  private startDist = 0;
  private startPoints: [{ x: number; y: number }, { x: number; y: number }] | null = null;
  private lastShownAt = 0;
  private singleTapStart: { x: number; y: number; time: number } | null = null;

  constructor(private plugin: RekaPlugin) {}

  init(): void {
    if (!Platform.isMobile) return;

    this.plugin.registerEvent(this.plugin.app.workspace.on('active-leaf-change', () => this.sync()));
    this.plugin.registerEvent(this.plugin.app.workspace.on('layout-change', () => this.sync()));

    this.plugin.registerDomEvent(document, 'touchstart', event => this.onTouchStart(event), { passive: true });
    this.plugin.registerDomEvent(document, 'touchmove', event => this.onTouchMove(event), { passive: true });
    this.plugin.registerDomEvent(document, 'touchend', event => this.onTouchEnd(event), { passive: true });
    this.plugin.registerDomEvent(document, 'touchcancel', () => this.resetGestures(), { passive: true });

    this.sync();
  }

  get integrated(): boolean {
    return Platform.isMobile && this.active && !!this.actionEl?.isConnected;
  }

  sync(): void {
    if (this.disposed || !Platform.isMobile) return;
    const view = this.plugin.app.workspace.getActiveViewOfType(RekaTabView);
    const shouldBeActive = !!view;

    if (!shouldBeActive) {
      this.deactivate();
      return;
    }

    const navbar = document.querySelector<HTMLElement>('.mobile-navbar');
    if (!navbar) {
      this.deactivate();
      return;
    }

    this.active = true;
    this.ensureButton(navbar);
    this.observeNavbar(navbar);
    document.body.classList.add(ACTIVE_CLASS);
  }

  showBar(): void {
    if (!this.active) return;
    this.lastShownAt = Date.now();
    document.body.classList.add(BAR_VISIBLE_CLASS);
    this.refreshActiveViewInsets();
  }

  hideBar(): void {
    document.body.classList.remove(BAR_VISIBLE_CLASS);
    this.refreshActiveViewInsets();
  }

  toggleBar(): void {
    if (document.body.classList.contains(BAR_VISIBLE_CLASS)) this.hideBar();
    else this.showBar();
  }

  dispose(): void {
    this.disposed = true;
    this.deactivate();
  }

  private deactivate(): void {
    this.active = false;
    this.resetGestures();
    document.body.classList.remove(ACTIVE_CLASS, BAR_VISIBLE_CLASS);
    this.observer?.disconnect();
    this.observer = undefined;
    this.observedNavbar = undefined;
    this.actionEl?.remove();
    this.actionEl = undefined;
  }

  private ensureButton(navbar: HTMLElement): void {
    const sample = navbar.querySelector<HTMLElement>('.mobile-navbar-action');
    const container = sample?.parentElement ?? navbar.querySelector<HTMLElement>('.mobile-navbar-actions') ?? navbar;
    const existing = container.querySelector<HTMLElement>(`.${ACTION_CLASS}`) ?? navbar.querySelector<HTMLElement>(`.${ACTION_CLASS}`);
    if (existing) {
      if (existing.parentElement !== container) container.append(existing);
      this.actionEl = existing;
      return;
    }

    const directButton = !!sample && !sample.querySelector('.clickable-icon') &&
      (sample.tagName === 'BUTTON' || sample.classList.contains('clickable-icon'));

    const btn = document.createElement('button');
    btn.type = 'button';
    btn.setAttribute('aria-label', 'Reka menu');
    btn.append(createRIcon());
    btn.onclick = event => {
      event.preventDefault();
      event.stopPropagation();
      this.openMenu(btn, event);
    };

    if (directButton) {
      btn.className = `mobile-navbar-action clickable-icon ${ACTION_CLASS} reka-mobile-r-btn`;
      container.append(btn);
      this.actionEl = btn;
      return;
    }

    const wrapper = document.createElement('div');
    wrapper.className = `mobile-navbar-action ${ACTION_CLASS}`;
    btn.className = 'clickable-icon reka-mobile-r-btn';
    wrapper.append(btn);
    container.append(wrapper);
    this.actionEl = wrapper;
  }

  private observeNavbar(navbar: HTMLElement): void {
    if (this.observedNavbar === navbar && this.observer) return;
    this.observer?.disconnect();
    this.observedNavbar = navbar;
    this.observer = new MutationObserver(() => {
      if (!this.disposed && this.active) {
        const sample = navbar.querySelector<HTMLElement>('.mobile-navbar-action');
        const container = sample?.parentElement ?? navbar.querySelector<HTMLElement>('.mobile-navbar-actions') ?? navbar;
        const mounted = container.querySelector(`.${ACTION_CLASS}`);
        if (!mounted || mounted.parentElement !== container) {
          this.ensureButton(navbar);
        }
      }
    });
    this.observer.observe(navbar, { childList: true, subtree: true });
  }

  private openMenu(anchor: HTMLElement, event: MouseEvent): void {
    const activeView = this.plugin.app.workspace.getActiveViewOfType(RekaTabView);
    const activeType = activeView?.getViewType();
    const store = this.plugin.store;
    const locked = store.recording || (store.busy && !!store.question);
    const connected = !this.plugin.restoring && !!this.plugin.connection;

    const menu = new Menu();
    if (connected) {
      menu.addItem(item => {
        item.setTitle('Home').setIcon('mic').setChecked(activeType === PRACTICE_VIEW).setDisabled(locked && activeType !== PRACTICE_VIEW)
          .onClick(() => {
            this.hideBar();
            if (activeType === PRACTICE_VIEW) store.openOverview();
            else void this.plugin.openHomeTab();
          });
      });
      menu.addItem(item => {
        item.setTitle('Library').setIcon('book-open').setChecked(activeType === LIBRARY_VIEW).setDisabled(locked && activeType !== LIBRARY_VIEW)
          .onClick(() => { this.hideBar(); void this.plugin.openLibraryTab(); });
      });
      menu.addItem(item => {
        item.setTitle('Answers').setIcon('message-square-text').setChecked(activeType === ANSWERS_VIEW).setDisabled(locked && activeType !== ANSWERS_VIEW)
          .onClick(() => { this.hideBar(); void this.plugin.openAnswersTab(); });
      });
      menu.addItem(item => {
        item.setTitle('Progress').setIcon('chart-no-axes-column').setChecked(activeType === PROGRESS_VIEW).setDisabled(locked && activeType !== PROGRESS_VIEW)
          .onClick(() => { this.hideBar(); void this.plugin.openProgressTab(); });
      });
      menu.addItem(item => {
        item.setTitle('Sync & preparation').setIcon('refresh-cw').setChecked(activeType === SYNC_VIEW).setDisabled(locked && activeType !== SYNC_VIEW)
          .onClick(() => { this.hideBar(); void this.plugin.openSyncTab(); });
      });
      menu.addSeparator();
      menu.addItem(item => {
        item.setTitle(this.plugin.busy ? 'Syncing…' : 'Sync now').setIcon('refresh-cw').setDisabled(locked || this.plugin.busy)
          .onClick(() => { this.hideBar(); this.plugin.syncNow(); });
      });
    }

    menu.addItem(item => {
      item.setTitle('Settings').setIcon('settings-2').setChecked(activeType === SETTINGS_VIEW).setDisabled(locked || activeType === SETTINGS_VIEW)
        .onClick(() => { this.hideBar(); void this.plugin.openSettingsTab(); });
    });

    const rect = anchor.getBoundingClientRect();
    if (rect.width > 0 && rect.height > 0) {
      menu.showAtPosition({ x: rect.left + rect.width / 2, y: rect.top });
    } else {
      menu.showAtMouseEvent(event);
    }
  }

  private onTouchStart(event: TouchEvent): void {
    if (!this.active) return;
    const target = event.target;
    if (!(target instanceof Node)) return;
    if (document.querySelector('.modal-container, .menu, .suggestion-container, .popover')) return;

    if (event.touches.length === 2) {
      const t0 = event.touches[0]!;
      const t1 = event.touches[1]!;
      if (this.isInsideNavbar(target)) return;
      this.singleTapStart = null;
      this.trackingTwoFinger = true;
      this.pinchTriggered = false;
      this.startTime = Date.now();
      this.startDist = Math.hypot(t1.clientX - t0.clientX, t1.clientY - t0.clientY);
      this.startPoints = [
        { x: t0.clientX, y: t0.clientY },
        { x: t1.clientX, y: t1.clientY },
      ];
      return;
    }

    if (event.touches.length === 1 && document.body.classList.contains(BAR_VISIBLE_CLASS) && !this.isInsideNavbar(target)) {
      const t0 = event.touches[0]!;
      this.singleTapStart = { x: t0.clientX, y: t0.clientY, time: Date.now() };
    } else {
      this.singleTapStart = null;
    }
  }

  private onTouchMove(event: TouchEvent): void {
    if (!this.active || !this.trackingTwoFinger || this.pinchTriggered || event.touches.length !== 2) return;
    const t0 = event.touches[0]!;
    const t1 = event.touches[1]!;
    const dist = Math.hypot(t1.clientX - t0.clientX, t1.clientY - t0.clientY);
    if (Math.abs(dist - this.startDist) >= PINCH_THRESHOLD_PX) {
      this.pinchTriggered = true;
      this.toggleBar();
    }
  }

  private onTouchEnd(event: TouchEvent): void {
    if (!this.active) return;
    if (this.trackingTwoFinger && !this.pinchTriggered && event.touches.length === 0 && event.changedTouches.length >= 1) {
      const elapsed = Date.now() - this.startTime;
      const movedTooFar = this.startPoints && Array.from(event.changedTouches).some(touch =>
        Math.min(
          Math.hypot(touch.clientX - this.startPoints![0].x, touch.clientY - this.startPoints![0].y),
          Math.hypot(touch.clientX - this.startPoints![1].x, touch.clientY - this.startPoints![1].y),
        ) > TAP_MAX_MOVE_PX,
      );
      if (elapsed <= TAP_MAX_MS && !movedTooFar) {
        this.toggleBar();
      }
    }

    if (event.touches.length < 2) {
      this.trackingTwoFinger = false;
      this.pinchTriggered = false;
      this.startPoints = null;
    }

    if (this.singleTapStart && event.touches.length === 0 && event.changedTouches.length === 1) {
      const t0 = event.changedTouches[0]!;
      const moved = Math.hypot(t0.clientX - this.singleTapStart.x, t0.clientY - this.singleTapStart.y);
      const elapsed = Date.now() - this.singleTapStart.time;
      const target = event.target;
      this.singleTapStart = null;
      if (
        moved <= TAP_MAX_MOVE_PX &&
        elapsed <= TAP_MAX_MS &&
        Date.now() - this.lastShownAt > 350 &&
        target instanceof Element &&
        target.closest('.reka-practice') &&
        !this.isInsideNavbar(target)
      ) {
        this.hideBar();
      }
    }
  }

  private resetGestures(): void {
    this.trackingTwoFinger = false;
    this.pinchTriggered = false;
    this.startPoints = null;
    this.singleTapStart = null;
  }

  private isInsideNavbar(node: Node): boolean {
    return node instanceof Element && !!node.closest('.mobile-navbar');
  }

  private refreshActiveViewInsets(): void {
    const view = this.plugin.app.workspace.getActiveViewOfType(RekaTabView);
    view?.onResize();
  }
}

function createRIcon(): SVGSVGElement {
  const ns = 'http://www.w3.org/2000/svg';
  const svg = document.createElementNS(ns, 'svg');
  svg.setAttribute('viewBox', '0 0 24 24');
  svg.setAttribute('width', '20');
  svg.setAttribute('height', '20');
  svg.setAttribute('fill', 'none');
  svg.setAttribute('stroke', 'currentColor');
  svg.setAttribute('stroke-width', '2');
  svg.setAttribute('stroke-linecap', 'round');
  svg.setAttribute('stroke-linejoin', 'round');
  svg.classList.add('svg-icon', 'reka-r-icon');

  const path = document.createElementNS(ns, 'path');
  path.setAttribute('d', 'M7 20V4h6.5a4.5 4.5 0 0 1 0 9H7m5.5 0L17.5 20');
  svg.append(path);
  return svg;
}
