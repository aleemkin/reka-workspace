declare const REKA_BASE_URL: string | undefined;
export const SERVER = typeof REKA_BASE_URL === 'string' ? REKA_BASE_URL : 'https://reka.aleemk.in';

export interface User { id: string; email: string; name: string }
export interface RemoteVault { id: string; name: string; user_id: string }
export interface RemoteNote {
  id: string; path: string; lifecycle: string; enrolled: boolean;
  extractionState?: 'pending' | 'done' | 'skipped' | 'failed';
}
