import notebook from '../../assets/practice-notebook.webp';
import { setIcon } from 'obsidian';
import { action, iconLabel } from '../ui';

export interface PracticeSummary { available: number; reviewed: number; nextDue: number }

export function renderOverview(parent: HTMLElement, state: {
  summary?: PracticeSummary; question?: string; hasQuestion: boolean; hasRecording: boolean;
  working: boolean; error?: string; librarySummary?: string; answersSummary?: string;
  start: () => void; progress: () => void; library: () => void; answers: () => void; syncStatus: () => void;
}): void {
  const overview = parent.createEl('section', { cls: 'reka-overview' });
  const date = new Date();
  const heading = overview.createEl('header', { cls: 'reka-deck-heading' });
  heading.createEl('time', { cls: 'reka-kicker', text: date.toLocaleDateString(undefined, { weekday: 'long', month: 'long', day: 'numeric' }) });
  heading.createEl('h2', { cls: 'reka-page-title', text: 'Daily practice', attr: { tabindex: '-1', 'data-reka-focus': 'page-heading' } });

  const { summary } = state;
  const empty = !state.hasQuestion && summary?.available === 0;
  const later = new Date(summary?.nextDue ?? 0);
  const scheduled = later.getTime() > date.getTime();
  const caughtUp = empty && (scheduled || !!summary?.reviewed);
  const hero = overview.createDiv({ cls: 'reka-deck-card' });
  hero.createEl('img', { cls: 'reka-notebook', attr: { src: notebook, alt: '', decoding: 'async' } });
  const copy = hero.createDiv({ cls: 'reka-deck-copy' });
  if (state.hasQuestion) iconLabel(copy, 'In progress', 'bookmark');
  let title = 'Ready to practice?';
  let detail = 'Answer a question aloud and get feedback from your notes.';
  if (state.hasQuestion) {
    title = 'Pick up where you left off.';
    detail = state.hasRecording ? 'Your recording is ready to submit.' : state.question || 'Your last question is still open.';
  } else if (caughtUp) {
    title = 'You’re caught up.';
    detail = scheduled ? `Your next review is ${later.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })}.` : 'You’ve finished the questions available today.';
  } else if (empty) {
    title = 'Your first questions';
    detail = 'Check sync and preparation to see when your questions will be ready.';
  } else if (summary) {
    title = `${summary.available} ${summary.available === 1 ? 'question' : 'questions'} ready.`;
  }
  copy.createEl('h3', { text: title });
  copy.createEl('p', { text: detail });
  const label = state.hasQuestion ? 'Resume practice' : caughtUp ? 'View progress' : empty ? 'Sync and preparation' : 'Start practice';
  action(copy, label, caughtUp ? state.progress : empty ? state.syncStatus : state.start, {
    primary: true, icon: 'arrow-right', focus: 'overview-start', disabled: state.working,
  });
  if (state.error) overview.createEl('p', { cls: 'reka-inline-error', text: state.error, attr: { role: 'status' } });

  const section = overview.createEl('section', { cls: 'reka-deck-list' });
  section.createEl('h3', { cls: 'reka-explore-heading', text: 'Explore' });
  const list = section.createEl('ul', { cls: 'reka-entry-list' });
  const destinations = [
    { label: 'Library', icon: 'book-open', detail: state.librarySummary || 'Browse notes and check their preparation status', open: state.library },
    { label: 'Answers', icon: 'message-square', detail: state.answersSummary || 'See your submitted answers and feedback', open: state.answers },
    { label: 'Progress', icon: 'chart-no-axes-column', detail: summary?.reviewed
      ? `${summary.reviewed} ${summary.reviewed === 1 ? 'review' : 'reviews'} completed today`
      : 'See your review activity and what’s coming up', open: state.progress },
  ];
  for (const { label, icon, detail, open } of destinations) {
    const row = action(list.createEl('li'), label, open, { icon, focus: `home-${label.toLowerCase()}` });
    row.addClass('reka-entry', 'reka-destination');
    row.children[1]!.createEl('small', { text: detail });
    setIcon(row.createSpan({ cls: 'reka-destination-arrow', attr: { 'aria-hidden': 'true' } }), 'chevron-right');
  }
}
