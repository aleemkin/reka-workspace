import type { RemoteNote } from '../../api/models';
import { validPath } from '../../sync/vault';

export const noteLabels = {
  done: 'Ready',
  pending: 'Preparing',
  failed: 'Needs attention',
  paused: 'Paused',
  skipped: 'Excluded',
  unsynced: 'Not synced',
} as const;

export type LibraryFilter = 'all' | 'done' | 'pending' | 'failed' | 'paused';

export function noteDisplayState(
  note: RemoteNote | undefined,
  notesLoaded: boolean,
): keyof typeof noteLabels | undefined {
  if (!note) return notesLoaded ? 'unsynced' : undefined;
  if (note.lifecycle === 'excluded' || note.extractionState === 'skipped') return 'skipped';
  if (!note.enrolled) return 'paused';
  return note.extractionState;
}

export interface VaultFileNode {
  path: string;
  extension?: string;
  children?: readonly VaultFileNode[];
}

export interface EnrollmentSummary {
  tracked: number;
  enrolledCount: number;
  pausedCount: number;
  activeNotes: RemoteNote[];
}

/**
 * Expands files and folders into a deduplicated list of valid vault Markdown paths.
 */
export function collectMarkdownPaths(
  targets: readonly VaultFileNode[],
  valid: (path: string) => boolean = validPath,
): string[] {
  const seen = new Set<string>();
  const paths: string[] = [];

  const visit = (node: VaultFileNode): void => {
    if (Array.isArray(node.children)) {
      for (const child of node.children) visit(child);
      return;
    }
    if (node.extension !== undefined && node.extension !== 'md') return;
    if (!valid(node.path) || seen.has(node.path)) return;
    seen.add(node.path);
    paths.push(node.path);
  };

  for (const target of targets) visit(target);
  return paths;
}

/**
 * Summarizes how many tracked active notes within the given paths are enrolled vs paused.
 */
export function summarizeEnrollment(
  paths: readonly string[],
  notes: readonly RemoteNote[] | undefined,
  resolvedPaths: ReadonlyMap<string, string>,
): EnrollmentSummary {
  const pathSet = new Set(paths);
  const activeNotes = (notes ?? []).filter(
    note => note.lifecycle === 'active' && pathSet.has(resolvedPaths.get(note.id) ?? note.path),
  );
  let enrolledCount = 0;
  let pausedCount = 0;
  for (const note of activeNotes) {
    if (note.enrolled) enrolledCount++;
    else pausedCount++;
  }
  return { tracked: activeNotes.length, enrolledCount, pausedCount, activeNotes };
}

/**
 * Computes which synced files and folders are fully paused so File Explorer badges stay consistent.
 */
export function computePausedTreePaths(
  notes: readonly RemoteNote[] | undefined,
  resolvedPaths: ReadonlyMap<string, string>,
): { pausedFiles: Set<string>; pausedFolders: Set<string> } {
  const pausedFiles = new Set<string>();
  const folderStats = new Map<string, { total: number; paused: number }>();

  for (const note of notes ?? []) {
    if (note.lifecycle !== 'active') continue;
    const path = resolvedPaths.get(note.id) ?? note.path;
    if (!note.enrolled) pausedFiles.add(path);

    let slash = path.indexOf('/');
    while (slash !== -1) {
      const folder = path.slice(0, slash);
      const stats = folderStats.get(folder) ?? { total: 0, paused: 0 };
      stats.total++;
      if (!note.enrolled) stats.paused++;
      folderStats.set(folder, stats);
      slash = path.indexOf('/', slash + 1);
    }
  }

  const pausedFolders = new Set<string>();
  for (const [folder, stats] of folderStats) {
    if (stats.total > 0 && stats.paused === stats.total) pausedFolders.add(folder);
  }
  return { pausedFiles, pausedFolders };
}

/**
 * Formats a concise Notice message after pausing or resuming one or more notes.
 */
export function formatEnrollmentResult(
  enrolled: boolean,
  result: { updated: number; failed: number; tracked?: number; error?: string },
): string {
  if (result.tracked === 0) return 'No synced Reka notes found in this selection.';
  if (result.failed > 0 && result.updated === 0) return result.error || 'Could not update practice status.';
  if (result.failed > 0) {
    return `${enrolled ? 'Resumed' : 'Paused'} ${result.updated} ${result.updated === 1 ? 'note' : 'notes'} (${result.failed} failed).`;
  }
  if (result.updated === 0) {
    return enrolled ? 'Selected notes are already active.' : 'Selected notes are already paused.';
  }
  return `${enrolled ? 'Resumed' : 'Paused'} practice for ${result.updated} ${result.updated === 1 ? 'note' : 'notes'}.`;
}
