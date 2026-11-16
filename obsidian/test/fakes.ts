import { Secrets } from '../src/auth/session';

export class MemorySecrets implements Secrets {
  values = new Map<string, string>();
  get(key: string): string | null { return this.values.get(key) || null; }
  set(key: string, value: string): void { this.values.set(key, value); }
}
