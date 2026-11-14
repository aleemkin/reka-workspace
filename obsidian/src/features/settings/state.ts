import type { Binding } from '../../sync/types';

export type Appearance = 'obsidian' | 'oled' | 'sepia' | 'slate' | 'paper';
export interface Settings {
  appearance: Appearance;
  practiceAttempts?: Record<string, string[]>;
  speech?: { rate: number };
  installationId: string;
  autoSync: boolean;
  binding: Binding | null;
  lastSyncedAt: number | null;
}
export function defaultSettings(): Settings {
  return {
    appearance: 'obsidian',
    installationId: crypto.randomUUID(), autoSync: false,
    binding: null, lastSyncedAt: null,
  };
}
