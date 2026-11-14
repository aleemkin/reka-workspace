import { setIcon } from 'obsidian';
import { action, pageHeading } from '../ui';
import { AnswerActions, AnswerPrompt, answerNoteTitle, answerState, answerStatus, renderAnswer } from './answers';

interface AnswerEntry {
  id: string;
  result: Record<string, unknown>;
  prompt?: AnswerPrompt;
}

type Filter = 'all' | 'ready' | 'attention';
const filters: Record<Filter, string> = { all: 'All answers', ready: 'Feedback ready', attention: 'Needs attention' };

export class AnswerHistory {
  private entries: AnswerEntry[] = [];
  private selected?: string;
  private shown?: AnswerEntry;
  private filter: Filter = 'all';
  private readonly status: HTMLElement;
  private readonly list: HTMLElement;
  private readonly inspector: HTMLElement;
  private readonly card: HTMLDetailsElement;
  private readonly filterControl: HTMLSelectElement;
  private loading = false;
  private error = '';
  private retry = false;

  constructor(private root: HTMLElement, private handlers: AnswerActions & { practice: () => void; reload: () => void; stopReading: () => void }) {
    const header = pageHeading(root, 'Answers', 'message-square');
    this.filterControl = header.createEl('select', { cls: 'reka-history-filter', attr: { 'aria-label': 'Filter answers' } });
    for (const [value, label] of Object.entries(filters)) {
      this.filterControl.createEl('option', { text: label, attr: { value } });
    }
    this.filterControl.onchange = () => {
      const value = this.filterControl.value;
      this.handlers.stopReading();
      this.filter = value === 'ready' || value === 'attention' ? value : 'all';
      this.selected = undefined;
      this.render();
    };
    this.status = root.createDiv({ cls: 'reka-history-status' });

    const content = root.createDiv({ cls: 'reka-history-layout' });
    this.list = content.createDiv({ cls: 'reka-answer-list', attr: { 'aria-label': 'Answer history' } });
    this.inspector = content.createEl('section', { cls: 'reka-answer-inspector', attr: { 'aria-label': 'Selected answer' } });
    action(this.inspector, 'Back to answers', () => {
      const id = this.selected;
      this.handlers.stopReading();
      this.selected = undefined;
      this.render();
      Array.from(this.list.querySelectorAll('button')).find(button => button.dataset.attempt === id)?.focus();
    }, { icon: 'arrow-left' }).addClass('reka-answer-back');
    this.card = this.inspector.createEl('details', { cls: 'reka-answer' });
    this.reset();
  }

  reset(): void {
    this.entries = [];
    this.selected = this.shown = undefined;
    this.filter = 'all';
    this.loading = this.retry = false;
    this.error = '';
    this.status.empty();
    delete this.status.dataset.rendered;
    this.list.empty();
    this.card.empty();
    this.root.dataset.inspecting = 'false';
    this.filterControl.value = this.filter;
    this.filterControl.hidden = this.list.hidden = this.inspector.hidden = true;
  }

  update(entries: AnswerEntry[], state: { loading: boolean; error: string; retry: boolean }): void {
    this.entries = entries;
    this.loading = state.loading;
    this.error = state.error;
    this.retry = state.retry;
    this.render();
  }

  open(id: string): void {
    if (!this.entries.some(entry => entry.id === id)) return;
    this.handlers.stopReading();
    this.filter = 'all';
    this.inspect(id);
  }

  private inspect(id: string): void {
    this.selected = id;
    this.render();
    this.card.open = true;
    const heading = this.card.querySelector('summary');
    heading?.focus({ preventScroll: true });
    heading?.scrollIntoView({ block: 'nearest' });
  }

  private render(): void {
    const active = this.root.ownerDocument.activeElement;
    const activeId = active instanceof HTMLButtonElement && this.list.contains(active) ? active.dataset.attempt : undefined;
    const visible = this.entries.filter(entry => this.filter === 'all' || answerState(entry.result) === this.filter);
    if (!visible.some(entry => entry.id === this.selected)) this.selected = undefined;
    const inspected = visible.find(entry => entry.id === this.selected) ?? visible[0];
    this.root.dataset.inspecting = String(!!this.selected);
    this.filterControl.value = this.filter;
    this.filterControl.hidden = this.entries.length === 0;
    this.list.hidden = this.inspector.hidden = !inspected;
    this.renderStatus(visible.length);

    this.list.empty();
    for (const entry of visible) {
      const title = answerNoteTitle(entry.result, entry.prompt);
      const button = action(this.list, entry.prompt?.question || title, () => {
        this.handlers.stopReading();
        this.inspect(entry.id);
      });
      button.addClass('reka-answer-item');
      button.dataset.attempt = entry.id;
      if (entry.id === inspected?.id) button.setAttribute('aria-current', 'true');
      const meta = button.createSpan({ cls: 'reka-answer-item-meta' });
      if (entry.prompt?.question) meta.createSpan({ text: title });
      meta.createSpan({ cls: 'reka-answer-item-status', text: answerStatus(entry.result) });
      button.dataset.answerState = answerState(entry.result);
      if (activeId && activeId === entry.id) button.focus({ preventScroll: true });
    }
    if (!inspected) {
      this.shown = undefined;
      this.card.empty();
      return;
    }
    if (this.shown?.id !== inspected.id) {
      this.card.empty();
      this.card.open = true;
    }
    if (this.shown?.id !== inspected.id || this.shown.result !== inspected.result || this.shown.prompt !== inspected.prompt) {
      renderAnswer(this.card, inspected.id, inspected.result, inspected.prompt, this.handlers);
    }
    this.shown = inspected;
  }

  private renderStatus(visible: number): void {
    const message = this.error || (this.loading && !this.entries.length ? 'Loading answers…' : '');
    const signature = JSON.stringify([message, this.retry, this.filter, this.entries.length > 0, visible > 0]);
    if (this.status.dataset.rendered === signature) return;
    this.status.dataset.rendered = signature;
    this.status.empty();
    if (message) {
      this.status.createEl('p', { cls: 'reka-help', text: message, attr: { role: 'status' } });
      if (this.retry) action(this.status, 'Reload answers', this.handlers.reload);
    } else if (!this.entries.length) {
      const mark = this.status.createSpan({ cls: 'reka-answer-empty-mark', attr: { 'aria-hidden': 'true' } });
      setIcon(mark, 'message-square');
      this.status.createEl('h3', { text: 'No answers yet' });
      this.status.createEl('p', { cls: 'reka-help', text: 'Your submitted answers and feedback will appear here.' });
      action(this.status, 'Go to practice', this.handlers.practice, { primary: true });
    } else if (!visible) {
      this.status.createEl('p', { cls: 'reka-help', text: this.filter === 'ready' ? 'No feedback ready yet.' : 'No answers need attention.' });
    }
  }
}
