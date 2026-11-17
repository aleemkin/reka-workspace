import { App, Modal } from 'obsidian';
import { action } from '../ui';
import { aiMessage, type ChatInput, type ChatMessage, type ChatSubject, type ChatThread, type LearningAi } from '../../api/learning-ai';

export class FollowUpChat extends Modal {
  private closed = true;
  private request?: AbortController;
  private threads: ChatThread[] = [];
  private thread?: ChatThread;
  private messages: ChatMessage[] = [];
  private pending?: ChatInput;
  private loading = false;
  private prompt!: HTMLTextAreaElement;
  private history!: HTMLElement;
  private status!: HTMLElement;
  private sending!: HTMLButtonElement;
  private retry!: HTMLButtonElement;
  private remove!: HTMLButtonElement;
  private reload!: HTMLButtonElement;
  private picker!: HTMLSelectElement;

  constructor(app: App, private api: LearningAi, private subject: ChatSubject, private topic: string) { super(app); }

  onOpen(): void {
    this.closed = false;
    this.setTitle('Ask a follow-up');
    this.contentEl.addClass('reka-chat');
    this.contentEl.createEl('p', { cls: 'reka-dialog-context', text: this.topic });
    const controls = this.contentEl.createDiv({ cls: 'reka-actions' });
    this.picker = controls.createEl('select', { attr: { 'aria-label': 'Conversation' } });
    this.picker.onchange = () => {
      const thread = this.threads.find(item => item.id === this.picker.value);
      void this.load(thread);
    };
    this.reload = action(controls, 'Refresh', () => { void this.loadThreads(this.thread?.id); });
    this.remove = action(controls, 'Delete conversation', () => { void this.deleteThread(); });
    this.history = this.contentEl.createDiv({ cls: 'reka-chat-history', attr: { 'aria-label': 'Conversation messages', tabindex: '0' } });
    this.status = this.contentEl.createEl('p', { cls: 'reka-dialog-status', attr: { role: 'status' } });
    const form = this.contentEl.createEl('form', { cls: 'reka-chat-form' });
    const label = form.createEl('label', { text: 'Your question' });
    this.prompt = label.createEl('textarea', { attr: { rows: '3', maxlength: '12000', required: '' } });
    this.sending = form.createEl('button', { cls: 'mod-cta', text: 'Send', attr: { type: 'submit' } });
    form.onsubmit = event => {
      event.preventDefault();
      const content = this.prompt.value.trim();
      if (content) void this.send({ id: crypto.randomUUID(), content }, false);
    };
    this.retry = action(form, 'Retry reply', () => {
      if (this.pending) void this.send(this.pending, true);
    });
    this.render();
    void this.loadThreads();
  }

  onClose(): void {
    this.closed = true;
    this.request?.abort();
    this.threads = [];
    this.messages = [];
    this.thread = undefined;
    this.pending = undefined;
    this.contentEl.empty();
  }

  private async loadThreads(id?: string): Promise<void> {
    await this.run(async () => {
      const threads = await this.api.threads(this.subject);
      if (this.closed) return;
      this.threads = threads;
      await this.read(id ? this.threads.find(item => item.id === id) : this.threads[0]);
    });
  }

  private async load(thread?: ChatThread): Promise<void> {
    await this.run(() => this.read(thread));
  }

  private async read(thread?: ChatThread): Promise<void> {
    const messages = thread ? await this.api.readThread(thread.id) : [];
    if (this.closed) return;
    if (thread?.id !== this.thread?.id) this.prompt.value = '';
    this.thread = thread;
    this.messages = messages;
    this.pending = undefined;
    const latestQuestion = [...messages].reverse().find(message => message.role === 'user');
    const prefix = thread ? `${thread.id}:` : '';
    if (latestQuestion && prefix && latestQuestion.id.startsWith(prefix) &&
        !messages.some(message => message.id === `${latestQuestion.id}:answer`)) {
      this.pending = { id: latestQuestion.id.slice(prefix.length), content: latestQuestion.content };
      this.status.textContent = 'The last question has no saved reply. A retry may incur AI usage again.';
    }
  }

