import { object, RekaApi, text } from '../../api/client';

export interface LearningConcept {
  id: string;
  noteId: string;
  title: string;
  statement: string;
  anchors: string[];
  dueAt: number;
  reviews: number;
  revisit: boolean;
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
      const anchors = Array.isArray(row.anchors) ? row.anchors.flatMap(value => {
        const quote = typeof value === 'string' ? value : value?.quote;
        return typeof quote === 'string' && quote.trim() ? [quote] : [];
      }) : [];
      concepts.push({ id: text(row.id), noteId: text(row.note_id), title: text(row.title),
        statement: typeof row.statement === 'string' ? row.statement : '',
        anchors,
        dueAt: count(schedule.due_at), reviews: count(schedule.reps), revisit: schedule.active_misconception === true });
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
  return { totalReviews: count(data.total_reviews), forecast, revisit,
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

function count(value: unknown): number {
  return optionalCount(value) ?? 0;
}

function optionalCount(value: unknown): number | undefined {
  return typeof value === 'number' && Number.isSafeInteger(value) && value >= 0 ? value : undefined;
}

export function conceptState(concept: LearningConcept, now: number): 'revisit' | 'due' | 'new' | 'reviewed' {
  if (concept.revisit) return 'revisit';
  if (concept.reviews === 0) return 'new';
  return concept.dueAt > 0 && concept.dueAt <= now ? 'due' : 'reviewed';
}
