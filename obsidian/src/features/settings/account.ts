import { Notice, Platform, Setting } from 'obsidian';
import type RekaPlugin from '../../main';
import { messageOf } from '../../api/client';
import { renderLearningProvider } from './provider';

export function renderAccountPage(el: HTMLElement, plugin: RekaPlugin): void {
  const connection = el.createDiv({ cls: 'reka-settings-section' });
  connection.createEl('h3', { text: 'Account and vault' });
  new Setting(connection).setName('Google account')
    .setDesc(plugin.auth.token() ? plugin.auth.session!.user.email : 'Sign in to your Reka account to connect this vault.')
    .addButton(button => button.setButtonText(plugin.auth.token() ? 'Sign out' : 'Sign in with Google')
      .setDisabled(plugin.busy).onClick(() => { void (plugin.auth.token() ? plugin.signOut() : plugin.signIn()); }));
  const binding = plugin.connection;
  new Setting(connection).setName('This Obsidian vault')
    .setDesc(binding?.connected ? `Connected as ${binding.localName}.` : 'Connect the vault to prepare notes for practice.');
  if (binding && binding.localName !== plugin.app.vault.getName()) {
    new Setting(connection).setName('Vault name changed')
      .setDesc(`Update Reka to “${plugin.app.vault.getName()}” to match this vault's current name.`)
      .addButton(button => button.setButtonText('Update name').setDisabled(plugin.busy).onClick(() => { void plugin.reconnectName(); }));
  }
  renderLearningProvider(el, plugin, pane => renderChatGPT(pane, plugin));
}

function renderChatGPT(el: HTMLElement, plugin: RekaPlugin): void {
  const section = el.createDiv({ cls: 'reka-settings-section' });
  section.createEl('h3', { text: 'ChatGPT' });
  const row = new Setting(section).setName('ChatGPT plan').setDesc('Sign in to Reka with Google to connect your ChatGPT account.');
  const session = plugin.auth.token();
  if (!session) return;
  const connection = plugin.chatGPT;
  if (connection.connecting) {
    if (connection.connecting === 'importing') row.setDesc('Connecting ChatGPT to your Reka account…');
    else {
      row.setDesc('Finish signing in in your browser, then return to Obsidian.');
      row.addButton(button => button.setButtonText('Cancel').onClick(() => connection.cancel()));
    }
    return;
  }

  const current = () => section.isConnected && session === plugin.auth.token();
  const connect = (label: string) => {
    if (Platform.isMobile) return;
    row.addButton(button => button.setButtonText(label).setCta().setDisabled(plugin.busy)
      .onClick(() => { void connection.connect().catch(error => plugin.fail(error)); }));
  };
  const report = section.createEl('p', { cls: 'reka-help', attr: { role: 'status' } });
  async function load(): Promise<void> {
    if (!current()) return;
    row.clear().setName('ChatGPT plan').setDesc('Checking connection…');
    try {
      const { status, email } = await connection.status();
      if (!current()) return;
      const account = email ? ` (${email})` : '';
      if (status === 'disconnected') {
        row.setDesc(Platform.isMobile ? 'Connect ChatGPT from Reka settings in Obsidian Desktop using this same Reka account.'
          : 'Use your ChatGPT plan to generate practice questions and feedback.');
        connect('Continue with ChatGPT');
        return;
      }

      row.setDesc(status === 'connected' ? `Connected${account}.` : `Reconnection needed${account}.`);
      if (status === 'reconnect_required') {
        if (Platform.isMobile) row.setDesc(`Reconnect ChatGPT${account} in Obsidian Desktop.`);
        connect('Reconnect ChatGPT');
      } else {
        row.addButton(button => button.setButtonText('Verify connection')
          .onClick(() => { void run(() => connection.verify(), 'Connection verified. Paused learning can resume.'); }));
      }
      row.addButton(button => button.setButtonText('Disconnect').onClick(() => {
        if (window.confirm('Disconnect ChatGPT from your Reka account on all devices?')) {
          void run(() => connection.disconnect(), 'ChatGPT disconnected.');
        }
      }));
    } catch (error) {
      if (!current()) return;
      row.setDesc(messageOf(error));
      row.addButton(button => button.setButtonText('Retry').onClick(() => { void load(); }));
    }
  }

  async function run(operation: () => Promise<void>, success: string): Promise<void> {
    if (!current()) return;
    row.controlEl.querySelectorAll('button').forEach(button => { button.disabled = true; });
    report.setText('');
    try {
      await operation();
      if (current()) new Notice(success);
    } catch (error) {
      if (current()) report.setText(messageOf(error));
    } finally {
      await load();
    }
  }

  void load();
}
