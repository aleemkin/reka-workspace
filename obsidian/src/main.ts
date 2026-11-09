import { Plugin } from 'obsidian';

export default class RekaPlugin extends Plugin {
  async onload(): Promise<void> {
    this.addCommand({ id: 'status', name: 'Show sync status', callback: () => console.info('Reka is ready') });
  }
}
