import assert from 'node:assert/strict';
import type { App } from 'obsidian';

export class MemoryVault {
  contents = new Map<string, string>();
  adapter = {
    exists: async (path: string) => this.contents.has(path),
    read: async (path: string) => this.contents.get(path)!,
    write: async (path: string, content: string) => { this.contents.set(path, content); },
  };
  getMarkdownFiles() { return [...this.contents.keys()].filter(path => path.endsWith('.md')).map(path => ({ path, extension: 'md' })); }
  getAbstractFileByPath(path: string) { return this.contents.has(path) ? { path, extension: 'md' } : null; }
  async read(file: { path: string }) { return this.contents.get(file.path)!; }
  async create(path: string, content: string) { assert(!this.contents.has(path)); this.contents.set(path, content); }
  async createFolder(_path: string) {}
  async process(file: { path: string }, update: (content: string) => string) { this.contents.set(file.path, update(this.contents.get(file.path)!)); }
  async trash(file: { path: string }) { this.contents.delete(file.path); }
  app() { return { vault: this } as unknown as App; }
}

