import { App, Modal, PluginSettingTab, Setting } from 'obsidian';
import type RekaPlugin from './main';
import { object } from './api';
import { Issue, PublishPlan, PublishReport, RemoteVault, messageOf } from './models';
import { foldersFrom } from './selection';

export class RekaSettingsTab extends PluginSettingTab {
  constructor(app: App, private plugin: RekaPlugin) { super(app, plugin); }
  display(): void {
    const { containerEl } = this;
    const plugin = this.plugin;
    const settings = plugin.settings;
    containerEl.empty();
    containerEl.addClass('reka-settings');
    containerEl.createEl('h2', { text: 'Your notes. Ready for recall.' });
    containerEl.createEl('p', { text: 'Connect Obsidian to Reka, then turn your own notes into spoken practice.', cls: 'reka-intro' });
    containerEl.createEl('p', { text: plugin.status, cls: 'reka-callout' });
    new Setting(containerEl).setName('Google account')
      .setDesc(plugin.auth.token() ? plugin.auth.session!.user.email : 'Sign in to your Reka account to connect this vault.')
      .addButton(button => button.setButtonText(plugin.auth.token() ? 'Sign out' : 'Sign in with Google')
        .setDisabled(plugin.busy).onClick(() => { void (plugin.auth.token() ? plugin.signOut() : plugin.signIn()); }));
    const binding = settings.binding;
    new Setting(containerEl).setName('This Obsidian vault')
      .setDesc(binding ? `${binding.localName} is connected. Vault ID: ${binding.vaultId}` : 'Connect an existing Reka vault with the same name, or register this vault. No notes are sent yet.')
      .addButton(button => button.setButtonText(binding ? 'Change connection' : 'Connect vault')
        .setDisabled(plugin.busy || !plugin.auth.token()).onClick(() => { void plugin.connect(); }));
    if (binding && binding.localName !== plugin.app.vault.getName()) {
      new Setting(containerEl).setName('Vault name changed')
        .setDesc(`Update Reka to “${plugin.app.vault.getName()}” to match this vault's current name.`)
        .addButton(button => button.setButtonText('Update name').setDisabled(plugin.busy).onClick(() => { void plugin.reconnectName(); }));
    }
    containerEl.createEl('h3', { text: 'Choose what to publish' });
    new Setting(containerEl).setName('Included folders')
      .setDesc('One vault-relative folder per line. Leave empty to include all Markdown notes. Folder names are case-sensitive.')
      .addTextArea(input => input.setPlaceholder('Medicine\nStudy notes').setValue(settings.includeFolders.join('\n'))
        .setDisabled(plugin.busy).onChange(async value => { settings.includeFolders = foldersFrom(value); await plugin.save(); }));
    new Setting(containerEl).setName('Excluded folders')
      .setDesc('These folders and their subfolders are never uploaded. Attachments and hidden folders are always excluded.')
      .addTextArea(input => input.setPlaceholder('Private\nTemplates').setValue(settings.excludeFolders.join('\n'))
        .setDisabled(plugin.busy).onChange(async value => { settings.excludeFolders = foldersFrom(value); await plugin.save(); }));
    containerEl.createEl('p', { text: 'Exclude an individual note with reka: false in its YAML properties, or the tag #reka/ignore. Empty notes and notes over 5,000,000 UTF-8 bytes are skipped.', cls: 'reka-help' });
    new Setting(containerEl).setName('Practice new notes')
      .setDesc('Enroll newly published notes for spoken practice. Existing enrollment choices in Reka are preserved.')
      .addToggle(toggle => toggle.setValue(settings.enrollNewNotes).setDisabled(plugin.busy)
        .onChange(async value => { settings.enrollNewNotes = value; await plugin.save(); }));
    new Setting(containerEl).setName('Publish automatically')
      .setDesc('After your first reviewed publish, send changes while Obsidian is open. Changes are checked after 5 seconds and every 5 minutes. Expanded folder selections are included too.')
      .addToggle(toggle => toggle.setValue(settings.autoPublish).setDisabled(plugin.busy || !binding?.published)
        .onChange(async value => { settings.autoPublish = value; await plugin.save(); plugin.schedule(); }));
    new Setting(containerEl).setName('Archive removed notes automatically')
      .setDesc('When automatic publishing runs, archive previously published notes that were deleted, moved outside your selection, or opted out. Off by default. Archiving retains server content and learning history.')
      .addToggle(toggle => toggle.setValue(settings.archiveMissing).setDisabled(plugin.busy)
        .onChange(async value => { settings.archiveMissing = value; await plugin.save(); }));
    new Setting(containerEl).setName('Publish to Reka')
      .setDesc(settings.lastPublishedAt ? `Last completed: ${new Date(settings.lastPublishedAt).toLocaleString()}. Concept extraction continues in the background.` : 'Review the note list before sending content. AI processing follows your Reka account’s pricing and available balance.')
      .addButton(button => button.setButtonText('Review and publish').setCta().setDisabled(plugin.busy || !binding || !plugin.auth.token())
        .onClick(() => plugin.openReview()))
      .addButton(button => button.setButtonText('Last report').setDisabled(!plugin.report).onClick(() => plugin.showReport()));
    if (binding && plugin.auth.token()) new Setting(containerEl).setName('Practice and learning')
      .addButton(button => button.setButtonText('Open practice').onClick(() => { void plugin.openPractice(); }))
      .addButton(button => button.setButtonText('Learning settings').onClick(() => new LearningSettingsModal(this.app, plugin).open()));
    containerEl.createEl('p', { text: 'Reka receives your selected Markdown text, vault name, file paths, and modification times. Local notes are never modified. This plugin publishes to Reka; it does not distribute Obsidian files to other devices. Source links open files in this Obsidian vault.', cls: 'reka-help' });
  }
}

