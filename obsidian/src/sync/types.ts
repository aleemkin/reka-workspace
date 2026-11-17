export const MAX_NOTE_BYTES = 5_000_000;

export interface Receipt { noteId: string; hash: string }
export interface Rename { from: string; to: string; noteId: string }
export interface Binding {
  ownerId: string; vaultId: string; localName: string;
  receipts: Record<string, Receipt>; renames: Rename[]; connected: boolean;
}