  private async deleteThread(): Promise<void> {
    const thread = this.thread;
    if (!thread || !window.confirm('Delete this conversation and all of its messages?')) return;
    await this.run(async () => {
      await this.api.deleteThread(thread.id);
      if (this.closed) return;
      this.threads = this.threads.filter(item => item.id !== thread.id);
      this.thread = undefined;
      this.messages = [];
      this.pending = undefined;
      this.prompt.value = '';
      this.status.textContent = 'Conversation deleted.';
    });
  }

  private async send(input: ChatInput, retrying: boolean): Promise<void> {
    if (this.loading || this.closed || (!retrying && this.pending)) return;
    await this.run(async () => {
      const thread = this.thread ?? await this.api.createThread(this.subject);
      if (this.closed) return;
      if (!this.thread) this.threads = [thread, ...this.threads];
      this.thread = thread;
      this.pending = input;
      const messageId = `${thread.id}:${input.id}`;
      if (!this.messages.some(message => message.id === messageId)) {
        this.messages.push({ id: messageId, role: 'user', content: input.content });
      }
      this.prompt.value = '';
      this.render();
      const output = this.addMessage('assistant', '');
      output.classList.add('reka-chat-streaming');
      this.history.scrollTop = this.history.scrollHeight;
      this.status.textContent = 'Waiting for a reply…';
      const controller = new AbortController();
      this.request = controller;
      const timeout = setTimeout(() => controller.abort(), 6 * 60_000);
      try {
        const reply = await this.api.reply(thread.id, input, controller.signal, delta => {
          if (this.closed) return;
          const follow = this.history.scrollHeight - this.history.scrollTop - this.history.clientHeight < 50;
          output.append(delta);
          if (follow) this.history.scrollTop = this.history.scrollHeight;
        });
        if (this.closed) return;
        this.messages.push(reply);
        this.pending = undefined;
        this.status.textContent = 'Reply ready.';
      } catch (error) {
        if (this.closed) return;

        const stored = await this.api.readThread(thread.id).catch(() => null);
        if (this.closed) return;
        if (stored?.some(message => message.id === `${messageId}:answer`)) {
          this.messages = stored;
          this.pending = undefined;
          this.status.textContent = 'Reply ready.';
        } else {
          this.status.textContent = `${controller.signal.aborted ? 'The reply timed out.' : aiMessage(error)} Retrying may incur AI usage again.`;
        }
      } finally {
        clearTimeout(timeout);
        this.request = undefined;
      }
    });
  }

  private async run(work: () => Promise<void>): Promise<void> {
    if (this.loading || this.closed) return;
    this.loading = true;
    this.status.textContent = '';
    this.render();
    try { await work(); }
    catch (error) { if (!this.closed) this.status.textContent = aiMessage(error); }
    finally {
      this.loading = false;
      if (!this.closed) this.render();
    }
  }

  private addMessage(role: ChatMessage['role'], text: string): HTMLElement {
    const message = this.history.createEl('article', { cls: 'reka-chat-message' });
    message.createEl('strong', { text: role === 'user' ? 'You' : 'Reka' });
    return message.createEl('p', { text });
  }

  private render(): void {
    this.picker.empty();
    this.picker.createEl('option', { text: 'New conversation', attr: { value: '' } });
    for (const thread of this.threads) {
      this.picker.createEl('option', {
        text: new Date(thread.createdAt).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }),
        attr: { value: thread.id },
      });
    }
    this.picker.value = this.thread?.id ?? '';
    this.picker.disabled = this.reload.disabled = this.loading;
    this.remove.hidden = !this.thread;
    this.remove.disabled = this.loading;
    this.prompt.disabled = this.sending.disabled = this.loading || !!this.pending;
    this.retry.hidden = !this.pending;
    this.retry.disabled = this.loading;
    this.history.empty();
    for (const message of this.messages) this.addMessage(message.role, message.content);
    if (!this.messages.length) {
      this.history.createEl('p', { text: this.loading ? 'Loading conversation…' : 'Ask about the selected concept or answer. Conversations expire after seven days.' });
    }
    this.history.scrollTop = this.history.scrollHeight;
  }
}
