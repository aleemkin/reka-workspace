import { TFile, WorkspaceLeaf } from 'obsidian';
import type RekaPlugin from '../../main';
import { RekaTabView } from '../base-view';
import { conceptState, type LearningConcept } from '../library/map-data';
import { action, pageHeading } from '../ui';
import { PROGRESS_VIEW, type RekaViewType } from '../workspace';

export class ProgressView extends RekaTabView {
  private showAllDue = false;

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
        icon: 'refresh-cw', subtle: true, focus: 'refresh', disabled: store.learningLoading,
      });

      const hasAnyData = !!store.notes || !!store.concepts || !!store.report;
      if (store.learningLoading && !hasAnyData) {
        const loading = pane.createEl('section', { cls: 'reka-centered' });
        loading.createEl('p', { cls: 'reka-stage-loader', text: 'Loading learning progress…', attr: { role: 'status' } });
        return;
      }

      if (!hasAnyData && store.learningUnavailable.length) {
        const failed = pane.createEl('section', { cls: 'reka-centered' });
        failed.createEl('h2', { text: 'Couldn’t load learning progress' });
        failed.createEl('p', {
          cls: 'reka-help',
          text: `Unavailable: ${store.learningUnavailable.join(', ')}.`,
          attr: { role: 'status' },
        });
        action(failed, 'Try again', () => { void store.refreshLearning(true); }, {
          primary: true, icon: 'refresh-cw', focus: 'retry-learning',
        });
        return;
      }

      if (store.learningLoading || store.learningUnavailable.length) {
        const banner = pane.createDiv({
          cls: store.learningUnavailable.length ? 'reka-inline-error reka-status-row' : 'reka-help reka-map-status',
          attr: { role: 'status' },
        });
        banner.createSpan({
          text: store.learningLoading
            ? 'Updating learning data…'
            : `Couldn’t refresh ${store.learningUnavailable.join(', ')}.`,
        });
        if (!store.learningLoading && store.learningUnavailable.length) {
          action(banner, 'Retry', () => { void store.refreshLearning(true); }, { subtle: true });
        }
      }

      const paths = store.resolvedNotePaths();
      const localPaths = new Map([...paths].filter(([, path]) => this.plugin.app.vault.getAbstractFileByPath(path) instanceof TFile));
      const allNotes = store.notes ?? [];
      const activeNotes = allNotes.filter(note => note.lifecycle === 'active' && note.enrolled);
      const enrolled = new Map(activeNotes.map(note => [note.id, note]));
      const readyNotes = activeNotes.filter(note => note.extractionState === 'done');
      const preparingNotes = activeNotes.filter(note => note.extractionState === 'pending');
      const failedNotes = activeNotes.filter(note => note.extractionState === 'failed');

      const concepts = store.concepts ?? [];
      const activeConcepts = store.notes
        ? concepts.filter(concept => enrolled.has(concept.noteId))
        : concepts;

      // Empty / onboarding states when notes have been loaded
      if (store.notes && !activeNotes.length && !store.report?.totalReviews) {
        const empty = pane.createEl('section', { cls: 'reka-centered' });
        empty.createEl('h2', { text: 'Start with a note' });
        empty.createEl('p', {
          cls: 'reka-help',
          text: 'Add Markdown notes to your vault and sync them to extract concepts and track recall progress.',
        });
        const controls = empty.createDiv({ cls: 'reka-actions' });
        action(controls, this.plugin.busy ? 'Syncing…' : 'Sync now', () => this.plugin.syncNow(), {
          primary: true, icon: 'refresh-cw', disabled: this.plugin.busy,
        });
        action(controls, 'Sync and preparation', () => { void this.plugin.openSyncTab(); }, { icon: 'folder' });
        return;
      }

      if (store.notes && !activeConcepts.length && preparingNotes.length > 0 && !store.report?.totalReviews) {
        const prep = pane.createEl('section', { cls: 'reka-centered' });
        prep.createEl('h2', { text: 'Preparing your concepts' });
        prep.createEl('p', {
          cls: 'reka-help',
          text: `Reka is processing ${preparingNotes.length} ${preparingNotes.length === 1 ? 'note' : 'notes'}. Refresh in a moment to view concepts and review schedules.`,
        });
        const controls = prep.createDiv({ cls: 'reka-actions' });
        action(controls, 'Refresh', () => { void store.refreshLearning(true); }, {
          primary: true, icon: 'refresh-cw', disabled: store.learningLoading,
        });
        action(controls, 'Sync and preparation', () => { void this.plugin.openSyncTab(); });
        return;
      }

      if (failedNotes.length) {
        const warn = pane.createDiv({ cls: 'reka-callout-card reka-callout-warn reka-status-row' });
        warn.createSpan({
          text: `${failedNotes.length} ${failedNotes.length === 1 ? 'note needs' : 'notes need'} attention in preparation.`,
        });
        action(warn, 'Open Sync & preparation', () => { void this.plugin.openSyncTab(); }, { subtle: true });
      }

      const panel = pane.createEl('section', { cls: 'reka-learning-report', attr: { 'aria-label': 'Learning report' } });
      const now = Date.now();

      // 1. Concept Mastery Breakdown
      if (store.concepts && activeConcepts.length > 0) {
        this.renderMasteryBreakdown(panel, activeConcepts, readyNotes.length, now);
      }

      // 2. Actionable Queues (Due / Ready / Upcoming + Worth Revisiting)
      const queuesGrid = panel.createDiv({ cls: 'reka-progress-queues' });
      if (store.concepts) {
        this.renderQueueCard(queuesGrid, activeConcepts, enrolled, localPaths, now, store.report?.totalReviews ?? 0);
      }

      const report = store.report;
      const revisitItems = report?.revisit.length
        ? report.revisit
        : activeConcepts
          .filter(c => c.revisit)
          .sort((a, b) => b.lapses - a.lapses || a.title.localeCompare(b.title))
          .slice(0, 5)
          .map(c => ({ id: c.id, title: c.title, noteTitle: c.noteTitle || enrolled.get(c.noteId)?.path || '', lapses: c.lapses }));

      if (revisitItems.length) {
        this.renderRevisitCard(queuesGrid, revisitItems, concepts, localPaths, report?.misconceptions);
      }

      // 3. Review Activity & Recall Stability
      if (report) {
        const activity = panel.createEl('section', { cls: 'reka-report-outlook' });
        activity.createEl('h3', { text: 'Review activity' });
        if (report.totalReviews === 0) {
          activity.createEl('p', {
            cls: 'reka-help',
            text: 'No reviews completed yet. Complete your first spoken recall session to build your streak and stability profile.',
          });
        } else {
          const stats = activity.createDiv({ cls: 'reka-report-stats' });
          this.stat(stats, report.totalReviews, 'reviews completed');
          if (report.reviewsToday !== undefined) this.stat(stats, report.reviewsToday, 'reviews today');
          if (report.streakDays !== undefined) this.stat(stats, report.streakDays, 'day streak');
          if (report.retention !== undefined) {
            this.stat(stats, report.retention.toLocaleString(undefined, { style: 'percent', maximumFractionDigits: 0 }), 'reviews passed');
          }
          if (report.stability) {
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
      } else if (!store.learningLoading) {
        const unavailable = panel.createEl('section', { cls: 'reka-report-outlook' });
        unavailable.createEl('h3', { text: 'Review activity' });
        unavailable.createEl('p', {
          cls: 'reka-help',
          text: 'The review report is unavailable right now. Use Refresh to try again.',
        });
      }

      // 4. Seven-day forecast
      if (report?.forecast.length) {
        const outlook = panel.createEl('section', { cls: 'reka-report-outlook' });
        outlook.createEl('h3', { text: 'Seven-day review outlook' });
        const scheduled = report.forecast.reduce((sum, day) => sum + day.due, 0);
        outlook.createEl('p', {
          cls: 'reka-help',
          text: scheduled
            ? `${scheduled} ${scheduled === 1 ? 'review' : 'reviews'} scheduled.`
            : 'No reviews scheduled in the next seven days.',
        });
        if (scheduled > 0) {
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
      }
    });
  }

  private renderMasteryBreakdown(
    panel: HTMLElement,
    concepts: LearningConcept[],
    readyNoteCount: number,
    now: number,
  ): void {
    let mastered = 0, reviewed = 0, due = 0, revisit = 0, fresh = 0;
    for (const concept of concepts) {
      const state = conceptState(concept, now);
      if (state === 'revisit') revisit++;
      else if (state === 'due') due++;
      else if (state === 'new') fresh++;
      else if (concept.mastered) mastered++;
      else reviewed++;
    }

    const card = panel.createEl('section', { cls: 'reka-report-outlook' });
    const head = card.createDiv({ cls: 'reka-section-heading' });
    head.createEl('h3', { text: 'Concept mastery' });
    head.createSpan({
      cls: 'reka-help',
      text: readyNoteCount
        ? `${concepts.length} ${concepts.length === 1 ? 'concept' : 'concepts'} across ${readyNoteCount} ${readyNoteCount === 1 ? 'note' : 'notes'}`
        : `${concepts.length} ${concepts.length === 1 ? 'concept' : 'concepts'}`,
    });

    const total = concepts.length;
    if (total > 0) {
      const bar = card.createDiv({ cls: 'reka-stability-bar reka-mastery-bar', attr: { 'aria-hidden': 'true' } });
      if (mastered > 0) bar.createSpan({ cls: 'reka-mastery-mastered' }).style.width = `${(mastered / total) * 100}%`;
      if (reviewed > 0) bar.createSpan({ cls: 'reka-mastery-reviewed' }).style.width = `${(reviewed / total) * 100}%`;
      if (due > 0) bar.createSpan({ cls: 'reka-mastery-due' }).style.width = `${(due / total) * 100}%`;
      if (revisit > 0) bar.createSpan({ cls: 'reka-mastery-revisit' }).style.width = `${(revisit / total) * 100}%`;
      if (fresh > 0) bar.createSpan({ cls: 'reka-mastery-new' }).style.width = `${(fresh / total) * 100}%`;
    }

    const legend = card.createDiv({ cls: 'reka-stability-legend' });
    if (mastered) this.legendItem(legend, 'reka-mastery-mastered', `${mastered} mastered`);
    if (reviewed) this.legendItem(legend, 'reka-mastery-reviewed', `${reviewed} reviewed`);
    if (due) this.legendItem(legend, 'reka-mastery-due', `${due} due`);
    if (revisit) this.legendItem(legend, 'reka-mastery-revisit', `${revisit} revisit`);
    if (fresh) this.legendItem(legend, 'reka-mastery-new', `${fresh} new`);
  }

  private renderQueueCard(
    grid: HTMLElement,
    activeConcepts: LearningConcept[],
    enrolled: Map<string, { path: string }>,
    localPaths: Map<string, string>,
    now: number,
    totalReviews: number,
  ): void {
    const due = activeConcepts
      .filter(concept => concept.reviews > 0 && concept.dueAt > 0 && concept.dueAt <= now)
      .sort((a, b) => a.dueAt - b.dueAt);
    const fresh = activeConcepts
      .filter(concept => conceptState(concept, now) === 'new')
      .sort((a, b) => a.title.localeCompare(b.title));
    const upcoming = activeConcepts
      .filter(concept => concept.reviews > 0 && concept.dueAt > now)
      .sort((a, b) => a.dueAt - b.dueAt);

    const card = grid.createEl('section', { cls: 'reka-report-outlook' });
    if (due.length) {
      card.createEl('h3', { text: 'Due now' });
      card.createEl('p', {
        cls: 'reka-help',
        text: `${due.length} ${due.length === 1 ? 'concept is' : 'concepts are'} due for review.`,
      });
      action(card, 'Start practice', () => { void this.plugin.openPracticeTab(); }, {
        primary: true, icon: 'mic', focus: 'review-due',
      });
      const shown = this.showAllDue ? due : due.slice(0, 6);
      const items = card.createEl('ul', { cls: 'reka-progress-topics' });
      for (const concept of shown) {
        const row = items.createEl('li');
        const path = localPaths.get(concept.noteId);
        action(row, concept.title, () => {
          void this.plugin.openConceptTab(concept.id, path, concept.title);
        }, { icon: 'arrow-up-right', subtle: true, focus: `due-${concept.id}` });
        const notePath = enrolled.get(concept.noteId)?.path ?? path;
        if (notePath) row.createEl('p', { cls: 'reka-help', text: notePath });
      }
      if (due.length > 6) {
        action(card, this.showAllDue ? 'Show fewer' : `Show all ${due.length} due`, () => {
          this.showAllDue = !this.showAllDue;
          this.renderView();
        }, { subtle: true, focus: 'toggle-due' });
      }
      return;
    }

    if (fresh.length && totalReviews === 0) {
      card.createEl('h3', { text: 'Ready to practice' });
      card.createEl('p', {
        cls: 'reka-help',
        text: `${fresh.length} new ${fresh.length === 1 ? 'concept is' : 'concepts are'} ready for your first recall session.`,
      });
      action(card, 'Start practice', () => { void this.plugin.openPracticeTab(); }, {
        primary: true, icon: 'mic', focus: 'start-first-practice',
      });
      const items = card.createEl('ul', { cls: 'reka-progress-topics' });
      for (const concept of fresh.slice(0, 5)) {
        const row = items.createEl('li');
        const path = localPaths.get(concept.noteId);
        action(row, concept.title, () => {
          void this.plugin.openConceptTab(concept.id, path, concept.title);
        }, { icon: 'arrow-up-right', subtle: true, focus: `new-${concept.id}` });
        const notePath = enrolled.get(concept.noteId)?.path ?? path;
        if (notePath) row.createEl('p', { cls: 'reka-help', text: notePath });
      }
      return;
    }

    card.createEl('h3', { text: 'Due now' });
    const nextAt = upcoming[0]?.dueAt ?? this.plugin.store.summary?.nextDue ?? 0;
    const hasNext = nextAt > now;
    const parts = ['No previously reviewed concepts are due right now.'];
    if (hasNext) {
      parts.push(`Next scheduled review is ${new Date(nextAt).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })}.`);
    }
    if (fresh.length) {
      parts.push(`${fresh.length} new ${fresh.length === 1 ? 'concept is' : 'concepts are'} also available to practice.`);
    }
    card.createEl('p', { cls: 'reka-help', text: parts.join(' ') });
    if (fresh.length) {
      action(card, 'Practice new concepts', () => { void this.plugin.openPracticeTab(); }, {
        primary: true, icon: 'mic', focus: 'practice-new',
      });
    }
    if (upcoming.length) {
      const items = card.createEl('ul', { cls: 'reka-progress-topics' });
      for (const concept of upcoming.slice(0, 4)) {
        const row = items.createEl('li');
        const path = localPaths.get(concept.noteId);
        action(row, concept.title, () => {
          void this.plugin.openConceptTab(concept.id, path, concept.title);
        }, { icon: 'arrow-up-right', subtle: true, focus: `upcoming-${concept.id}` });
        const when = new Date(concept.dueAt).toLocaleDateString(undefined, { dateStyle: 'medium' });
        const notePath = enrolled.get(concept.noteId)?.path ?? path;
        row.createEl('p', { cls: 'reka-help', text: [notePath, `Due ${when}`].filter(Boolean).join(' · ') });
      }
    }
  }

  private renderRevisitCard(
    grid: HTMLElement,
    revisitItems: { id: string; title: string; noteTitle: string; lapses: number }[],
    concepts: LearningConcept[],
    localPaths: Map<string, string>,
    misconceptions?: number,
  ): void {
    const conceptsById = new Map(concepts.map(concept => [concept.id, concept]));
    const revisit = grid.createEl('section', { cls: 'reka-report-revisit' });
    revisit.createEl('h3', { text: 'Worth revisiting' });
    if (misconceptions) {
      revisit.createEl('p', {
        cls: 'reka-help',
        text: `${misconceptions} ${misconceptions === 1 ? 'concept has' : 'concepts have'} a flagged misconception.`,
      });
    }
    const items = revisit.createEl('ul');
    for (const entry of revisitItems) {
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
