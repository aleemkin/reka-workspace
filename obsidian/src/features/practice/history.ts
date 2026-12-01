import { setIcon } from 'obsidian';
import { action, pageHeading, pill } from '../ui';
import {
  AnswerActions,
  AnswerPrompt,
  answerNoteTitle,
  answerState,
  answerStatus,
  feedbackTitle,
  renderAnswer,
} from './answers';

interface AnswerEntry {
  id: string;
  result: Record<string, unknown>;
  prompt?: AnswerPrompt;
}

type Filter = 'all' | 'ready' | 'pending' | 'attention';
const filterLabels: { key: Filter; label: string }[] = [
  { key: 'all', label: 'All' },
  { key: 'ready', label: 'Ready' },
  { key: 'pending', label: 'Pending' },
  { key: 'attention', label: 'Needs attention' },
];

export class AnswerHistory {
  private entries: AnswerEntry[] = [];
  private selected?: string;
  private shown?: AnswerEntry;
  private filter: Filter = 'all';
  private query = '';
  private readonly refreshBtn: HTMLButtonElement;
  private readonly controlsBar: HTMLElement;
  private readonly searchInput: HTMLInputElement;
  private readonly filterButtons = new Map<Filter, HTMLButtonElement>();
  private readonly status: HTMLElement;
  private readonly list: HTMLElement;
  private readonly inspector: HTMLElement;
  private readonly card: HTMLDetailsElement;
  private loading = false;
  private error = '';
  private retry = false;

