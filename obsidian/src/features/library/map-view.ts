import { TFile } from 'obsidian';
import type RekaPlugin from '../../main';
import { RemoteNote } from '../../api/models';
import { action, pageHeading } from '../ui';
import { conceptState, LearningConcept, LearningReport, readConcepts, readLearningReport } from './map-data';

const states = { revisit: 'Needs another look', due: 'Review due', new: 'New to practice', reviewed: 'Reviewed' };
const order = { revisit: 0, due: 1, new: 2, reviewed: 3 };

type NoteFocus = { path: string; conceptId?: string };

export class LearningStatus {
  private focus?: NoteFocus;
  private notes?: RemoteNote[];
  private concepts?: LearningConcept[];
  private report?: LearningReport;
  private loading = false;
  private stale = true;
  private generation = 0;
  private unavailable: string[] = [];

  constructor(private root: HTMLElement, private plugin: RekaPlugin, private actions: {
    chat: (conceptId: string, title: string) => void;
    startPractice: () => void;
    practice: (noteId: string, title: string) => void;
    openNote: (path: string) => void;
    showNote: (path: string, conceptId: string) => void;
    syncStatus: () => void;
  }) {}

  reset(): void {
    this.generation++;
    this.focus = undefined;
    this.notes = this.concepts = this.report = undefined;
    this.loading = false;
    this.stale = true;
    this.unavailable = [];
    this.root.empty();
  }

  invalidate(): void {
    this.stale = true;
    if (!this.root.hidden) void this.refresh();
  }

  show(focus?: NoteFocus): void {
    this.focus = focus;
    this.render();
    if (this.stale) void this.refresh();
  }

  private async refresh(): Promise<void> {
    const binding = this.plugin.connection;
    if (!binding || this.loading) return;
    const generation = this.generation;
    this.loading = true;
    this.stale = false;
    this.render();
    const [notes, concepts, report] = await Promise.allSettled([
      this.plugin.api.notes(binding.vaultId),
      readConcepts(this.plugin.api, binding.vaultId),
      readLearningReport(this.plugin.api, binding.vaultId),
    ]);
    if (generation !== this.generation || binding !== this.plugin.connection) return;
    this.loading = false;
    this.unavailable = [];
    if (notes.status === 'fulfilled') this.notes = notes.value;
    else this.unavailable.push('sync status');
    if (concepts.status === 'fulfilled') this.concepts = concepts.value;
    else this.unavailable.push('concept schedules');
    if (report.status === 'fulfilled') this.report = report.value;
    else this.unavailable.push('review report');
    if (!this.root.hidden && this.stale) void this.refresh();
    else this.render();
  }

  private render(): void {
    const binding = this.plugin.connection;
    if (!binding || this.root.hidden) return;
    const active = this.root.ownerDocument.activeElement;
    const focusKey = active instanceof HTMLElement && this.root.contains(active) ? active.dataset.rekaFocus : undefined;
    const detail = this.root.querySelector<HTMLElement>('.reka-map-detail');
    const opened = detail && detail.dataset.notePath === this.focus?.path
      ? new Set(Array.from(detail.querySelectorAll<HTMLDetailsElement>('.reka-map-topic[open]'), topic => topic.dataset.concept))
      : new Set<string | undefined>();
    const moves = new Map(binding.renames.map(rename => [rename.noteId, rename.to]));
    const paths = new Map((this.notes ?? []).map(note => [note.id, moves.get(note.id) ?? note.path]));
    this.root.empty();

    const noteTitle = this.focus?.path.split('/').at(-1)?.replace(/\.md$/i, '');
    const header = pageHeading(this.root, noteTitle || 'Learning progress',
      this.focus ? 'graduation-cap' : 'chart-no-axes-column');
    const title = header.querySelector('h2');
    title?.setAttribute('tabindex', '-1');
    if (title) title.dataset.rekaFocus = 'learning-heading';
    action(header, 'Refresh', () => { void this.refresh(); }, { icon: 'refresh-cw', focus: 'refresh', disabled: this.loading });
    if (this.loading || this.unavailable.length) {
      this.root.createEl('p', { cls: 'reka-help reka-map-status', attr: { role: 'status' }, text: this.loading
        ? 'Updating learning data…'
        : `Couldn’t refresh ${this.unavailable.join(', ')}.` });
    }

    if (this.focus) {
      const { path } = this.focus;
      const file = this.plugin.app.vault.getAbstractFileByPath(path);
      if (file instanceof TFile) {
        const note = this.notes?.find(row => paths.get(row.id) === path);
        this.renderNote(file, note, (this.concepts ?? []).filter(concept => concept.noteId === note?.id), opened);
      } else {
        this.root.createEl('p', { cls: 'reka-help', text: 'This note is missing from the local vault.' });
        action(this.root, 'Sync and preparation', this.actions.syncStatus, { focus: 'sync-status' });
      }
    } else {
      const localPaths = new Map([...paths].filter(([, path]) => this.plugin.app.vault.getAbstractFileByPath(path) instanceof TFile));
      this.renderReport(this.concepts ?? [], localPaths);
    }

    if (focusKey) {
      Array.from(this.root.querySelectorAll<HTMLElement>('[data-reka-focus]:not(:disabled)'))
        .find(element => element.dataset.rekaFocus === focusKey)?.focus({ preventScroll: true });
    }
  }

