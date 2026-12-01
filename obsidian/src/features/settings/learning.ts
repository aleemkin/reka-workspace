import { Setting } from 'obsidian';
import type RekaPlugin from '../../main';
import { object } from '../../api/client';
import { speechVoices } from '../../audio/speech';
import { messageOf } from '../../api/client';

export function renderLearningPage(el: HTMLElement, plugin: RekaPlugin): void {
  const section = el.createDiv({ cls: 'reka-settings-section' });
  section.createEl('h3', { text: 'Practice' });
  new Setting(section).setName('Practice this vault')
    .addButton(button => button.setButtonText('Open practice').onClick(() => { void plugin.openPracticeTab(); }));

  const speech = el.createDiv({ cls: 'reka-settings-section' });
  speech.createEl('h3', { text: 'Read aloud' });
  const prefs = plugin.settings.speech ??= { rate: 1 };
  const save = () => { void plugin.save().catch(error => plugin.fail(error)); };
  const account = plugin.auth.session?.user.id;
  if (account) void renderVoices(speech, plugin, account);
  else speech.createEl('p', { text: 'Sign in to choose a voice for questions and feedback.' });
  new Setting(speech).setName('Playback speed').addSlider(input => {
    input.setLimits(.5, 2, .1).setValue(prefs.rate).setDynamicTooltip().onChange(value => { prefs.rate = value; save(); });
  });

  const reviews = el.createDiv({ cls: 'reka-settings-section' });
  reviews.createEl('h3', { text: 'Review preferences' });
  const binding = plugin.connection;
  if (binding) void loadPreferences(reviews, plugin, binding.vaultId, binding.ownerId);
  else reviews.createEl('p', { cls: 'reka-help', text: 'Connect your vault to set its review preferences.' });
}

async function renderVoices(el: HTMLElement, plugin: RekaPlugin, account: string): Promise<void> {
  const status = el.createEl('p', { text: 'Loading voices…', cls: 'reka-help', attr: { role: 'status' } });
  const current = () => el.isConnected && plugin.auth.session?.user.id === account;
  let playing: { id: string; stop: () => void } | undefined;
  try {
    const data = await plugin.api.request('GET', 'me/speech-settings');
    if (!current()) return;
    let selected = String(data.voice_id);
    let saving = false;
    if (!Object.hasOwn(speechVoices, selected)) throw new Error('Reka returned an unknown voice.');
    status.textContent = '';
    const buttons = new Map<string, HTMLButtonElement>();
    const update = () => {
      for (const [id, button] of buttons) {
        button.textContent = id === selected ? 'Selected' : 'Select';
        button.disabled = saving || id === selected;
      }
    };
    for (const [id, name] of Object.entries(speechVoices)) {
      new Setting(el).setName(name)
        .addButton(button => {
          button.setButtonText('Play preview').setTooltip(`Preview ${name}`).onClick(() => {
            if (playing?.id === id) { playing.stop(); return; }
            playing?.stop();
            status.textContent = '';
            try {
              const stop = plugin.speechPlayback.preview(id, error => {
                playing = undefined;
                button.setButtonText('Play preview');
                if (error && current()) status.textContent = error.message;
              });
              playing = { id, stop };
              button.setButtonText('Stop preview');
            } catch (error) { status.textContent = messageOf(error); }
          });
        })
        .addButton(button => {
          buttons.set(id, button.buttonEl);
          button.onClick(async () => {
            if (saving || !current()) return;
            saving = true;
            update();
            status.textContent = 'Saving voice…';
            try {
              const response = await plugin.api.request('PATCH', 'me/speech-settings', { voice_id: id });
              selected = String(response.voice_id);
              status.textContent = `${name} selected.`;
            } catch (error) { status.textContent = messageOf(error); }
            finally { saving = false; update(); }
          });
        });
    }
    update();
  } catch (error) {
    if (current()) status.textContent = messageOf(error);
  }
}

async function loadPreferences(el: HTMLElement, plugin: RekaPlugin, vaultId: string, account: string): Promise<void> {
  const vault = `vaults/${encodeURIComponent(vaultId)}`;
  const status = el.createEl('p', { text: 'Loading review preferences…', attr: { role: 'status' } });
  const sameVault = () => plugin.auth.session?.user.id === account && plugin.settings.binding?.vaultId === vaultId;

  try {
    const response = await plugin.api.request('GET', vault);
    if (!el.isConnected) return;
    if (!sameVault()) throw new Error('Account or vault changed. Reopen Practice settings.');
    const settings = object(response.settings);
    let retention = Number(settings.desired_retention ?? .9);
    let language = String(settings.language ?? 'auto');
    let timezone = String(settings.timezone ?? Intl.DateTimeFormat().resolvedOptions().timeZone);
    status.textContent = '';

    new Setting(el).setName('Desired retention').setDesc('Target probability of recalling reviewed material.')
      .addSlider(input => input.setLimits(.7, .97, .01).setValue(retention).setDynamicTooltip().onChange(value => { retention = value; }));
    new Setting(el).setName('Answer language').setDesc('Use auto or a language code such as en or hi.')
      .addText(input => input.setValue(language).onChange(value => { language = value; }));
    new Setting(el).setName('Time zone')
      .addText(input => input.setValue(timezone).onChange(value => { timezone = value; }));
    new Setting(el).addButton(button => button.setButtonText('Save preferences').setCta().onClick(async () => {
      button.setDisabled(true);
      try {
        if (!sameVault()) throw new Error('Account or vault changed. Reopen Practice settings.');
        await plugin.api.request('PATCH', `${vault}/settings`, { desired_retention: retention, language, timezone });
        status.textContent = 'Saved.';
      } catch (error) {
        status.textContent = messageOf(error);
      } finally {
        button.setDisabled(false);
      }
    }));
    el.append(status);
  } catch (error) {
    status.textContent = messageOf(error);
  }
}
