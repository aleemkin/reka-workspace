import type RekaPlugin from '../../main';
import { computePausedTreePaths } from './enrollment';

/**
 * Mirrors paused-note state onto Obsidian's File Explorer items via data attributes
 * so paused notes and fully paused folders are visible in the left sidebar.
 */
export class FileExplorerPauseBadges {
  private observers = new Map<HTMLElement, MutationObserver>();
  private frame: number | null = null;
  private disposed = false;

  constructor(private plugin: RekaPlugin) {}

  schedule(): void {
    if (this.disposed || this.frame !== null) return;
    this.frame = window.requestAnimationFrame(() => {
      this.frame = null;
      this.sync();
    });
  }

  sync(): void {
    if (this.disposed) return;
    const containers = new Set<HTMLElement>();
    for (const leaf of this.plugin.app.workspace.getLeavesOfType('file-explorer')) {
      const container = leaf.view?.containerEl;
      if (container instanceof HTMLElement) containers.add(container);
    }

    for (const [container, observer] of this.observers) {
      if (!containers.has(container) || !container.isConnected) {
        observer.disconnect();
        this.clearContainer(container);
        this.observers.delete(container);
      }
    }

    for (const container of containers) {
      if (!this.observers.has(container)) {
        const observer = new MutationObserver(() => this.schedule());
        observer.observe(container, { childList: true, subtree: true });
        this.observers.set(container, observer);
      }
    }

    const connected = !!this.plugin.connection?.connected;
    const { pausedFiles, pausedFolders } = connected
      ? computePausedTreePaths(this.plugin.store.notes, this.plugin.store.resolvedNotePaths())
      : { pausedFiles: new Set<string>(), pausedFolders: new Set<string>() };

    for (const container of containers) {
      this.applyBadges(container, pausedFiles, pausedFolders);
    }
  }

  dispose(): void {
    this.disposed = true;
    if (this.frame !== null) {
      window.cancelAnimationFrame(this.frame);
      this.frame = null;
    }
    for (const [container, observer] of this.observers) {
      observer.disconnect();
      this.clearContainer(container);
    }
    this.observers.clear();
  }

  private applyBadges(container: HTMLElement, pausedFiles: Set<string>, pausedFolders: Set<string>): void {
    const suffix = ' (Paused in Reka)';
    for (const el of Array.from(container.querySelectorAll<HTMLElement>('.nav-file-title[data-path]'))) {
      const path = el.dataset.path ?? '';
      const label = el.getAttribute('aria-label');
      if (pausedFiles.has(path)) {
        el.dataset.rekaPaused = 'true';
        if (label && !label.endsWith(suffix)) el.setAttribute('aria-label', `${label}${suffix}`);
      } else {
        if (el.dataset.rekaPaused) delete el.dataset.rekaPaused;
        if (label?.endsWith(suffix)) el.setAttribute('aria-label', label.slice(0, -suffix.length));
      }
    }
    for (const el of Array.from(container.querySelectorAll<HTMLElement>('.nav-folder-title[data-path]'))) {
      const path = el.dataset.path ?? '';
      if (pausedFolders.has(path)) el.dataset.rekaPaused = 'true';
      else if (el.dataset.rekaPaused) delete el.dataset.rekaPaused;
    }
  }

  private clearContainer(container: HTMLElement): void {
    const suffix = ' (Paused in Reka)';
    for (const el of Array.from(container.querySelectorAll<HTMLElement>('[data-reka-paused]'))) {
      delete el.dataset.rekaPaused;
      const label = el.getAttribute('aria-label');
      if (label?.endsWith(suffix)) el.setAttribute('aria-label', label.slice(0, -suffix.length));
    }
  }
}
