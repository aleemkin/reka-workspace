import { action } from '../ui';
import { aiMessage, type LearningAi, type PendingAiRequest } from '../../api/learning-ai';

/**
 * Inline provider-neutral panel for reviewing and recovering interrupted AI requests inside the Sync tab.
 */
export class AiRecoveryPanel {
  private loading = false;
  private timer?: ReturnType<typeof setTimeout>;
  private requests?: PendingAiRequest[];
  private sheet: HTMLElement;
  private list: HTMLElement;
  private status: HTMLElement;
  private refreshBtn: HTMLButtonElement;
  private destroyed = false;

  constructor(
    root: HTMLElement,
    private api: LearningAi,
    private onRecovered: () => void,
    private showWhenEmpty = false,
  ) {
    this.sheet = root.createEl('section', { cls: 'reka-library-sheet reka-recovery-sheet' });
    this.sheet.hidden = !this.showWhenEmpty;
    const heading = this.sheet.createEl('header', { cls: 'reka-section-heading' });
    heading.createEl('h3', { text: 'Interrupted AI requests' });
    this.refreshBtn = action(heading, 'Check requests', () => { void this.load(); }, {
      icon: 'rotate-cw', subtle: true, focus: 'recovery-refresh',
    });
    this.sheet.createEl('p', {
      cls: 'reka-help',
      text: 'Check usage with your AI provider before allowing a retry. The original request may have incurred usage.',
    });
    this.status = this.sheet.createEl('p', { cls: 'reka-help', attr: { role: 'status' } });
    this.list = this.sheet.createDiv({ cls: 'reka-recovery-list' });
    void this.load();
  }

  destroy(): void {
    this.destroyed = true;
    clearTimeout(this.timer);
    this.timer = undefined;
  }

  private async load(request?: PendingAiRequest): Promise<void> {
    if (this.destroyed || this.loading) return;
    this.loading = true;
    this.status.textContent = request ? 'Allowing retry…' : 'Checking pending requests…';
    this.render();
    let result = '';
    if (request) {
      try {
        await this.api.recover(request.id);
        this.requests = this.requests?.filter(row => row.id !== request.id);
        this.onRecovered();
        result = 'Retry allowed. Paused learning can resume.';
      } catch (error) {
        result = aiMessage(error);
      }
    }
    if (this.destroyed) return;
    let loadError = false;
    try {
      this.requests = await this.api.pending();
    } catch (error) {
      loadError = true;
      result = [result, aiMessage(error)].filter(Boolean).join(' ');
    }
    this.loading = false;
    if (this.destroyed) return;
    this.status.textContent = result;
    this.sheet.hidden = !this.showWhenEmpty && !loadError && (this.requests?.length ?? 0) === 0;
    this.render();
  }

  private render(): void {
    clearTimeout(this.timer);
    this.refreshBtn.disabled = this.loading;
    this.list.empty();
    const now = Date.now();
    let next = Infinity;
    for (const request of this.requests ?? []) {
      const row = this.list.createEl('section');
      row.createEl('h4', { text: request.model });
      row.createEl('p', { cls: 'reka-help', text: `Started ${new Date(request.createdAt).toLocaleString()}` });
      const eligible = request.recoverAfter <= now;
      if (!eligible) {
        next = Math.min(next, request.recoverAfter);
        row.createEl('p', { cls: 'reka-help', text: `Retry available ${new Date(request.recoverAfter).toLocaleString()}` });
      }
      action(row, 'Allow retry', () => {
        if (window.confirm('Allow this request to retry? Your AI provider may count both the original request and the retry.')) {
          void this.load(request);
        }
      }, { disabled: this.loading || !eligible });
    }
    if (this.requests?.length === 0) {
      this.list.createEl('p', { cls: 'reka-help', text: 'There are no pending AI requests.' });
    }
    if (next < Infinity) {
      this.timer = setTimeout(() => { if (!this.destroyed) this.render(); }, Math.min(next - now, 60_000));
    }
  }
}