  private renderNote(file: TFile, note: RemoteNote | undefined, topics: LearningConcept[], opened: Set<string | undefined>): void {
    const parent = this.root.createEl('section', { cls: 'reka-map-detail' });
    parent.dataset.notePath = file.path;
    if (file.parent && !file.parent.isRoot()) parent.createEl('p', { cls: 'reka-help', text: file.parent.path });
    const controls = parent.createDiv({ cls: 'reka-actions reka-map-note-actions' });
    const enrolled = note?.lifecycle === 'active' && note.enrolled;
    if (enrolled && note.extractionState === 'done') {
      action(controls, 'Practice this note', () => this.actions.practice(note.id, file.basename), { primary: true, icon: 'mic', focus: 'practice-note' });
    }
    action(controls, 'Open source note', () => this.actions.openNote(file.path), { icon: 'file-text', focus: 'open-note' });
    if (this.notes && (!note || note.extractionState === 'pending' || note.extractionState === 'failed')) {
      action(controls, 'Sync and preparation', this.actions.syncStatus, { focus: 'sync-status' });
    }

    if (!this.notes || !note || !enrolled || note.extractionState !== 'done' || !topics.length) {
      let message = 'Reka has no reviewable concepts for this note yet.';
      if (!this.notes) message = this.loading ? 'Checking note status…' : 'Sync status is unavailable.';
      else if (!note) message = 'This note has not synced to Reka yet.';
      else if (!enrolled) message = 'Practice is turned off for this note.';
      else if (note.extractionState === 'pending') message = 'Reka is preparing concepts from this note.';
      else if (note.extractionState === 'skipped') message = 'Reka skipped preparation for this note.';
      else if (note.extractionState === 'failed') message = 'Preparation failed. You can retry it in Sync and preparation.';
      else if (!this.concepts) message = this.loading ? 'Loading concepts…' : 'Concept schedules are unavailable.';
      parent.createEl('p', { cls: 'reka-help', text: message });
    }
    if (note?.lifecycle !== 'active') return;

    const now = Date.now();
    topics.sort((a, b) => order[conceptState(a, now)] - order[conceptState(b, now)] || a.title.localeCompare(b.title));
    for (const concept of topics) {
      const row = parent.createEl('details', { cls: 'reka-map-topic' });
      const state = conceptState(concept, now);
      const highlighted = concept.id === this.focus?.conceptId;
      row.dataset.concept = concept.id;
      row.dataset.state = state;
      row.dataset.focused = String(highlighted);
      row.open = highlighted || opened.has(concept.id);
      const summary = row.createEl('summary');
      summary.dataset.rekaFocus = `concept-${concept.id}`;
      summary.createSpan({ text: concept.title });
      if (enrolled) summary.createSpan({ cls: 'reka-map-topic-status', text: states[state] });
      if (concept.statement) row.createEl('p', { text: concept.statement });
      if (concept.anchors.length) {
        const evidence = row.createEl('details');
        evidence.createEl('summary', { text: 'Source excerpts' });
        for (const quote of concept.anchors) evidence.createEl('blockquote', { text: quote });
      }
      action(row, 'Ask a follow-up', () => this.actions.chat(concept.id, concept.title),
        { icon: 'message-square', focus: `chat-${concept.id}` });
      if (enrolled && state === 'reviewed' && concept.dueAt > now) {
        const due = new Date(concept.dueAt).toLocaleDateString(undefined, { dateStyle: 'medium' });
        row.createEl('p', { cls: 'reka-help', text: `Next review ${due}` });
      }
    }
  }

