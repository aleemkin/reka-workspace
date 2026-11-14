import { Setting } from 'obsidian';
import type RekaPlugin from '../../main';
import { aiMessage, aiTasks, type AiModel, type AiSetting, type AiTask } from '../../api/learning-ai';

export function renderAdvancedPage(el: HTMLElement, plugin: RekaPlugin): void {
  const recovery = el.createDiv({ cls: 'reka-settings-section' });
  recovery.createEl('h3', { text: 'AI request recovery' });
  const session = plugin.auth.token();
  new Setting(recovery).setName('Interrupted AI requests')
    .setDesc('Review pending requests and allow eligible retries.')
    .addButton(button => button.setButtonText('View requests').setDisabled(!session)
      .onClick(() => plugin.openAiRecovery()));

  const section = el.createDiv({ cls: 'reka-settings-section' });
  section.createEl('h3', { text: 'ChatGPT models' });
  const status = section.createEl('p', { cls: 'reka-help', attr: { role: 'status' } });
  const rows = section.createDiv();
  const current = () => section.isConnected && session === plugin.auth.token();
  const refresh = new Setting(section).setName('Available models').addButton(button => button.setButtonText('Refresh')
    .setDisabled(!session).onClick(() => { void load(); }));
  const control = refresh.controlEl.querySelector('button')!;

  let saving = 0;
  async function saveSetting(task: AiTask, setting: AiSetting): Promise<void> {
    saving++;
    control.disabled = true;
    try { await plugin.learningAi.saveSetting(task, setting); }
    finally {
      saving--;
      if (current()) control.disabled = saving > 0;
    }
  }

  async function load(): Promise<void> {
    if (!session || !current() || saving) return;
    control.disabled = true;
    rows.empty();
    status.textContent = 'Loading task settings…';
    try {
      const config = await plugin.learningAi.settings();
      if (!current()) return;
      if (config.provider.mode === 'custom_api_key') {
        status.textContent = `Learning uses ${config.provider.model}. Manage the API model under Account.`;
        return;
      }
      if (config.status !== 'connected') {
        status.textContent = 'Connect or reconnect ChatGPT under Account to choose models.';
        return;
      }
      const models = await plugin.learningAi.models();
      if (!current()) return;
      if (!models.length) {
        status.textContent = 'Your account currently has no eligible models.';
        return;
      }
      status.textContent = 'Saving a change may use a ChatGPT request to verify model support.';
      for (const task of Object.keys(aiTasks) as AiTask[]) {
        renderTask(rows, task, config.tasks[task], models, saveSetting, current);
      }
    } catch (error) {
      if (current()) status.textContent = aiMessage(error);
    } finally {
      if (current()) control.disabled = false;
    }
  }

  if (session) void load();
  else status.textContent = 'Sign in to Reka to manage task models.';
}

function renderTask(el: HTMLElement, task: AiTask, initial: AiSetting, catalog: AiModel[],
  saveSetting: (task: AiTask, setting: AiSetting) => Promise<void>, current: () => boolean): void {
  let saved = initial;
  const fieldset = el.createEl('fieldset', { cls: 'reka-model-task' });
  fieldset.createEl('legend', { text: aiTasks[task] });
  const model = fieldset.createEl('label', { text: 'Model' }).createEl('select');
  const reasoning = fieldset.createEl('label', { text: 'Reasoning' }).createEl('select');
  const save = fieldset.createEl('button', { text: 'Save', attr: { type: 'button', 'aria-label': `Save ${aiTasks[task].toLowerCase()} settings` } });
  const status = fieldset.createEl('p', { cls: 'reka-help', attr: { role: 'status' } });
  for (const item of catalog) model.createEl('option', { text: item.name, attr: { value: item.id } });
  if (!catalog.some(item => item.id === saved.model)) {
    const unavailable = model.createEl('option', { text: `${saved.model} (unavailable)`, attr: { value: saved.model } });
    unavailable.disabled = true;
  }
  model.value = saved.model;
  const changed = () => {
    status.textContent = '';
    save.disabled = !reasoning.value || (model.value === saved.model && reasoning.value === saved.reasoning);
  };
  const changeModel = () => {
    const levels = catalog.find(item => item.id === model.value)?.reasoning ?? [];
    const previous = reasoning.value || saved.reasoning;
    reasoning.empty();
    for (const level of levels) reasoning.createEl('option', { text: level, attr: { value: level } });
    if (!levels.length) reasoning.createEl('option', { text: 'Unavailable', attr: { value: '' } });
    if (levels.includes(previous)) reasoning.value = previous;
    reasoning.disabled = !levels.length;
    changed();
  };
  model.onchange = changeModel;
  reasoning.onchange = changed;
  changeModel();
  save.onclick = () => {
    if (!current() || save.disabled) return;
    const setting = { model: model.value, reasoning: reasoning.value };
    save.disabled = model.disabled = reasoning.disabled = true;
    status.textContent = 'Verifying and saving…';
    void saveSetting(task, setting).then(() => {
      if (!current()) return;
      saved = setting;
      status.textContent = 'Saved.';
    }, error => {
      if (current()) status.textContent = aiMessage(error);
    }).finally(() => {
      if (!current()) return;
      model.disabled = reasoning.disabled = false;
      save.disabled = model.value === saved.model && reasoning.value === saved.reasoning;
    });
  };
}
