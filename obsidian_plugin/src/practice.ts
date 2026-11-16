import { ItemView, Notice, Setting, WorkspaceLeaf, TFile } from 'obsidian';
import type RekaPlugin from './main';
import { ApiError, object, text } from './api';
import { Recorder, Speaker } from './audio';
import { SERVER, messageOf } from './models';

export const PRACTICE_VIEW = 'reka-practice';
interface Question {
  attempt_id: string; note_id: string; question_text: string; concept_title: string; note_title: string;
  scope_conflict?: boolean; uploading?: boolean;
}
export class PracticeView extends ItemView {
  noteScope?: string;
  setNoteScope(noteId?: string): void {
    this.noteScope=noteId;
    if (this.question) this.question.scope_conflict=!!noteId && this.question.note_id!==noteId;
    this.render();
  }
  private question?: Question;
  private blob?: Blob;
  private preview?: string;
  private recorder = new Recorder();
  private speaker = new Speaker();
  private recording = false;
  private busy = false;
  private closed = false;
  private balanceNote = '';
  private status = '';
  private durationTimer?: ReturnType<typeof setTimeout>;
  private pollTimer?: ReturnType<typeof setTimeout>;
  private results = new Map<string, Record<string, unknown>>();
  resetAccount(): void {
    if (this.account === this.key() && this.plugin.auth.token() && this.plugin.auth.session?.user.id === this.plugin.settings.binding?.ownerId) return;
    this.cleanup(); this.question = undefined; this.results.clear(); this.status = 'Account changed. Close practice and reopen it.'; this.render();
  }
  private account = '';
  private resultsEl?: HTMLElement;
  constructor(leaf: WorkspaceLeaf, private plugin: RekaPlugin) { super(leaf); }
  getViewType(): string { return PRACTICE_VIEW; }
  getDisplayText(): string { return 'Reka practice'; }
  getIcon(): string { return 'mic'; }
  async onOpen(): Promise<void> {
    this.closed = false; this.account = this.key();
    this.render();
    this.registerDomEvent(document, 'visibilitychange', () => {
      if (document.hidden) { this.speaker.stop(); if (this.recording) void this.run(() => this.stopRecording()); } else if (!this.busy && !this.recording) void this.refresh();
    });
    if (globalThis.speechSynthesis) {
      const changed = () => { if (!this.closed && !this.recording) this.render(); };
      speechSynthesis.addEventListener('voiceschanged', changed);
      this.register(() => speechSynthesis.removeEventListener('voiceschanged', changed));
    }
    await this.refresh();
    try {
      const history = await this.plugin.api.request('GET', `${this.route()}/practice/history?limit=20`);
      this.vault();
      const recovery = [...this.ids()];
      for (const item of (Array.isArray(history.reviews) ? history.reviews : []).reverse()) {
        const id = object(item).attempt_id;
        if (typeof id === 'string') await this.remember(id);
      }
      for (const id of recovery) await this.remember(id);
    } catch (error) { this.status = messageOf(error); this.render(); }
    await this.run(() => this.acquire(true));
    void this.poll();
  }
  async onClose(): Promise<void> {
    this.closed = true; this.cleanup();
    if (this.pollTimer) clearTimeout(this.pollTimer);
    this.contentEl.empty();
  }
  private key(): string { const b = this.plugin.settings.binding; return b ? `${b.ownerId}:${b.vaultId}` : ''; }
  private vault(): string {
    const b = this.plugin.settings.binding;
    if (!b || !this.plugin.auth.token() || this.plugin.auth.session?.user.id !== b.ownerId || this.account !== this.key()) {
      this.question = undefined; this.results.clear(); this.resultsEl?.empty(); this.cleanup(); throw new Error('Account or vault changed. Close practice and reopen it.');
    }
    return b.vaultId;
  }
  private route(): string { return `vaults/${encodeURIComponent(this.vault())}`; }
  private ids(): string[] { return this.plugin.settings.practiceAttempts?.[this.account] ?? []; }
  private async remember(id: string): Promise<void> {
    this.plugin.settings.practiceAttempts ??= {};
    this.plugin.settings.practiceAttempts[this.account] = [...this.ids().filter(value => value !== id), id].slice(-50);
    await this.plugin.save();
  }
  private async run(action: () => Promise<void>): Promise<void> {
    if (this.busy || this.closed) return;
    this.busy = true; this.status = ''; this.render();
    try { this.vault(); await action(); } catch (error) { this.status = messageOf(error); }
    finally { this.busy = false; if (!this.closed) this.render(); }
  }
  private cleanup(): void {
    this.speaker.stop(); this.recorder.cancel(); this.recording = false;
    if (this.durationTimer) clearTimeout(this.durationTimer);
    if (this.preview) URL.revokeObjectURL(this.preview);
    this.preview = undefined; this.blob = undefined;
  }
  private async acquire(observe = false): Promise<void> {
    this.speaker.stop();
    const route = this.route();
    let data: Record<string, unknown>;
    try { data = observe ? await this.plugin.api.request('GET', `${route}/practice/pending`) : await this.plugin.api.request('POST', `${route}/practice/acquire`, this.noteScope ? { note_ids: [this.noteScope] } : {}); }
    catch (error) {
      if (!(error instanceof ApiError) || error.status !== 409 || !error.data?.scope_conflict) throw error;
      data = error.data;
    }
    this.vault(); if (this.closed) return;
    this.question = data.done === true ? undefined : {
      attempt_id: text(data.attempt_id), note_id: text(data.note_id), question_text: text(data.question_text),
      concept_title: typeof data.concept_title === 'string' ? data.concept_title : '',
      note_title: typeof data.note_title === 'string' ? data.note_title : '',
      scope_conflict: data.scope_conflict === true, uploading: data.uploading === true,
    };
    if (data.done) this.status = observe ? 'No unfinished question. Start practice when ready.' : 'No eligible questions right now. Publish notes or return when a review is due.';
    if (this.question?.uploading) this.status = 'This question has an upload in progress or an interrupted upload. Check its status before retrying.';
    if (this.question) await this.remember(this.question.attempt_id);
  }
  private async refresh(): Promise<void> {
    try {
      const data = await this.plugin.api.request('GET', `${this.route()}/practice/summary`);
      const balance = await this.plugin.api.request('GET', 'billing/balance').catch(() => null);
      this.vault();
      this.balanceNote = balance && Number.isSafeInteger(balance.available_units) ? `Available ₹${(Number(balance.available_units) / 100_000_000).toFixed(2)} · ${String(balance.mode)}` : 'Open billing for your balance.';
      if (!this.closed) { this.status = `${Number(data.total_available ?? 0)} available · ${Number(data.reviewed_today ?? 0)} reviewed today`; this.render(); }
    } catch (error) { if (!this.closed) { this.status = messageOf(error); this.render(); } }
  }
  private async record(): Promise<void> {
    this.speaker.stop(); await this.recorder.start();
    if (this.closed) { this.recorder.cancel(); return; }
    this.recording = true;
    if (this.preview) URL.revokeObjectURL(this.preview);
    this.preview = undefined; this.blob = undefined;
    this.durationTimer = setTimeout(() => { void this.run(() => this.stopRecording()); }, 295_000);
  }
  private async stopRecording(): Promise<void> {
    if (this.durationTimer) clearTimeout(this.durationTimer);
    try {
      const blob = await this.recorder.stop();
      if (blob.size === 0 || blob.size > 32 * 1024 * 1024) throw new Error('Recording is empty or too large. Record a shorter answer.');
      if (!this.closed) { this.blob = blob; this.preview = URL.createObjectURL(blob); }
    } finally { this.recording = false; }
  }
  private async send(): Promise<void> {
    const q = this.question, blob = this.blob;
    if (!q || !blob) return;
    this.vault();
    await this.remember(q.attempt_id); // Persist the recovery reference before network dispatch.
    const accepted = (value: Record<string, unknown>) => ['transcribed', 'evaluated', 'failed'].includes(String(value.pipeline_state));
    try {
      await this.plugin.api.request('POST', `attempts/${encodeURIComponent(q.attempt_id)}/audio`, undefined, true,
        { data: await blob.arrayBuffer(), type: blob.type, key: q.attempt_id });
    } catch (error) {
      const status = await this.plugin.api.request('GET', `attempts/${encodeURIComponent(q.attempt_id)}/status?wait=0`).catch(() => null);
      if (!status || !accepted(status)) throw error;
    }
    this.vault(); this.cleanup();
    if (this.closed) return;
    this.question = undefined;
    await this.acquire();
  }
  private async skip(): Promise<void> {
    if (!this.question) return;
    await this.plugin.api.request('POST', `${this.route()}/practice/${encodeURIComponent(this.question.attempt_id)}/skip`, {});
    this.cleanup(); this.question = undefined; await this.acquire();
  }
  private speak(value: string): void {
    const s = this.plugin.settings.speech ?? { voice: '', rate: 1, allowRemote: false };
    try { this.speaker.speak(value, s.voice, s.rate, s.allowRemote); } catch (error) { new Notice(messageOf(error)); }
  }
  private async poll(): Promise<void> {
    if (this.closed) return;
    try {
      this.vault();
      // Bounded sequential polling; completed results are cached only in this view's memory.
      for (const id of this.ids().slice(-20)) {
        if (this.closed) break;
        if (this.results.get(id)?.completed) continue;
        const status = await this.plugin.api.request('GET', `attempts/${encodeURIComponent(id)}/status?wait=0`);
        this.vault();
        if (status.status === 'completed') {
          const result = await this.plugin.api.request('GET', `attempts/${encodeURIComponent(id)}/evaluation`);
          this.vault(); this.results.set(id, { ...result, completed: true });
        } else if (status.pipeline_state === 'skipped' || status.pipeline_state === 'cancelled') this.results.delete(id);
        else if (status.pipeline_state !== 'awaiting_input') this.results.set(id, status);
      }
      this.renderResults();
    } catch (error) { if (!this.closed) { this.status = messageOf(error); this.renderStatus(); } }
    if (!this.closed) this.pollTimer = setTimeout(() => { void this.poll(); }, 5000);
  }
  private button(el: HTMLElement, label: string, action: () => void, disabled = this.busy): HTMLButtonElement {
    const button = el.createEl('button', { text: label }); button.disabled = disabled;
    button.onclick = action; return button;
  }
  private renderStatus(): void {
    const status = this.contentEl.querySelector('.reka-practice-status'); if (status) status.textContent = this.status;
  }
  private render(): void {
    if (this.closed) return;
    const el = this.contentEl; el.empty(); el.addClass('reka-practice');
    el.createEl('h2', { text: 'Spoken practice' });
    el.createEl('p', { text: this.status, cls: 'reka-practice-status', attr: { role: 'status', 'aria-live': 'polite' } });
    if (this.balanceNote) el.createEl('p', { text: this.balanceNote, cls: 'reka-help' });
    const actions = el.createDiv({ cls: 'reka-actions' });
    this.button(actions, this.question ? 'Resume / refresh question' : 'Start practice', () => { void this.run(() => this.acquire()); }, this.busy || this.recording || !!this.blob);
    this.button(actions, 'Billing', () => window.open(`${SERVER}/billing`, '_blank', 'noopener'));
    this.button(actions, 'Refresh summary', () => { void this.run(() => this.refresh()); });
    const q = this.question;
    if (q) {
      el.createEl('p', { text: `${q.note_title} · ${q.concept_title}`, cls: 'reka-help' });
      el.createEl('h3', { text: q.question_text });
      if (q.scope_conflict) {
        el.createEl('p', { text: 'Another note has an unfinished question. Continue it or skip to switch.' });
        this.button(el, 'Continue this question', () => { this.noteScope = undefined; q.scope_conflict = false; this.render(); });
      }
      const controls = el.createDiv({ cls: 'reka-actions' });
      this.button(controls, 'Read aloud', () => this.speak(q.question_text), this.busy || this.recording);
      this.button(controls, 'Stop playback', () => this.speaker.stop(), false);
      this.button(controls, this.recording ? 'Stop recording' : this.blob ? 'Rerecord' : 'Record answer', () => { void this.run(() => this.recording ? this.stopRecording() : this.record()); }, this.busy || !!q.uploading || !!q.scope_conflict);
      this.button(controls, 'Submit answer', () => { void this.run(() => this.send()); }, this.busy || !this.blob || this.recording || !!q.scope_conflict);
      if (q.uploading) this.button(controls, 'Recover interrupted upload', () => { void this.run(async () => {
        if (!window.confirm('Only recover an interrupted upload. After the server recovery window, retrying may make another provider call.')) return;
        await this.plugin.api.request('POST', `${this.route()}/practice/${encodeURIComponent(q.attempt_id)}/recover-upload`, {});
        await this.acquire();
      }); });
      this.button(controls, 'Skip question' , () => { void this.run(() => this.skip()); }, this.busy || this.recording || !!q.uploading);
      if (this.recording) el.createEl('p', { text: 'Recording… Stops before five minutes. Unsent audio is discarded when you close this view.', attr: { role: 'status' } });
      if (this.preview) el.createEl('audio', { attr: { controls: '', src: this.preview } });
    }
    this.renderSpeechSettings(el);
    this.resultsEl = el.createDiv(); this.renderResults();
  }
  private renderSpeechSettings(el: HTMLElement): void {
    const details = el.createEl('details'); details.createEl('summary', { text: 'Speech settings' });
    const prefs = this.plugin.settings.speech ??= { voice: '', rate: 1, allowRemote: false };
    new Setting(details).setName('Voice').addDropdown(input => {
      input.addOption('', 'Device default');
      for (const voice of globalThis.speechSynthesis?.getVoices() ?? []) if (prefs.allowRemote || voice.localService) input.addOption(voice.voiceURI, `${voice.name} (${voice.lang})`);
      input.setValue(prefs.voice).onChange(async value => { prefs.voice = value; await this.plugin.save(); });
    });
    new Setting(details).setName('Speed').addSlider(input => input.setLimits(.5, 2, .1).setValue(prefs.rate).setDynamicTooltip().onChange(async value => { prefs.rate = value; await this.plugin.save(); }));
    new Setting(details).setName('Allow remote voices').setDesc('Remote device voices may send question and feedback text to their provider.').addToggle(input => input.setValue(prefs.allowRemote).onChange(async value => { prefs.allowRemote = value; await this.plugin.save(); this.render(); }));
  }
  private renderResults(): void {
    const el = this.resultsEl; if (!el || this.closed) return;
    el.empty(); el.createEl('h3', { text: 'Recent answers' });
    if (!this.results.size) el.createEl('p', { text: 'Accepted answers and their feedback will appear here.' });
    for (const [id, result] of [...this.results].reverse()) {
      const card = el.createEl('details'); card.createEl('summary', { text: result.completed ? `${String(result.overall)} · rating ${Number(result.rating)}` : `${result.status === 'failed' ? 'Failed' : 'Processing'} · ${String(result.blocked_reason || result.pipeline_state || result.status)}` });
      if (result.transcript) card.createEl('p', { text: String(result.transcript) });
      const feedback = String(result.feedback_spoken ?? '');
      if (feedback) { card.createEl('p', { text: feedback }); this.button(card, 'Read feedback', () => this.speak(feedback), this.recording || this.busy); }
      if (result.review) {
        const review = object(result.review); card.createEl('p', { text: `Next interval: ${Number(review.interval_days ?? 0).toFixed(1)} days` });
      }
      if (typeof result.source_path === 'string' && !result.source_path.startsWith('/') && !result.source_path.split('/').includes('..') && !/^[a-z][a-z0-9+.-]*:/i.test(result.source_path)) this.button(card, 'Open source note', () => { const file = this.app.vault.getAbstractFileByPath(String(result.source_path)); if (file instanceof TFile) void this.app.workspace.getLeaf(false).openFile(file); else new Notice('Source file is missing from this vault. Check its sync or rename.'); }, false);
      if (result.completed) {
        let evidence: unknown = [];
        try { evidence = JSON.parse(String(result.detail ?? '[]')); } catch { /* Historic details may not be structured. */ }
        for (const value of Array.isArray(evidence) ? evidence : []) {
          const point = object(value);
          card.createEl('p', { text: `${String(point.id ?? point.ID ?? '')}: ${String(point.verdict ?? point.Verdict ?? point.status ?? '')} ${String(point.evidence ?? point.Evidence ?? point.quote ?? '')}` });
        }
        for (const rubric of Array.isArray(result.rubric) ? result.rubric : []) card.createEl('p', { text: String(object(rubric).text ?? '') });
        this.button(card, 'Report a problem', () => { void this.run(async () => { await this.plugin.api.request('POST', `evaluations/${encodeURIComponent(String(result.id))}/flag`, { reason: 'other' }); this.status = 'Report saved.'; }); });
      }
      card.createEl('small', { text: id });
    }
  }
}
