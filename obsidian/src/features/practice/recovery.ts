import { App, Modal } from 'obsidian';
import { action } from '../ui';
import { aiMessage, type LearningAi, type PendingAiRequest } from '../../api/learning-ai';

export class AiRecovery extends Modal {
  private closed = true;
  private loading = false;
  private timer?: ReturnType<typeof setTimeout>;
  private requests?: PendingAiRequest[];
  private list!: HTMLElement;
  private status!: HTMLElement;
  private refresh!: HTMLButtonElement;

  constructor(app: App, private api: LearningAi, private recovered: () => void) { super(app); }

  onOpen(): void {
    this.closed = false;
    this.setTitle('Interrupted AI requests');
    this.contentEl.createEl('p', { text: 'Check usage with your AI provider before allowing a retry. The original request may have incurred usage.' });
    this.contentEl.createEl('a', {
      text: 'Open ChatGPT usage',
      attr: { href: 'https://chatgpt.com/settings/usage', target: '_blank', rel: 'noopener noreferrer' },
    });
    this.list = this.contentEl.createDiv({ cls: 'reka-recovery-list' });
    this.status = this.contentEl.createEl('p', { cls: 'reka-dialog-status', attr: { role: 'status' } });
    this.refresh = action(this.contentEl, 'Refresh', () => { void this.load(); });
    void this.load();
  }

  onClose(): void {
    this.closed = true;
    clearTimeout(this.timer);
    this.contentEl.empty();
  }

  private async load(request?: PendingAiRequest): Promise<void> {
    if (this.closed || this.loading) return;
    this.loading = true;
    this.status.textContent = request ? 'Allowing retry…' : 'Checking pending requests…';
    this.render();
    let result = '';
    if (request) {
      try {
        await this.api.recover(request.id);
        this.requests = this.requests?.filter(row => row.id !== request.id);
        this.recovered();
        result = 'Retry allowed. Paused learning can resume.';
      } catch (error) {
        result = aiMessage(error);
      }
    }
    if (this.closed) return;
    try { this.requests = await this.api.pending(); }
    catch (error) { result = [result, aiMessage(error)].filter(Boolean).join(' '); }
    this.loading = false;
    if (this.closed) return;
    this.status.textContent = result;
    this.render();
  }

  private render(): void {
    clearTimeout(this.timer);
    this.refresh.disabled = this.loading;
    this.list.empty();
    const now = Date.now();
    let next = Infinity;
    for (const request of this.requests ?? []) {
      const row = this.list.createEl('section');
      row.createEl('h4', { text: request.model });
      row.createEl('p', { text: `Started ${new Date(request.createdAt).toLocaleString()}` });
      const eligible = request.recoverAfter <= now;
      if (!eligible) {
        next = Math.min(next, request.recoverAfter);
        row.createEl('p', { text: `Retry available ${new Date(request.recoverAfter).toLocaleString()}` });
      }
      action(row, 'Allow retry', () => {
        if (window.confirm('Allow this request to retry? Your AI provider may count both the original request and the retry.')) {
          void this.load(request);
        }
      }, { disabled: this.loading || !eligible });
    }
    if (this.requests?.length === 0) this.list.createEl('p', { text: 'There are no pending AI requests.' });
    if (next < Infinity) this.timer = setTimeout(() => this.render(), Math.min(next - now, 60_000));
  }
}
