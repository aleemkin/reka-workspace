import { App, PluginSettingTab, Setting } from 'obsidian';
import type RekaPlugin from '../../main';
import { renderAdvancedPage } from './advanced';
import { renderAccountPage } from './account';
import { renderLearningPage } from './learning';
import { renderSyncPage } from './sync';
import { action, pageHeading } from '../ui';
import type { Appearance } from './state';

const pages = { Account: renderAccountPage, Sync: renderSyncPage, Practice: renderLearningPage, Advanced: renderAdvancedPage };
type Page = keyof typeof pages;

export class SettingsPanel {
  private page: Page = 'Account';
  private state = '';
  constructor(private root: HTMLElement, private plugin: RekaPlugin, private title = 'Reka') {}


  private renderState(): string {
    const { connection, busy, settings, auth } = this.plugin;
    return JSON.stringify([this.page, auth.session?.user.id, auth.session?.user.email, connection?.vaultId,
      connection?.localName, this.plugin.app.vault.getName(), this.page === 'Practice' ? null : [busy, settings.autoSync],
      this.page === 'Account' && this.plugin.chatGPT.connecting]);
  }

  sync(): void {
    this.root.dataset.rekaTheme = this.plugin.settings.appearance;
    if (!this.root.childElementCount || this.state !== this.renderState()) { this.display(); return; }
    const status = this.root.querySelector('.reka-callout');
    if (status) status.textContent = this.plugin.status;
    const theme = this.root.querySelector<HTMLSelectElement>('[data-reading-theme]');
    if (theme) theme.value = this.plugin.settings.appearance;
  }

  display(): void {
    this.state = this.renderState();
    const root = this.root;
    root.empty();
    root.addClass('reka-settings');
    root.dataset.rekaTheme = this.plugin.settings.appearance;
    pageHeading(root, this.title, 'settings-2');
    const nav = root.createEl('nav', { cls: 'reka-page-nav', attr: { 'aria-label': 'Settings sections' } });
    for (const page of Object.keys(pages) as Page[]) {
      const button = action(nav, page, () => {
        if (this.page === page) return;
        this.page = page;
        this.display();
        root.querySelector<HTMLButtonElement>('[aria-current="page"]')?.focus();
      });
      if (page === this.page) button.setAttribute('aria-current', 'page');
    }
    const content = root.createDiv({ cls: 'reka-page-content' });
    pages[this.page](content, this.plugin);
    if (this.page === 'Account') {
      const section = content.createDiv({ cls: 'reka-settings-section' });
      section.createEl('h3', { text: 'Appearance' });
      new Setting(section).setName('Reading theme').addDropdown(input => {
        input.selectEl.dataset.readingTheme = 'true';
        input.addOptions({ obsidian: 'Use Obsidian theme', paper: 'Editorial Paper', oled: 'OLED Midnight', sepia: 'Kindle Sepia', slate: 'Nordic Slate' })
          .setValue(this.plugin.settings.appearance).onChange(async value => {
            this.plugin.settings.appearance = value as Appearance;
            await this.plugin.save().catch(error => this.plugin.fail(error));
            this.plugin.render();
          });
      });
    }
    root.createEl('p', { text: this.plugin.status, cls: 'reka-callout', attr: { role: 'status' } });
  }
}

export class RekaSettingsTab extends PluginSettingTab {
  private panel?: SettingsPanel;
  constructor(app: App, private plugin: RekaPlugin) { super(app, plugin); }
  sync(): void { this.panel?.sync(); }
  display(): void {
    this.panel ??= new SettingsPanel(this.containerEl, this.plugin);
    this.panel.display();
  }
}
