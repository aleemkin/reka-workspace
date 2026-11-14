import { Setting } from 'obsidian';
import type RekaPlugin from '../../main';

export function renderSyncPage(el: HTMLElement, plugin: RekaPlugin): void {
  const section = el.createDiv({ cls: 'reka-settings-section' });
  section.createEl('h3', { text: 'Vault sync' });
  new Setting(section).setName('Automatically sync Markdown both ways')
    .setDesc('Uploads local changes and applies remote edits and deletions to this vault. Conflicting edits are saved as separate notes.')
    .addToggle(toggle => toggle.setValue(plugin.settings.autoSync).setDisabled(plugin.busy || !plugin.connection?.connected)
      .onChange(async enabled => { plugin.settings.autoSync = enabled; await plugin.save(); plugin.schedule(); }));
  new Setting(section).setName('Sync and preparation')
    .setDesc('Sync manually or check which notes are still being prepared.')
    .addButton(button => button.setButtonText('Open status').onClick(() => {
      void plugin.openPractice({ page: 'notes' });
    }));
  new Setting(section).setName('Download an existing vault')
    .setDesc('Restore the Markdown notes in a Reka vault to this device.')
    .addButton(button => button.setButtonText('Choose vault').setDisabled(plugin.busy || !plugin.auth.token())
      .onClick(() => { void plugin.downloadVault().catch(error => plugin.fail(error)); }));
}
