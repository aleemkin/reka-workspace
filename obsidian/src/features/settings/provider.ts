import { Setting } from 'obsidian';
import type RekaPlugin from '../../main';
import { aiMessage, apiProviders, type AiMode, type AiProviderStatus, type ApiProvider } from '../../api/learning-ai';

const modes = {
  chatgpt_subscription: 'ChatGPT Subscription',
  custom_api_key: 'Custom API Key',
} as const;

export function renderLearningProvider(el: HTMLElement, plugin: RekaPlugin, renderSubscription: (pane: HTMLElement) => void): void {
  const section = el.createDiv({ cls: 'reka-settings-section' });
  section.createEl('h3', { text: 'Learning AI' });
  const row = new Setting(section).setName('Power learning with');
  const session = plugin.auth.token();
  if (!session) {
    row.setDesc('Sign in to Reka to choose your learning provider.');
    return;
  }

  const status = section.createEl('p', { cls: 'reka-help', attr: { role: 'status' } });
  const pane = section.createDiv();
  const current = () => section.isConnected && session === plugin.auth.token();
  let saved: AiProviderStatus;
  let busy = false;

  async function update(operation: () => Promise<AiProviderStatus>, pending: string, success: string): Promise<void> {
    if (busy || !current()) return;
    busy = true;
    const controls = Array.from(section.querySelectorAll('button, input, select')).filter(control => !(control as HTMLInputElement).disabled);
    for (const control of controls) (control as HTMLInputElement).disabled = true;
    status.setText(pending);
    try {
      saved = await operation();
      if (current()) {
        render(saved.mode);
        status.setText(success);
      }
    } catch (error) {
      if (current()) status.setText(aiMessage(error));
    } finally {
      busy = false;
      if (current()) for (const control of controls) (control as HTMLInputElement).disabled = false;
    }
  }

  function render(choice: AiMode): void {
    row.clear().setDesc(`Active on this Reka account: ${modes[saved.mode]}.`)
      .addDropdown(dropdown => dropdown.addOptions(modes).setValue(choice).onChange(value => {
        const mode = value as AiMode;
        status.setText('');
        if (mode === 'custom_api_key' && !saved.provider) {
          render(mode);
        } else if (mode === saved.mode) {
          render(mode);
        } else {
          dropdown.setValue(saved.mode);
          void update(() => plugin.learningAi.saveProvider(mode), 'Switching learning provider…', 'Learning provider updated.');
        }
      }));
    pane.empty();
    if (choice === 'chatgpt_subscription') {
      renderSubscription(pane);
      return;
    }

    let provider: ApiProvider = saved.provider ?? 'deepseek';
    let model = saved.model ?? apiProviders[provider].model;
    let key = '';
    let resetFields = () => {};
    new Setting(pane).setName('Provider').addDropdown(dropdown => {
      for (const id of Object.keys(apiProviders) as ApiProvider[]) dropdown.addOption(id, apiProviders[id].name);
      dropdown.setValue(provider).onChange(value => {
        provider = value as ApiProvider;
        model = provider === saved.provider ? saved.model! : apiProviders[provider].model;
        key = '';
        resetFields();
      });
    });
    new Setting(pane).setName('Model ID').setDesc('Use the exact model ID from your provider.')
      .addText(input => {
        input.setValue(model).onChange(value => { model = value; });
        resetFields = () => { input.setValue(model); };
      });
    new Setting(pane).setName('API key')
      .setDesc('Encrypted on your Reka account. Learning requests use this provider’s API billing.')
      .addText(input => {
        input.inputEl.type = 'password';
        input.inputEl.autocomplete = 'off';
        input.setPlaceholder(provider === saved.provider ? 'Saved key' : 'Paste API key').onChange(value => { key = value; });
        const resetModel = resetFields;
        resetFields = () => {
          resetModel();
          input.setValue('').setPlaceholder(provider === saved.provider ? 'Saved key' : 'Paste API key');
        };
      });
    const actions = new Setting(pane).setName('API key setup');
    actions.addButton(button => button.setButtonText('Verify and save').setCta().onClick(() => {
      if (!model.trim() || (!key.trim() && provider !== saved.provider)) {
        status.setText('Enter a model ID and API key.');
        return;
      }
      void update(() => plugin.learningAi.saveProvider('custom_api_key', { provider, model, api_key: key }),
        'Verifying the API key and model…', 'API key verified and active.');
    }));
    if (saved.provider) actions.addButton(button => button.setButtonText('Remove saved key').onClick(() => {
      void update(() => plugin.learningAi.removeApiKey(), 'Removing API key…', 'API key removed. ChatGPT Subscription selected.');
    }));
  }

  async function load(): Promise<void> {
    if (!current()) return;
    row.clear().setDesc('Loading learning provider…');
    try {
      const config = await plugin.learningAi.settings();
      if (!current()) return;
      saved = config.provider;
      render(saved.mode);
    } catch (error) {
      if (current()) row.setDesc(aiMessage(error)).addButton(button => button.setButtonText('Retry').onClick(() => { void load(); }));
    }
  }

  void load();
}