abstract class ChoiceModal<T> extends Modal {
  private resolve: ((value: T | null) => void) | null = null;
  choose(): Promise<T | null> { return new Promise(resolve => { this.resolve = resolve; this.open(); }); }
  protected finish(value: T): void { this.resolve?.(value); this.resolve = null; this.close(); }
  onClose(): void { this.resolve?.(null); this.resolve = null; this.contentEl.empty(); }
}

export class ConnectModal extends ChoiceModal<string> {
  constructor(app: App, private name: string, private vaults: RemoteVault[]) { super(app); }
  onOpen(): void {
    this.titleEl.setText('Connect this vault');
    this.contentEl.createEl('p', { text: `“${this.name}” will appear in your Reka account. Notes stay private to that account.` });
    let selection = this.vaults.length === 1 ? this.vaults[0]!.id : '';
    new Setting(this.contentEl).setName('Reka vault').setDesc('Choose an existing connection for this vault when publishing from another device.')
      .addDropdown(dropdown => {
        dropdown.addOption('', 'Create a new Reka vault');
        for (const vault of this.vaults) dropdown.addOption(vault.id, `${vault.name} · ${vault.id}`);
        dropdown.setValue(selection).onChange(value => { selection = value; });
      });
    new Setting(this.contentEl).addButton(button => button.setButtonText('Cancel').onClick(() => this.close()))
      .addButton(button => button.setButtonText('Connect vault').setCta().onClick(() => this.finish(selection)));
  }
}

export class PreviewModal extends ChoiceModal<boolean> {
  constructor(app: App, private plan: PublishPlan, private email: string) { super(app); }
  onOpen(): void {
    this.modalEl.addClass('reka-modal');
    this.titleEl.setText('Review your publish');
    const plan = this.plan;
    this.contentEl.createEl('p', { text: `Publishing to ${this.email}. Only changed content is uploaded; concepts are extracted in the background.` });
    this.contentEl.createEl('p', { text: `${plan.notes.length} selected · ${plan.renames.length} moved · ${plan.excluded.length} opted out · ${plan.skipped.length} skipped`, cls: 'reka-callout' });
    listPaths(this.contentEl, 'Selected notes', plan.notes.map(note => note.path));
    if (plan.renames.length) listPaths(this.contentEl, 'Moves that preserve learning history', plan.renames.map(rename => `${rename.from} → ${rename.to}`));
    if (plan.excluded.length) listPaths(this.contentEl, 'Opted out — content will not be uploaded', plan.excluded.map(note => note.path));
    issueList(this.contentEl, plan.skipped);
    let archive = false;
    if (plan.archives.length) {
      listPaths(this.contentEl, 'Previously published notes outside this selection', plan.archives);
      new Setting(this.contentEl).setName(`Also archive these ${plan.archives.length} notes`)
        .setDesc('Archive only notes previously acknowledged by this plugin. Server content and learning history are retained. Local files are untouched.')
        .addToggle(toggle => toggle.setValue(false).onChange(value => { archive = value; }));
    }
    this.contentEl.createEl('p', { text: 'Selected text is sent to Reka for AI processing under your account’s pricing and balance. Skipped files remain unchanged on the server.', cls: 'reka-help' });
    new Setting(this.contentEl).addButton(button => button.setButtonText('Cancel').onClick(() => this.close()))
      .addButton(button => button.setButtonText('Publish notes').setCta().onClick(() => this.finish(archive)));
  }
}