  private renderReport(concepts: LearningConcept[], paths: Map<string, string>): void {
    const report = this.report;
    const panel = this.root.createEl('section', { cls: 'reka-learning-report', attr: { 'aria-label': 'Learning report' } });
    const enrolled = new Map((this.notes ?? []).filter(note => note.lifecycle === 'active' && note.enrolled).map(note => [note.id, note]));
    if (this.notes && this.concepts) {
      const now = Date.now();
      const due = concepts.filter(concept => enrolled.has(concept.noteId) && concept.reviews > 0 && concept.dueAt > 0 && concept.dueAt <= now)
        .sort((a, b) => a.dueAt - b.dueAt);
      const next = panel.createEl('section', { cls: 'reka-report-outlook' });
      next.createEl('h3', { text: 'Due now' });
      next.createEl('p', { cls: 'reka-help', text: due.length
        ? `${due.length} ${due.length === 1 ? 'concept is' : 'concepts are'} due for review.`
        : 'No previously reviewed concepts are due right now.' });
      if (due.length) {
        action(next, 'Start practice', this.actions.startPractice, { primary: true, icon: 'mic', focus: 'review-due' });
        const items = next.createEl('ul', { cls: 'reka-progress-topics' });
        for (const concept of due.slice(0, 5)) {
          const row = items.createEl('li');
          const path = paths.get(concept.noteId);
          if (path) action(row, concept.title, () => this.actions.showNote(path, concept.id),
            { icon: 'arrow-right', focus: `due-${concept.id}` });
          else row.createEl('span', { text: concept.title });
          row.createEl('p', { cls: 'reka-help', text: enrolled.get(concept.noteId)!.path });
        }
      }
    }
    if (!report) {
      const empty = panel.createEl('section', { cls: 'reka-report-outlook' });
      empty.createEl('h3', { text: 'Review outlook' });
      empty.createEl('p', { cls: 'reka-help', text: this.loading ? 'Finding your review activity…' : 'The review report is unavailable. Use Refresh to try again.' });
      return;
    }
    const conceptsById = new Map(concepts.map(concept => [concept.id, concept]));
    if (report.revisit.length) {
      const revisit = panel.createEl('section', { cls: 'reka-report-revisit' });
      revisit.createEl('h3', { text: 'Worth revisiting' });
      if (report.misconceptions) revisit.createEl('p', { cls: 'reka-help', text: `${report.misconceptions} ${report.misconceptions === 1 ? 'concept has' : 'concepts have'} a flagged misconception.` });
      const items = revisit.createEl('ul');
      for (const entry of report.revisit) {
        const concept = conceptsById.get(entry.id);
        const path = concept ? paths.get(concept.noteId) : undefined;
        const row = items.createEl('li');
        const label = entry.title || concept?.title || 'Review concept';
        if (path) action(row, label, () => this.actions.showNote(path, entry.id), { icon: 'arrow-right', focus: `revisit-${entry.id}` });
        else row.createSpan({ cls: 'reka-report-topic', text: label });
        const history = entry.lapses ? `${entry.lapses} ${entry.lapses === 1 ? 'lapse' : 'lapses'}` : 'Needs another look';
        row.createEl('p', { cls: 'reka-help', text: [entry.noteTitle, history].filter(Boolean).join(' · ') });
      }
    }
    const outlook = panel.createEl('section', { cls: 'reka-report-outlook' });
    outlook.createEl('h3', { text: 'Review activity' });
    const { forecast } = report;
    const stats = outlook.createDiv({ cls: 'reka-report-stats' });
    this.stat(stats, report.totalReviews, 'reviews completed');
    if (report.reviewsToday !== undefined) this.stat(stats, report.reviewsToday, 'reviews today');
    if (report.streakDays !== undefined) this.stat(stats, report.streakDays, 'day streak');
    if (report.totalReviews && report.retention !== undefined) {
      this.stat(stats, report.retention.toLocaleString(undefined, { style: 'percent', maximumFractionDigits: 0 }), 'reviews passed');
    }
    if (report.totalReviews && report.stability) {
      const stability = outlook.createEl('details', { cls: 'reka-progress-stability' });
      stability.createEl('summary', { text: 'Recall stability' });
      const measures = stability.createDiv({ cls: 'reka-report-stats' });
      this.stat(measures, report.stability.averageDays.toLocaleString(undefined, { maximumFractionDigits: 1 }), 'average days');
      this.stat(measures, report.stability.volatile, 'under 3 days');
      this.stat(measures, report.stability.consolidating, '3 to 30 days');
      this.stat(measures, report.stability.crystallized, 'over 30 days');
    }
    if (!forecast.length) return;
    outlook.createEl('h3', { text: 'Seven-day review outlook' });
    const scheduled = forecast.reduce((sum, day) => sum + day.due, 0);
    outlook.createEl('p', { cls: 'reka-help', text: `${scheduled} ${scheduled === 1 ? 'review' : 'reviews'} scheduled.` });
    const max = Math.max(1, ...forecast.map(day => day.due));
    const days = outlook.createEl('ul', { cls: 'reka-report-forecast', attr: { 'aria-label': 'Scheduled reviews by UTC date' } });
    const formatter = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', timeZone: 'UTC' });
    for (const day of forecast) {
      const date = formatter.format(new Date(day.date));
      const row = days.createEl('li');
      row.setAttribute('aria-label', `${date}, ${day.due} scheduled`);
      row.createSpan({ cls: 'reka-forecast-count', text: String(day.due) });
      const track = row.createSpan({ cls: 'reka-forecast-track', attr: { 'aria-hidden': 'true' } });
      track.createSpan().style.setProperty('--reka-bar-height', `${day.due / max * 100}%`);
      row.createSpan({ cls: 'reka-forecast-date', text: date });
    }
    outlook.createEl('p', { cls: 'reka-help', text: 'Schedule by UTC date. Earlier overdue reviews are outside this outlook.' });
  }

  private stat(parent: HTMLElement, value: number | string, label: string): void {
    const stat = parent.createEl('p', { cls: 'reka-help' });
    stat.createEl('strong', { text: String(value) });
    stat.createSpan({ text: label });
  }
}
