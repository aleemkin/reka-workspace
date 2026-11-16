declare const REKA_BASE_URL: string | undefined;
export const SERVER = typeof REKA_BASE_URL === 'string' ? REKA_BASE_URL : 'https://reka.aleemk.in';
export const CLIENT_ID = 'obsidian';
export const REDIRECT_URI = 'obsidian://reka/auth';
export const MAX_NOTE_BYTES = 5_000_000;

export interface User { id: string; email: string; name: string }
export interface Session { token: string; expiresAt: number; user: User }
export interface RemoteVault { id: string; name: string; user_id: string }
export interface RemoteNote {
  id: string; path: string; lifecycle: string; enrolled: boolean;
}
export interface Receipt { noteId: string; hash: string }
export interface Rename { from: string; to: string; noteId: string }
export interface Binding {
  ownerId: string; vaultId: string; localName: string;
  receipts: Record<string, Receipt>; renames: Rename[]; published: boolean;
}
export interface Settings {
  practiceAttempts?: Record<string, string[]>;
  speech?: { voice: string; rate: number; allowRemote: boolean };
  installationId: string;
  includeFolders: string[];
  excludeFolders: string[];
  autoPublish: boolean;
  archiveMissing: boolean;
  enrollNewNotes: boolean;
  binding: Binding | null;
  lastPublishedAt: number | null;
}
export function defaultSettings(): Settings {
  return {
    installationId: crypto.randomUUID(), includeFolders: [], excludeFolders: [],
    autoPublish: false, archiveMissing: false, enrollNewNotes: true,
    binding: null, lastPublishedAt: null,
  };
}
export interface FileRef { path: string; mtime: number; size: number }
export interface NoteSource {
  list(): FileRef[];
  read(path: string): Promise<string | null>;
}
export interface Snapshot extends FileRef { hash: string }
export interface Issue { path: string; message: string }
export interface Inventory {
  notes: Snapshot[];
  excluded: Issue[];
  skipped: Issue[];
}
export interface PublishPlan extends Inventory {
  remote: RemoteNote[];
  archives: string[];
  renames: Rename[];
}
export interface PublishReport {
  uploaded: number; unchanged: number; archived: number; renamed: number;
  issues: Issue[]; completedAt: number;
}
export function messageOf(error: unknown): string {
  return error instanceof Error ? error.message : 'Something went wrong. Please try again.';
}
