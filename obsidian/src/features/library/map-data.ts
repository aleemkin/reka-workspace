import { object, RekaApi, text } from '../../api/client';

export interface LearningConcept {
  id: string;
  noteId: string;
  noteTitle: string;
  notePath: string;
  title: string;
  statement: string;
  kind: string;
  importance: string;
  position: number;
  keyTerms: string[];
  anchors: string[];
  missingPrerequisites: string[];
  mastered: boolean;
  dueAt: number;
  lastReviewedAt: number | null;
  reviews: number;
  lapses: number;
  stabilityDays: number;
  revisit: boolean;
  misconceptionClearStreak: number;
}

export interface LearningReport {
  totalReviews: number;
  retention?: number;
  reviewsToday?: number;
  streakDays?: number;
  misconceptions?: number;
  stability?: { averageDays: number; volatile: number; consolidating: number; crystallized: number };
  forecast: { date: string; due: number }[];
  revisit: { id: string; title: string; noteTitle: string; lapses: number }[];
}

export async function readConcepts(api: RekaApi, vaultId: string): Promise<LearningConcept[]> {
  const concepts: LearningConcept[] = [];
  const seen = new Set<string>();
  let cursor = '';
  do {
    const route = `vaults/${encodeURIComponent(vaultId)}/concepts?limit=200`;
    const page = await api.request('GET', cursor ? `${route}&cursor=${encodeURIComponent(cursor)}` : route);
    if (!Array.isArray(page.concepts)) throw new Error('Reka returned an incomplete concept list.');
    for (const value of page.concepts) {
      const row = object(value);
      const schedule = object(row.schedule);
      const anchors = Array.isArray(row.anchors) ? row.anchors.flatMap(item => {
        const quote = typeof item === 'string' ? item : item?.quote;
        return typeof quote === 'string' && quote.trim() ? [quote] : [];
      }) : [];
      const keyTerms = stringList(row.key_terms);
      const missingPrerequisites = stringList(row.missing_prerequisites);
      const stabilityDays = typeof schedule.stability === 'number' && Number.isFinite(schedule.stability) && schedule.stability >= 0
        ? schedule.stability : 0;
      const reviews = count(schedule.reps);
      const revisit = schedule.active_misconception === true || schedule.active_misconception === 1;
      const mastered = row.mastered === true || (reviews > 0 && stabilityDays >= 60 && !revisit);
      concepts.push({
        id: text(row.id),
        noteId: text(row.note_id),
        noteTitle: typeof row.note_title === 'string' ? row.note_title : '',
        notePath: typeof row.note_path === 'string' ? row.note_path : '',
        title: text(row.title),
        statement: typeof row.statement === 'string' ? row.statement : '',
        kind: typeof row.kind === 'string' ? row.kind : '',
        importance: typeof row.importance === 'string' ? row.importance : '',
        position: optionalCount(row.position) ?? 0,
        keyTerms,
        anchors,
        missingPrerequisites,
        mastered,
        dueAt: count(schedule.due_at),
        lastReviewedAt: optionalCount(schedule.last_reviewed_at) ?? null,
        reviews,
        lapses: count(schedule.lapses),
        stabilityDays,
        revisit,
        misconceptionClearStreak: count(schedule.misconception_clear_streak),
      });
    }
    cursor = typeof page.next_cursor === 'string' ? page.next_cursor : '';
    if (cursor && seen.has(cursor)) throw new Error('Reka repeated a concept cursor. Try refreshing learning status.');
    seen.add(cursor);
  } while (cursor);
  return concepts;
}

export async function readLearningReport(api: RekaApi, vaultId: string): Promise<LearningReport> {
  const data = await api.request('GET', `vaults/${encodeURIComponent(vaultId)}/analytics`);
  const forecast = rows(data.forecast_7d).flatMap(row => {
    const date = row.date;
    return typeof date === 'string' && /^\d{4}-\d{2}-\d{2}$/.test(date) && Number.isFinite(Date.parse(date))
      ? [{ date, due: count(row.due_count) }] : [];
  });
  const revisit = rows(data.top_struggling_concepts).map(row => ({
    id: text(row.concept_id), title: typeof row.concept_title === 'string' ? row.concept_title : '',
    noteTitle: typeof row.note_title === 'string' ? row.note_title : '', lapses: count(row.lapses),
  }));
  const retention = data.retention_rate;
  const average = data.avg_stability_days;
  const stability = typeof average === 'number' && Number.isFinite(average) && average >= 0
    ? { averageDays: average, volatile: count(data.volatile_count),
      consolidating: count(data.consolidating_count), crystallized: count(data.crystallized_count) }
    : undefined;
  return {
    totalReviews: count(data.total_reviews),
    forecast,
    revisit,
    retention: typeof retention === 'number' && retention >= 0 && retention <= 1 ? retention : undefined,
    reviewsToday: optionalCount(data.reviews_today),
    streakDays: optionalCount(data.streak_days),
    misconceptions: optionalCount(data.misconceptions_count),
    stability,
  };
}

function rows(value: unknown): Record<string, unknown>[] {
  return Array.isArray(value) ? value.map(object) : [];
}

function stringList(value: unknown): string[] {
  if (!Array.isArray(value)) return [];
  return value.flatMap(item => {
    if (typeof item === 'string' && item.trim()) return [item.trim()];
    if (item && typeof item === 'object') {
      const candidate = (item as Record<string, unknown>).title ?? (item as Record<string, unknown>).term ?? (item as Record<string, unknown>).name;
      if (typeof candidate === 'string' && candidate.trim()) return [candidate.trim()];
    }
    return [];
  });
}

function count(value: unknown): number {
  return optionalCount(value) ?? 0;
}

function optionalCount(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 ? value : undefined;
}

export type ConceptState = 'revisit' | 'due' | 'new' | 'reviewed';

export function conceptState(concept: LearningConcept, now: number): ConceptState {
  if (concept.revisit) return 'revisit';
  if (concept.reviews === 0) return 'new';
  return concept.dueAt > 0 && concept.dueAt <= now ? 'due' : 'reviewed';
}

export function conceptStateLabel(concept: LearningConcept, now: number): string {
  const state = conceptState(concept, now);
  if (state === 'revisit') return 'Needs another look';
  if (state === 'due') return 'Review due';
  if (state === 'new') return 'New to practice';
  return concept.mastered ? 'Mastered' : 'Reviewed';
}
