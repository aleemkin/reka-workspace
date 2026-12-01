import { TFile, WorkspaceLeaf } from 'obsidian';
import type RekaPlugin from '../../main';
import { RekaTabView } from '../base-view';
import { action, pageHeading } from '../ui';
import { PROGRESS_VIEW, type RekaViewType } from '../workspace';

export class ProgressView extends RekaTabView {
  constructor(leaf: WorkspaceLeaf, plugin: RekaPlugin) {
    super(leaf, plugin);
  }

  getViewType(): RekaViewType {
    return PROGRESS_VIEW;
  }

  getIcon(): string {
    return 'chart-no-axes-column';
  }

  getDisplayText(): string {
    return 'Progress';
  }

  protected override onMounted(): void {
    if (this.plugin.connection) void this.plugin.store.refreshLearning();
  }

  protected renderContent(pane: HTMLElement): void {
    this.replacePreservingFocus(pane, () => {
      const store = this.plugin.store;
      const header = pageHeading(pane, 'Learning progress', 'chart-no-axes-column', this.plugin.connection?.localName);
      action(header, 'Refresh', () => { void store.refreshLearning(true); }, {
        icon: 'refresh-cw', focus: 'refresh', disabled: store.learningLoading,
      });

      if (store.learningLoading || store.learningUnavailable.length) {
        pane.createEl('p', {
          cls: 'reka-help reka-map-status',
          attr: { role: 'status' },
          text: store.learningLoading
            ? 'Updating learning data…'
            : `Couldn’t refresh ${store.learningUnavailable.join(', ')}.`,
        });
      }

      const paths = store.resolvedNotePaths();
      const localPaths = new Map([...paths].filter(([, path]) => this.plugin.app.vault.getAbstractFileByPath(path) instanceof TFile));
      const concepts = store.concepts ?? [];
      const enrolled = new Map((store.notes ?? []).filter(note => note.lifecycle === 'active' && note.enrolled).map(note => [note.id, note]));

      const panel = pane.createEl('section', { cls: 'reka-learning-report', attr: { 'aria-label': 'Learning report' } });
      const report = store.report;

      // Top review activity stats
      if (report) {
        const activity = panel.createEl('section', { cls: 'reka-report-outlook' });
        activity.createEl('h3', { text: 'Review activity' });
        const stats = activity.createDiv({ cls: 'reka-report-stats' });
        this.stat(stats, report.totalReviews, 'reviews completed');
        if (report.reviewsToday !== undefined) this.stat(stats, report.reviewsToday, 'reviews today');
        if (report.streakDays !== undefined) this.stat(stats, report.streakDays, 'day streak');
        if (report.totalReviews && report.retention !== undefined) {
          this.stat(stats, report.retention.toLocaleString(undefined, { style: 'percent', maximumFractionDigits: 0 }), 'reviews passed');
        }
        if (report.totalReviews && report.stability) {
          const { averageDays, volatile, consolidating, crystallized } = report.stability;
          const total = volatile + consolidating + crystallized;
          const stability = activity.createDiv({ cls: 'reka-stability-block' });
          const stabHead = stability.createDiv({ cls: 'reka-section-heading' });
          stabHead.createEl('h4', { text: 'Recall stability' });
          stabHead.createSpan({
            cls: 'reka-help',
            text: `${averageDays.toLocaleString(undefined, { maximumFractionDigits: 1 })} days average`,
          });
          if (total > 0) {
            const bar = stability.createDiv({ cls: 'reka-stability-bar', attr: { 'aria-hidden': 'true' } });
            if (volatile > 0) bar.createSpan({ cls: 'reka-stab-volatile' }).style.width = `${(volatile / total) * 100}%`;
            if (consolidating > 0) bar.createSpan({ cls: 'reka-stab-consolidating' }).style.width = `${(consolidating / total) * 100}%`;
            if (crystallized > 0) bar.createSpan({ cls: 'reka-stab-crystallized' }).style.width = `${(crystallized / total) * 100}%`;
          }
          const legend = stability.createDiv({ cls: 'reka-stability-legend' });
          this.legendItem(legend, 'reka-stab-volatile', `${volatile} under 3 days`);
          this.legendItem(legend, 'reka-stab-consolidating', `${consolidating} · 3–30 days`);
          this.legendItem(legend, 'reka-stab-crystallized', `${crystallized} over 30 days`);
        }
      }

      // Actionable queues side-by-side on wide screens
      const queuesGrid = panel.createDiv({ cls: 'reka-progress-queues' });
      if (store.notes && store.concepts) {
        const now = Date.now();
        const due = concepts
          .filter(concept => enrolled.has(concept.noteId) && concept.reviews > 0 && concept.dueAt > 0 && concept.dueAt <= now)
          .sort((a, b) => a.dueAt - b.dueAt);

        const next = queuesGrid.createEl('section', { cls: 'reka-report-outlook' });
        next.createEl('h3', { text: 'Due now' });
        next.createEl('p', {
          cls: 'reka-help',
          text: due.length
            ? `${due.length} ${due.length === 1 ? 'concept is' : 'concepts are'} due for review.`
            : 'No previously reviewed concepts are due right now.',
        });
        if (due.length) {
          action(next, 'Start practice', () => { void this.plugin.openPracticeTab(); }, {
            primary: true, icon: 'mic', focus: 'review-due',
          });
          const items = next.createEl('ul', { cls: 'reka-progress-topics' });
          for (const concept of due.slice(0, 8)) {
            const row = items.createEl('li');
            const path = localPaths.get(concept.noteId);
            action(row, concept.title, () => {
              void this.plugin.openConceptTab(concept.id, path, concept.title);
            }, { icon: 'arrow-up-right', subtle: true, focus: `due-${concept.id}` });
            const notePath = enrolled.get(concept.noteId)?.path ?? path;
            if (notePath) row.createEl('p', { cls: 'reka-help', text: notePath });
          }
        }
      }

      if (!report) {
        const empty = queuesGrid.createEl('section', { cls: 'reka-report-outlook' });
        empty.createEl('h3', { text: 'Review outlook' });
        empty.createEl('p', {
          cls: 'reka-help',
          text: store.learningLoading ? 'Finding your review activity…' : 'The review report is unavailable. Use Refresh to try again.',
        });
        return;
      }

      const conceptsById = new Map(concepts.map(concept => [concept.id, concept]));
      if (report.revisit.length) {
        const revisit = queuesGrid.createEl('section', { cls: 'reka-report-revisit' });
        revisit.createEl('h3', { text: 'Worth revisiting' });
        if (report.misconceptions) {
          revisit.createEl('p', {
            cls: 'reka-help',
            text: `${report.misconceptions} ${report.misconceptions === 1 ? 'concept has' : 'concepts have'} a flagged misconception.`,
          });
        }
        const items = revisit.createEl('ul');
        for (const entry of report.revisit) {
          const concept = conceptsById.get(entry.id);
          const path = concept ? localPaths.get(concept.noteId) : undefined;
          const row = items.createEl('li');
          const label = entry.title || concept?.title || 'Review concept';
          if (concept || path) {
            action(row, label, () => {
              void this.plugin.openConceptTab(entry.id, path, label);
            }, { icon: 'arrow-up-right', subtle: true, focus: `revisit-${entry.id}` });
          } else {
            row.createSpan({ cls: 'reka-report-topic', text: label });
          }
          const history = entry.lapses ? `${entry.lapses} ${entry.lapses === 1 ? 'lapse' : 'lapses'}` : 'Needs another look';
          row.createEl('p', { cls: 'reka-help', text: [entry.noteTitle, history].filter(Boolean).join(' · ') });
        }
      }

      if (report.forecast.length) {
        const outlook = panel.createEl('section', { cls: 'reka-report-outlook' });
        outlook.createEl('h3', { text: 'Seven-day review outlook' });
        const scheduled = report.forecast.reduce((sum, day) => sum + day.due, 0);
        outlook.createEl('p', { cls: 'reka-help', text: `${scheduled} ${scheduled === 1 ? 'review' : 'reviews'} scheduled.` });
        const max = Math.max(1, ...report.forecast.map(day => day.due));
        const days = outlook.createEl('ul', { cls: 'reka-report-forecast', attr: { 'aria-label': 'Scheduled reviews by UTC date' } });
        const formatter = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', timeZone: 'UTC' });
        for (const day of report.forecast) {
          const date = formatter.format(new Date(day.date));
          const row = days.createEl('li');
          row.setAttribute('aria-label', `${date}, ${day.due} scheduled`);
          row.createSpan({ cls: 'reka-forecast-count', text: String(day.due) });
          const track = row.createSpan({ cls: 'reka-forecast-track', attr: { 'aria-hidden': 'true' } });
          track.createSpan().style.setProperty('--reka-bar-height', `${(day.due / max) * 100}%`);
          row.createSpan({ cls: 'reka-forecast-date', text: date });
        }
        outlook.createEl('p', { cls: 'reka-help', text: 'Schedule by UTC date. Earlier overdue reviews are outside this outlook.' });
      }
    });
  }

  private stat(parent: HTMLElement, value: number | string, label: string): void {
    const stat = parent.createEl('p', { cls: 'reka-help' });
    stat.createEl('strong', { text: String(value) });
    stat.createSpan({ text: label });
  }

  private legendItem(parent: HTMLElement, swatchClass: string, label: string): void {
    const item = parent.createSpan({ cls: 'reka-stability-legend-item' });
    item.createSpan({ cls: `reka-stability-dot ${swatchClass}`, attr: { 'aria-hidden': 'true' } });
    item.createSpan({ text: label });
  }
}