export class ReportModal extends Modal {
  constructor(app: App, private report: PublishReport) { super(app); }
  onOpen(): void {
    this.modalEl.addClass('reka-modal');
    this.titleEl.setText('Publishing complete');
    const report = this.report;
    this.contentEl.createEl('p', { text: `${report.uploaded} published · ${report.unchanged} unchanged · ${report.renamed} moved · ${report.archived} archived`, cls: 'reka-callout' });
    this.contentEl.createEl('p', { text: 'Concept extraction and question generation run in the background; publishing does not mean processing is complete.' });
    if (report.issues.length) issueList(this.contentEl, report.issues);
    else this.contentEl.createEl('p', { text: 'All selected notes were acknowledged by Reka.' });
    new Setting(this.contentEl).addButton(button => button.setButtonText('Done').setCta().onClick(() => this.close()));
  }
  onClose(): void { this.contentEl.empty(); }
}

function listPaths(parent: HTMLElement, title: string, paths: string[]): void {
  if (!paths.length) return;
  const details = parent.createEl('details', { cls: 'reka-paths' });
  details.createEl('summary', { text: `${title} (${paths.length})` });
  const list = details.createEl('ul');
  for (const path of paths.slice(0, 100)) list.createEl('li', { text: path });
  if (paths.length > 100) details.createEl('p', { text: `…and ${paths.length - 100} more. Narrow your included folders to review a smaller selection.` });
}
function issueList(parent: HTMLElement, issues: Issue[]): void {
  if (!issues.length) return;
  listPaths(parent, 'Needs attention', issues.map(issue => `${issue.path}: ${issue.message}`));
}

class LearningSettingsModal extends Modal {
  constructor(app: App, private plugin: RekaPlugin) { super(app); }
  async onOpen(): Promise<void> {
    this.titleEl.setText('Learning settings');
    const binding = this.plugin.settings.binding;
    if (!binding) return;
    const route = `vaults/${encodeURIComponent(binding.vaultId)}/settings`;
    const account = binding.ownerId;
    try {
      const response = await this.plugin.api.request('GET', `vaults/${encodeURIComponent(binding.vaultId)}`);
      if (this.plugin.auth.session?.user.id !== account) throw new Error('Account changed. Reopen settings.');
      const settings = object(response.settings);
      let retention = Number(settings.desired_retention ?? .9);
      let language = String(settings.language ?? 'auto');
      let timezone = String(settings.timezone ?? Intl.DateTimeFormat().resolvedOptions().timeZone);
      const status = this.contentEl.createEl('p', { attr: { role: 'status' } });
      new Setting(this.contentEl).setName('Desired retention').setDesc('Target probability of recalling reviewed material.').addSlider(input => input.setLimits(.7,.97,.01).setValue(retention).setDynamicTooltip().onChange(value => { retention=value; }));
      new Setting(this.contentEl).setName('Answer language').setDesc('Use auto or a language code such as en or hi.').addText(input => input.setValue(language).onChange(value => { language=value; }));
      new Setting(this.contentEl).setName('Time zone').addText(input => input.setValue(timezone).onChange(value => { timezone=value; }));
      new Setting(this.contentEl).addButton(button => button.setButtonText('Save').setCta().onClick(async () => {
        button.setDisabled(true);
        try {
          if (this.plugin.auth.session?.user.id !== account || this.plugin.settings.binding?.vaultId !== binding.vaultId) throw new Error('Account or vault changed.');
          await this.plugin.api.request('PATCH', route, { desired_retention: retention, language, timezone });
          status.textContent = 'Saved.';
        } catch (error) { status.textContent=messageOf(error); } finally { button.setDisabled(false); }
      }));
    } catch (error) { this.contentEl.createEl('p', { text: messageOf(error) }); }
  }
  onClose(): void { this.contentEl.empty(); }
}