  constructor(private root: HTMLElement, private handlers: AnswerActions & { practice: () => void; reload: () => void; stopReading: () => void }) {
    const header = pageHeading(root, 'Answers', 'message-square-text');
    this.refreshBtn = action(header, 'Refresh', () => {
      this.handlers.reload();
    }, { icon: 'refresh-cw', subtle: true, focus: 'answers-refresh' });

    this.controlsBar = root.createDiv({ cls: 'reka-answers-controls' });
    this.searchInput = this.controlsBar.createEl('input', {
      attr: { type: 'search', placeholder: 'Search questions, notes, or transcripts…', 'aria-label': 'Search answers' },
    });
    this.searchInput.dataset.rekaFocus = 'answers-search';
    this.searchInput.oninput = () => {
      this.query = this.searchInput.value;
      this.render();
    };

    const chips = this.controlsBar.createDiv({
      cls: 'reka-filter-chips',
      attr: { role: 'group', 'aria-label': 'Filter answers by status' },
    });
    for (const { key, label } of filterLabels) {
      const btn = action(chips, label, () => {
        this.handlers.stopReading();
        this.filter = key;
        this.selected = undefined;
        this.render();
      }, { subtle: true, focus: `answers-filter-${key}` });
      btn.addClass('reka-filter-chip');
      this.filterButtons.set(key, btn);
    }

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
    this.query = '';
    this.searchInput.value = '';
    this.loading = this.retry = false;
    this.error = '';
    this.status.empty();
    delete this.status.dataset.rendered;
    this.list.empty();
    this.card.empty();
    this.root.dataset.inspecting = 'false';
    this.controlsBar.hidden = this.list.hidden = this.inspector.hidden = true;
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
    this.query = '';
    this.searchInput.value = '';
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

  private matchesQuery(entry: AnswerEntry, query: string): boolean {
    if (!query) return true;
    const title = answerNoteTitle(entry.result, entry.prompt).toLocaleLowerCase();
    const question = (entry.prompt?.question ?? '').toLocaleLowerCase();
    const transcript = typeof entry.result.transcript === 'string' ? entry.result.transcript.toLocaleLowerCase() : '';
    return title.includes(query) || question.includes(query) || transcript.includes(query);
  }

  private render(): void {
    const active = this.root.ownerDocument.activeElement;
    const activeId = active instanceof HTMLButtonElement && this.list.contains(active) ? active.dataset.attempt : undefined;
    const counts = { all: this.entries.length, ready: 0, pending: 0, attention: 0 };
    for (const entry of this.entries) counts[answerState(entry.result)]++;

    const needle = this.query.trim().toLocaleLowerCase();
    const visible = this.entries.filter(entry =>
      (this.filter === 'all' || answerState(entry.result) === this.filter) && this.matchesQuery(entry, needle),
    );
    if (!visible.some(entry => entry.id === this.selected)) this.selected = undefined;
    const inspected = visible.find(entry => entry.id === this.selected) ?? visible[0];

    this.root.dataset.inspecting = String(!!this.selected);
    this.refreshBtn.disabled = this.loading;
    this.controlsBar.hidden = this.entries.length === 0;
    for (const { key, label } of filterLabels) {
      const btn = this.filterButtons.get(key);
      if (!btn) continue;
      const count = counts[key];
      const text = `${label} (${count})`;
      if (btn.lastElementChild?.textContent !== text) btn.lastElementChild!.textContent = text;
      btn.setAttribute('aria-pressed', String(this.filter === key));
      btn.toggleClass('is-active', this.filter === key);
    }

    this.list.hidden = this.inspector.hidden = !inspected;
    this.renderStatus(visible.length);

    this.list.empty();
    for (const entry of visible) {
      const title = answerNoteTitle(entry.result, entry.prompt);
      const state = answerState(entry.result);
      const button = action(this.list, entry.prompt?.question || title, () => {
        this.handlers.stopReading();
        this.inspect(entry.id);
      });
      button.addClass('reka-answer-item');
      button.dataset.attempt = entry.id;
      button.dataset.answerState = state;
      if (entry.id === inspected?.id) button.setAttribute('aria-current', 'true');

      const meta = button.createSpan({ cls: 'reka-answer-item-meta' });
      if (entry.prompt?.question) meta.createSpan({ text: title });
      const statusText = entry.result.completed ? feedbackTitle(entry.result) : answerStatus(entry.result);
      const badge = pill(meta, statusText);
      badge.addClass('reka-answer-item-status');
      if (entry.result.completed && typeof entry.result.coverage === 'number') {
        meta.createSpan({
          text: entry.result.coverage.toLocaleString(undefined, { style: 'percent', maximumFractionDigits: 0 }),
        });
      }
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
    const hasFilter = this.filter !== 'all' || !!this.query.trim();
    const signature = JSON.stringify([this.error, this.loading, this.retry, this.filter, hasFilter, this.entries.length, visible]);
    if (this.status.dataset.rendered === signature) return;
    this.status.dataset.rendered = signature;
    this.status.empty();

    if (this.error && this.entries.length) {
      const bar = this.status.createDiv({ cls: 'reka-inline-error reka-status-row', attr: { role: 'status' } });
      bar.createSpan({ text: this.error });
      if (this.retry) action(bar, 'Retry', this.handlers.reload, { subtle: true });
      if (visible > 0) return;
    }

    if (this.loading && !this.entries.length) {
      this.status.createEl('p', { cls: 'reka-stage-loader', text: 'Loading answers…', attr: { role: 'status' } });
    } else if (this.error && !this.entries.length) {
      this.status.createEl('h3', { text: 'Couldn’t load answers' });
      this.status.createEl('p', { cls: 'reka-help', text: this.error, attr: { role: 'status' } });
      action(this.status, 'Try again', this.handlers.reload, { primary: true, icon: 'refresh-cw' });
    } else if (!this.entries.length) {
      const mark = this.status.createSpan({ cls: 'reka-answer-empty-mark', attr: { 'aria-hidden': 'true' } });
      setIcon(mark, 'message-square-text');
      this.status.createEl('h3', { text: 'No answers yet' });
      this.status.createEl('p', { cls: 'reka-help', text: 'Your submitted spoken answers and grading reports will appear here.' });
      action(this.status, 'Go to practice', this.handlers.practice, { primary: true, icon: 'mic' });
    } else if (!visible) {
      const messages: Record<Filter, string> = {
        all: 'No answers match your search.',
        ready: 'No answers have completed feedback yet.',
        pending: 'No answers are currently transcribing or grading.',
        attention: 'No answers need attention right now.',
      };
      this.status.createEl('p', { cls: 'reka-help', text: this.query.trim() ? 'No answers match your search and filter.' : messages[this.filter] });
      if (hasFilter) {
        action(this.status, 'Clear filters', () => {
          this.filter = 'all';
          this.query = '';
          this.searchInput.value = '';
          this.render();
        }, { subtle: true });
      }
    }
  }
}
