import { ItemView, Notice, Platform, TFile, WorkspaceLeaf, setIcon } from 'obsidian';
import type RekaPlugin from '../../main';
import { ApiError, object, text } from '../../api/client';
import { messageOf } from '../../api/client';
import type { RemoteNote } from '../../api/models';
import { action, iconLabel } from '../ui';
import { SettingsPanel } from '../settings/tab';
import { LearningStatus } from '../library/map-view';
import { LibrarySearch, renderConnection, renderNoteLibrary, renderSyncStatus } from '../library/notes';
import { answerState, answerStatus, renderAnswer, AnswerActions, AnswerPrompt } from './answers';
import { AnswerHistory } from './history';
import { Recorder, Speaker } from '../../audio/recording';
import { PracticeSummary, renderOverview } from './overview';

export const PRACTICE_VIEW = 'reka-practice';

type Page = 'practice' | 'answers' | 'progress' | 'library' | 'notes' | 'note' | 'settings';
type PreviousPage = { page: Page; scroll: number; focus?: string };
const pageLabels: Record<Page, string> = {
  practice: 'Home', answers: 'Answers', progress: 'Progress', library: 'Library',
  notes: 'Sync and preparation', note: 'Note', settings: 'Settings',
};
type Scope = { id: string; title?: string };
interface Question {
  id: string; noteId: string; prompt: string; title: string;
  scopeConflict: boolean;
}

/**
 * PracticeView provides the primary interactive UI panel in Obsidian for spaced retrieval sessions,
 * voice recording, evaluation feedback review, note library exploration, and knowledge state inspection.
 */
export class PracticeView extends ItemView {
  private account?: string;
  private session = 0;
  private closed = true;
  private startup?: Promise<void>;
  private requestedStart?: { noteId?: string; title?: string };
  private requestedStatus?: { path: string; conceptId?: string };
  private noteDetail?: { path: string; conceptId?: string };
  private page: Page = 'practice';
  private trail: PreviousPage[] = [];
  private librarySearch: LibrarySearch = { query: '', filter: 'all' };
  private overview = true;
  private noteScope?: Scope;
  private question?: Question;
  private busy = false;
  private queueEmpty = false;
  private retryQuestion?: boolean;
  private operation = '';
  private error = '';
  private summary?: PracticeSummary;
  private showingReceipt = false;
  private refreshing = false;
  private summaryError = '';
  private notes?: RemoteNote[];
  private notesLoading = false;
  private notesError = '';
  private syncedAt: number | null = null;

  private blob?: Blob;
  private preview?: string;
  private recording = false;
  private recordingStartedAt = 0;
  private durationTimer?: ReturnType<typeof setTimeout>;
  private recordingClock?: ReturnType<typeof setInterval>;
  private waveformFrame = 0;
  private recorder = new Recorder();
  private speaker = new Speaker(() => this.updateSpeechButton(), error => new Notice(error.message), (...args) => this.plugin.speechPlayback.play(...args));

  private readonly answerActions: AnswerActions = {
    read: attempt => this.speak(`feedback:${attempt}`),
    openSource: path => { void this.openSource(path).catch(error => new Notice(messageOf(error))); },
    showLearningStatus: (path, conceptId) => this.openLearningStatus(this.localSourcePath(path), conceptId),
    chat: (id, title) => {
      this.stopPlayback();
      this.plugin.openChat({ evaluation_id: id }, title);
    },
    recover: () => this.plugin.openAiRecovery(),
    rerecord: id => {
      void this.run(async session => {
        await this.plugin.api.request('POST', `attempts/${encodeURIComponent(id)}/recording/retry`, {});
        this.binding(session);
        this.results.delete(id);
        this.latestAnswer = undefined;
        this.showingReceipt = this.overview = false;
        this.noteScope = undefined;
        this.showPage('practice');
        await this.acquire(session);
      }, 'Reopening the question…');
    },
    report: async id => {
      this.binding(this.session);
      await this.plugin.api.request('POST', `evaluations/${encodeURIComponent(id)}/flag`, { reason: 'other' });
    },
  };
  private receiptResult?: Record<string, unknown>;
  private latestAnswer?: string;
  private results = new Map<string, Record<string, unknown>>();
  private prompts = new Map<string, AnswerPrompt>();
  private historyLoading = false;
  private historyError = '';
  private pollError = '';
  private pollTimer?: ReturnType<typeof setTimeout>;

  private backButton!: HTMLButtonElement;
  private syncButton!: HTMLButtonElement;
  private settingsButton!: HTMLButtonElement;
  private vaultLabel!: HTMLElement;
  private workspaceStatus!: HTMLElement;
  private viewport!: HTMLElement;
  private setupPane!: HTMLElement;
  private practicePane!: HTMLElement;
  private learningPane!: HTMLElement;
  private learning!: LearningStatus;
  private answersPane!: HTMLElement;
  private notesPane!: HTMLElement;
  private libraryPane!: HTMLElement;
  private settingsPane!: HTMLElement;
  private settingsPanel!: SettingsPanel;
  private progress!: HTMLElement;
  private sessionBody!: HTMLElement;
  private latest!: HTMLElement;
  private history!: AnswerHistory;

  constructor(leaf: WorkspaceLeaf, private plugin: RekaPlugin) { super(leaf); }
  getViewType(): string { return PRACTICE_VIEW; }
  getDisplayText(): string { return 'Reka'; }
  getIcon(): string { return 'mic'; }

  async onOpen(): Promise<void> {
    this.closed = false;
    this.buildWorkspace();
    const doc = this.contentEl.ownerDocument;
    this.registerDomEvent(doc, 'visibilitychange', () => {
      if (doc.hidden) {
        this.stopPlayback();
        if (this.recording) void this.run(session => this.stopRecording(session));
      } else if (this.account) {
        void this.refresh();
        if (this.page === 'notes' || this.page === 'library' || this.overview || this.queueEmpty) void this.refreshNotes();
      }
    });
    this.syncPlugin();
  }

  async onClose(): Promise<void> {
    this.closed = true;
    this.resetSession();
    this.contentEl.empty();
  }

  syncPlugin(): void {
    if (this.closed) return;
    this.contentEl.dataset.rekaTheme = this.plugin.settings.appearance;
    const binding = this.plugin.restoring ? null : this.plugin.connection;
    const account = binding ? `${binding.ownerId}:${binding.vaultId}` : undefined;
    const accountChanged = account !== this.account;
    if (accountChanged) {
      const initialPage = this.account && this.page !== 'settings' ? 'practice' : this.page;
      this.resetSession();
      this.page = initialPage;
      this.account = account;
      if (binding) {
        if (!binding.connected && this.page === 'practice') this.page = 'notes';
        const session = this.session;
        this.startup = this.run(current => this.acquire(current, true), 'Looking for your last question…');
        void this.refresh();
        void this.loadHistory(session).then(() => this.poll(session));
      }
    }
    this.updateNavigation();
    if (this.page === 'settings') this.settingsPanel.sync();
    if (!this.account) {
      if (this.page !== 'settings') this.replacePreservingFocus(this.setupPane, () => renderConnection(this.setupPane, this.plugin));
      return;
    }
    const published = this.plugin.settings.lastSyncedAt;
    const changed = published !== this.syncedAt;
    this.syncedAt = published;
    if (changed) this.learning.invalidate();
    if (this.page === 'notes' || this.page === 'library') {
      this.renderNotePages();
      if ((!this.notes && !this.notesError) || changed) void this.refreshNotes();
    } else if (changed && this.queueEmpty) {
      void this.refreshNotes();
    }
    if (this.requestedStatus) {
      const { path, conceptId } = this.requestedStatus;
      this.openLearningStatus(path, conceptId);
    } else if (this.page === 'progress' && accountChanged) {
      this.learning.show();
    }
    if (this.requestedStart) {
      const { noteId, title } = this.requestedStart;
      this.requestedStart = undefined;
      void this.startPractice(noteId, title);
    }
  }

  refreshAfterRecovery(): void {
    if (this.closed || !this.account) return;
    if (this.page === 'notes' || this.page === 'library' || this.overview) void this.refreshNotes();
    this.learning.invalidate();
  }

  openOverview(): void {
    this.requestedStart = this.requestedStatus = undefined;
    if (this.recording || (this.busy && this.question)) {
      this.showPage('practice');
      return;
    }
    const moveFocus = !this.overview && this.practicePane.contains(this.contentEl.ownerDocument.activeElement);
    if (this.page === 'practice') this.stopPlayback();
    this.overview = true;
    this.showPage('practice');
    this.viewport.scrollTop = 0;
    if (moveFocus) this.sessionBody.querySelector<HTMLButtonElement>('.mod-cta:not(:disabled)')?.focus();
  }

  openNotes(): void {
    this.requestedStart = this.requestedStatus = undefined;
    this.showPage('notes', true);
  }

  openProgress(): void {
    this.requestedStart = this.requestedStatus = undefined;
    this.showPage('progress', true);
  }

  openLearningStatus(path: string, conceptId?: string): void {
    this.requestedStart = undefined;
    if (this.recording || (this.busy && this.question)) return;
    if (!this.account) {
      this.requestedStatus = { path, conceptId };
      return;
    }
    this.requestedStatus = undefined;
    this.noteDetail = { path, conceptId };
    this.showPage('note', true);
  }

  async startPractice(noteId?: string, title?: string): Promise<void> {
    this.requestedStatus = undefined;
    if (this.plugin.restoring) {
      this.requestedStart = { noteId, title };
      return;
    }
    if (!this.account) return;
    const session = this.session;
    await this.startup;
    if (!this.isCurrent(session) || this.recording || this.busy) return;
    const doc = this.contentEl.ownerDocument;
    const fromOverview = this.overview;
    const moveFocus = fromOverview && this.sessionBody.contains(doc.activeElement);
    this.overview = false;
    this.showingReceipt = false;
    this.noteScope = noteId ? { id: noteId, title } : undefined;
    this.showPage('practice');
    if (fromOverview) this.viewport.scrollTop = 0;
    if (this.question) {
      this.question.scopeConflict = !!noteId && this.question.noteId !== noteId;
      this.renderPractice();
    } else {
      await this.requestQuestion();
    }
    if (moveFocus && this.page === 'practice' && !this.overview && doc.activeElement === doc.body) {
      this.sessionBody.querySelector<HTMLButtonElement>('.mod-cta:not(:disabled)')?.focus({ preventScroll: true });
    }
  }

  private buildWorkspace(): void {
    const el = this.contentEl;
    el.empty();
    el.addClass('reka-practice');
    el.dataset.rekaTheme = this.plugin.settings.appearance;
    const shell = el.createDiv({ cls: 'reka-shell' });
    const header = shell.createEl('header', { cls: 'reka-workspace-header' });
    const context = header.createDiv({ cls: 'reka-workspace-context' });
    this.backButton = action(context, 'Back', () => this.goBack(), { icon: 'arrow-left' });
    const identity = context.createDiv({ cls: 'reka-workspace-identity' });
    identity.createEl('strong', { text: 'Reka' });
    this.vaultLabel = identity.createSpan({ cls: 'reka-workspace-vault' });
    const actions = header.createDiv({ cls: 'reka-workspace-actions' });
    this.syncButton = action(actions, 'Sync now', () => this.plugin.syncNow(), { icon: 'refresh-cw', focus: 'workspace-sync' });
    this.settingsButton = action(actions, 'Settings', () => this.showPage('settings', true), { icon: 'settings-2', focus: 'workspace-settings' });
    for (const [button, label] of [[this.syncButton, 'Sync now'], [this.settingsButton, 'Settings']] as const) {
      button.setAttribute('aria-label', label);
      button.title = label;
    }
    this.workspaceStatus = header.createEl('p', { cls: 'reka-workspace-status', attr: { role: 'status' } });
    this.viewport = shell.createEl('main', { cls: 'reka-viewport', attr: { tabindex: '-1' } });
    this.registerDomEvent(el, 'keydown', event => {
      if (this.page !== 'practice' || !this.account || this.busy || event.defaultPrevented || event.repeat ||
          event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || event.isComposing) return;
      const target = event.target;
      if (!(target instanceof HTMLElement) || target.closest('input, textarea, select, audio, [contenteditable="true"]')) return;
      if (event.key === 'Escape' && !this.overview) {
        event.preventDefault();
        if (this.recording) this.cancelRecording();
        else this.openOverview();
      } else if (event.key === ' ' && !target.closest('button, a, summary')) {
        const primary = this.sessionBody.querySelector<HTMLButtonElement>('.mod-cta:not(:disabled)');
        if (primary) { event.preventDefault(); primary.click(); }
      }
    });
    this.setupPane = this.viewport.createDiv({ cls: 'reka-pane reka-setup-pane' });
    this.practicePane = this.viewport.createDiv({ cls: 'reka-pane reka-practice-pane' });
    this.learningPane = this.viewport.createDiv({ cls: 'reka-pane reka-learning-pane' });
    this.answersPane = this.viewport.createDiv({ cls: 'reka-pane reka-answers-pane' });
    this.notesPane = this.viewport.createDiv({ cls: 'reka-pane reka-notes-pane' });
    this.libraryPane = this.viewport.createDiv({ cls: 'reka-pane reka-library' });
    this.settingsPane = this.viewport.createDiv({ cls: 'reka-pane reka-workspace-settings' });
    this.settingsPanel = new SettingsPanel(this.settingsPane, this.plugin, 'Settings');
    this.progress = this.practicePane.createDiv({ cls: 'reka-progress' });
    this.sessionBody = this.practicePane.createDiv({ cls: 'reka-session-body' });
    this.latest = this.practicePane.createEl('footer', { cls: 'reka-latest-answer' });
    this.latest.hidden = true;
    this.history = new AnswerHistory(this.answersPane, {
      practice: () => this.openOverview(),
      reload: () => { void this.loadHistory(this.session); },
      stopReading: () => this.speaker.stop(),
      ...this.answerActions,
    });
    this.learning = new LearningStatus(this.learningPane, this.plugin, {
      chat: (id, title) => this.plugin.openChat({ concept_id: id }, title),
      startPractice: () => { void this.startPractice(); },
      practice: (id, title) => { void this.startPractice(id, title); },
      openNote: path => { void this.openSource(path).catch(error => new Notice(messageOf(error))); },
      showNote: (path, conceptId) => this.openLearningStatus(path, conceptId),
      syncStatus: () => this.openNotes(),
    });
    this.updateNavigation();
  }

  private updateNavigation(): void {
    const locked = this.recording || (this.busy && !!this.question);
    this.backButton.hidden = this.page === 'practice' || (!this.account && this.page !== 'settings');
    const previous = this.trail.at(-1)?.page ?? 'practice';
    const backLabel = `Back to ${previous === 'practice' && !this.overview ? 'practice' : pageLabels[previous]}`;
    this.backButton.setAttribute('aria-label', backLabel);
    this.backButton.title = backLabel;
    this.backButton.disabled = locked;
    const vault = this.plugin.app.vault.getName();
    this.vaultLabel.setText(vault);
    this.vaultLabel.title = vault;
    this.syncButton.hidden = !this.account;
    this.syncButton.disabled = locked || this.plugin.busy;
    const syncLabel = this.plugin.busy ? 'Syncing…' : 'Sync now';
    this.syncButton.lastElementChild!.textContent = syncLabel;
    this.syncButton.setAttribute('aria-label', syncLabel);
    this.syncButton.title = syncLabel;
    this.settingsButton.disabled = locked || this.page === 'settings';
    this.setupPane.hidden = !!this.account || this.page === 'settings';
    this.practicePane.hidden = !this.account || this.page !== 'practice';
    this.learningPane.hidden = !this.account || (this.page !== 'progress' && this.page !== 'note');
    this.answersPane.hidden = !this.account || this.page !== 'answers';
    this.notesPane.hidden = !this.account || this.page !== 'notes';
    this.libraryPane.hidden = !this.account || this.page !== 'library';
    this.settingsPane.hidden = this.page !== 'settings';
    this.workspaceStatus.hidden = !this.account || this.page === 'notes' || this.page === 'settings' || !this.plugin.status;
    if (this.workspaceStatus.textContent !== this.plugin.status) this.workspaceStatus.textContent = this.plugin.status;
  }

  private showPage(page: Page, moveFocus = false): void {
    if (page !== this.page && page !== 'practice' && (this.recording || (this.busy && this.question))) return;
    if (page !== this.page) {
      const previous = this.trail.findIndex(entry => entry.page === page);
      if (previous >= 0) { this.restorePage(previous, moveFocus); return; }
      if (page === 'practice') this.trail = [];
      else {
        const active = this.contentEl.ownerDocument.activeElement;
        this.trail.push({ page: this.page, scroll: this.viewport.scrollTop,
          focus: active instanceof HTMLElement && this.contentEl.contains(active) ? active.dataset.rekaFocus : undefined });
      }
      this.changePage(page);
    }
    this.renderPage();
    if (moveFocus) this.focusPage();
  }

  private changePage(page: Page): void {
    this.stopPlayback();
    this.page = page;
    this.viewport.scrollTop = 0;
  }

  private goBack(): void {
    if (this.backButton.disabled) return;
    if (this.trail.length) this.restorePage(this.trail.length - 1, true);
    else this.openOverview();
  }

  private restorePage(index: number, moveFocus: boolean): void {
    const [previous] = this.trail.splice(index);
    this.changePage(previous!.page);
    this.renderPage();
    this.viewport.scrollTop = previous!.scroll;
    if (moveFocus) {
      const target = Array.from(this.contentEl.querySelectorAll<HTMLElement>('[data-reka-focus]:not(:disabled)'))
        .find(element => element.dataset.rekaFocus === previous!.focus && !element.closest('[hidden]'));
      if (target) target.focus({ preventScroll: true });
      else this.focusPage();
    }
  }

  private focusPage(): void {
    const concept = this.page === 'note' && this.learningPane.querySelector<HTMLElement>('[data-focused="true"] summary');
    if (concept) { concept.focus(); return; }
    const heading = this.viewport.querySelector<HTMLElement>('.reka-pane:not([hidden]) h2');
    if (!heading) return;
    heading.tabIndex = -1;
    heading.focus({ preventScroll: true });
  }

  private renderPage(): void {
    this.updateNavigation();
    if (this.page === 'settings') { this.settingsPanel.sync(); return; }
    if (!this.account) {
      this.replacePreservingFocus(this.setupPane, () => renderConnection(this.setupPane, this.plugin));
      return;
    }
    if (this.page === 'answers') this.renderAnswers();
    if (this.page === 'progress') this.learning.show();
    if (this.page === 'note') this.learning.show(this.noteDetail);
    if (this.page === 'practice') {
      this.renderPractice();
      void this.refresh();
    }
    if (this.page === 'notes' || this.page === 'library') {
      this.renderNotePages();
      void this.refreshNotes();
    }
  }

  private resetSession(): void {
    this.session++;
    this.cleanup();
    this.recorder = new Recorder();
    this.learning.reset();
    this.page = 'practice';
    this.trail = [];
    this.noteDetail = undefined;
    this.librarySearch = { query: '', filter: 'all' };
    clearTimeout(this.pollTimer);
    this.pollTimer = undefined;
    this.startup = undefined;
    this.overview = true;
    this.noteScope = undefined;
    this.question = undefined;
    this.busy = false;
    this.queueEmpty = false;
    this.retryQuestion = undefined;
    this.operation = this.error = '';
    this.summary = undefined;
    this.showingReceipt = false;
    this.summaryError = '';
    this.refreshing = false;
    this.notes = undefined;
    this.notesLoading = false;
    this.notesError = '';
    this.syncedAt = null;
    this.latestAnswer = undefined;
    this.results.clear();
    this.prompts.clear();
    this.history.reset();
    this.historyLoading = false;
    this.historyError = this.pollError = '';
    for (const element of [this.progress, this.sessionBody, this.latest, this.notesPane, this.libraryPane]) element.empty();
    this.latest.hidden = true;
  }

  private isCurrent(session: number): boolean {
    const binding = this.plugin.connection;
    return !this.closed && session === this.session && !!binding && this.account === `${binding.ownerId}:${binding.vaultId}`;
  }

  private binding(session: number) {
    if (!this.isCurrent(session)) throw new Error('This vault connection changed. Open Reka again to continue.');
    return this.plugin.connection!;
  }

  private route(session: number): string {
    return `vaults/${encodeURIComponent(this.binding(session).vaultId)}`;
  }

  private ids(): string[] { return this.plugin.settings.practiceAttempts?.[this.account ?? ''] ?? []; }

  private async saveAttempts(ids: string[], session: number): Promise<void> {
    this.binding(session);
    this.plugin.settings.practiceAttempts ??= {};
    this.plugin.settings.practiceAttempts[this.account!] = ids.slice(-50);
    await this.plugin.save();
  }

  private async run(work: (session: number) => Promise<void>, label = ''): Promise<void> {
    const session = this.session;
    if (this.busy || !this.isCurrent(session)) return;
    const active = this.contentEl.ownerDocument.activeElement;
    const restore = this.sessionBody.contains(active);
    this.busy = true;
    this.operation = label;
    this.error = '';
    this.updateNavigation();
    this.renderPractice();
    try {
      await work(session);
    } catch (error) {
      if (this.isCurrent(session)) this.error = messageOf(error);
    } finally {
      if (this.isCurrent(session)) {
        this.operation = '';
        this.busy = false;
        this.updateNavigation();
        this.renderPractice();
        if (restore && this.page === 'practice' && this.contentEl.ownerDocument.activeElement === this.contentEl.ownerDocument.body) {
          this.sessionBody.querySelector<HTMLButtonElement>('.mod-cta:not(:disabled)')?.focus({ preventScroll: true });
        }
      }
    }
  }

  private requestQuestion(): Promise<void> {
    return this.run(session => this.acquire(session), 'Loading a question…');
  }

  private async acquire(session: number, observe = false): Promise<void> {
    this.speaker.stop();
    this.retryQuestion = observe;
    const route = this.route(session);
    let data: Record<string, unknown>;
    try {
      data = observe
        ? await this.plugin.api.request('GET', `${route}/practice/pending`)
        : await this.plugin.api.request('POST', `${route}/practice/acquire`, this.noteScope ? { note_ids: [this.noteScope.id] } : {});
    } catch (error) {
      if (!(error instanceof ApiError) || error.status !== 409 || !error.data?.scope_conflict) throw error;
      data = error.data;
    }
    this.binding(session);
    this.question = data.done === true ? undefined : {
      id: text(data.attempt_id),
      noteId: text(data.note_id),
      prompt: text(data.question_text),
      title: String(data.note_title || data.concept_title || ''),
      scopeConflict: data.scope_conflict === true,
    };
    this.queueEmpty = data.done === true && !observe;
    this.retryQuestion = undefined;
    if (this.question) {
      const { id, title, prompt } = this.question;
      this.prompts.set(id, { title, question: prompt, conceptId: typeof data.concept_id === 'string' ? data.concept_id : undefined });
      await this.saveAttempts([...this.ids().filter(value => value !== id), id], session);
    }
    if (this.queueEmpty) void this.refreshNotes();
  }

  private async refresh(): Promise<void> {
    const session = this.session;
    if (this.refreshing || !this.isCurrent(session)) return;
    this.refreshing = true;
    if (!this.notes && !this.notesError) void this.refreshNotes();
    try {
      const data = await this.plugin.api.request('GET', `${this.route(session)}/practice/summary`);
      if (!this.isCurrent(session)) return;
      this.summary = { available: Number(data.total_available ?? 0), reviewed: Number(data.reviewed_today ?? 0),
        nextDue: Number(data.next_due_at ?? 0) };
      this.summaryError = '';
    } catch (error) {
      if (this.isCurrent(session)) this.summaryError = messageOf(error);
    } finally {
      if (this.isCurrent(session)) {
        this.refreshing = false;
        if (this.overview || (this.queueEmpty && !this.busy)) this.renderPractice();
        else this.renderProgress();
      }
    }
  }

  private async refreshNotes(): Promise<void> {
    const session = this.session;
    if (this.notesLoading || !this.isCurrent(session)) return;
    const published = this.syncedAt;
    this.notesLoading = true;
    this.notesError = '';
    this.renderNotePages();
    try {
      const notes = await this.plugin.api.notes(this.binding(session).vaultId);
      this.binding(session);
      this.notes = notes;
    } catch (error) {
      if (this.isCurrent(session)) this.notesError = messageOf(error);
    } finally {
      if (this.isCurrent(session)) {
        this.notesLoading = false;
        if (published !== this.syncedAt) void this.refreshNotes();
        else {
          this.renderNotePages();
          if (this.page === 'practice' && (this.overview || (this.queueEmpty && !this.busy))) this.renderPractice();
        }
      }
    }
  }

  private async loadHistory(session: number): Promise<void> {
    if (!this.isCurrent(session) || this.historyLoading) return;
    this.historyLoading = true;
    this.historyError = '';
    this.renderAnswers();
    try {
      const history = await this.plugin.api.request('GET', `${this.route(session)}/practice/history?limit=20`);
      this.binding(session);
      const ids = new Set<string>();
      for (const raw of Array.isArray(history.reviews) ? [...history.reviews].reverse() : []) {
        const item = object(raw);
        if (typeof item.attempt_id !== 'string') continue;
        ids.add(item.attempt_id);
        if (!this.prompts.has(item.attempt_id)) {
          this.prompts.set(item.attempt_id, { title: String(item.note_title ?? ''), question: String(item.question_text ?? ''),
            conceptId: typeof item.concept_id === 'string' ? item.concept_id : undefined });
        }
      }
      for (const id of this.ids()) {
        ids.delete(id);
        ids.add(id);
      }
      if (ids.size) await this.saveAttempts([...ids], session);
    } catch (error) {
      if (this.isCurrent(session)) this.historyError = messageOf(error);
    } finally {
      if (this.isCurrent(session)) {
        this.historyLoading = false;
        this.renderAnswers();
      }
    }
  }

  private async poll(session: number): Promise<void> {
    if (!this.isCurrent(session)) return;
    const previousAnswers = this.homeAnswerSummary();
    let completed = false;
    try {
      for (const id of this.ids().slice(-20).reverse()) {
        if (!this.isCurrent(session)) return;
        if (this.results.get(id)?.completed) continue;
        const status = await this.plugin.api.request('GET', `attempts/${encodeURIComponent(id)}/status?wait=0`);
        this.binding(session);
        if (status.status === 'completed') {
          const result = await this.plugin.api.request('GET', `attempts/${encodeURIComponent(id)}/evaluation`);
          this.binding(session);
          this.results.set(id, { ...result, completed: true });
          completed = true;
        } else if (['skipped', 'cancelled', 'awaiting_input'].includes(String(status.pipeline_state))) {
          if (id !== this.latestAnswer) this.results.delete(id);
        } else {
          const previous = this.results.get(id);
          if (!previous || ['status', 'pipeline_state', 'blocked_reason', 'transcript', 'can_rerecord'].some(key => previous[key] !== status[key])) {
            this.results.set(id, status);
          }
        }
      }
      this.pollError = '';
    } catch (error) {
      if (this.isCurrent(session)) this.pollError = messageOf(error);
    } finally {
      if (this.isCurrent(session)) {
        this.pollTimer = setTimeout(() => { void this.poll(session); }, 5000);
        if (completed) {
          this.learning.invalidate();
          if (this.page === 'practice') void this.refresh();
        }
        if (this.showingReceipt && !this.overview) this.updateReceipt();
        this.renderLatestAnswer();
        if (this.page === 'answers') this.renderAnswers();
        if (this.page === 'practice' && this.overview && previousAnswers !== this.homeAnswerSummary()) this.renderPractice();
      }
    }
  }

  private stopPlayback(): void {
    this.speaker.stop();
    this.practicePane.querySelector('audio')?.pause();
  }

  private cleanup(): void {
    this.speaker.stop();
    this.recorder.cancel();
    this.recording = false;
    clearTimeout(this.durationTimer);
    clearInterval(this.recordingClock);
    cancelAnimationFrame(this.waveformFrame);
    if (this.preview) URL.revokeObjectURL(this.preview);
    this.preview = undefined;
    this.blob = undefined;
  }

  private async record(session: number): Promise<void> {
    this.stopPlayback();
    const recorder = this.recorder;
    try { await recorder.start(); }
    catch (error) {
      if (error instanceof DOMException && error.name === 'NotAllowedError') throw new Error('Allow microphone access for Obsidian in your device settings, then try recording again.');
      if (error instanceof DOMException && error.name === 'NotFoundError') throw new Error('Connect a microphone, then try recording again.');
      throw error;
    }
    if (!this.isCurrent(session)) { recorder.cancel(); return; }
    if (this.contentEl.ownerDocument.hidden) {
      recorder.cancel();
      throw new Error('Keep Reka visible while recording.');
    }
    recorder.startMeter();
    this.recording = true;
    this.recordingStartedAt = Date.now();
    if (this.preview) URL.revokeObjectURL(this.preview);
    this.preview = undefined;
    this.blob = undefined;
    this.durationTimer = setTimeout(() => { void this.run(current => this.stopRecording(current)); }, 295_000);
  }

  private async stopRecording(session: number): Promise<void> {
    clearTimeout(this.durationTimer);
    try {
      const blob = await this.recorder.stop();
      if (!this.isCurrent(session)) return;
      if (!blob.size || blob.size > 32 * 1024 * 1024) throw new Error('The recording was empty or too large. Try a shorter answer.');
      this.blob = blob;
      this.preview = URL.createObjectURL(blob);
    } finally {
      if (this.isCurrent(session)) this.recording = false;
    }
  }

  private async send(session: number): Promise<void> {
    const question = this.question, blob = this.blob;
    if (!question || !blob) return;
    const id = question.id;
    const route = `attempts/${encodeURIComponent(id)}`;
    await this.saveAttempts([...this.ids().filter(value => value !== id), id], session);
    this.binding(session);
    let submitted: Record<string, unknown>;
    try {
      submitted = await this.plugin.api.uploadRecording(route, blob);
    } catch (error) {
      this.binding(session);
      const status = await this.plugin.api.request('GET', `${route}/status?wait=0`).catch(() => null);
      if (!status || !['received', 'transcribing', 'transcribed', 'evaluating', 'evaluated', 'failed'].includes(String(status.pipeline_state))) throw error;
      submitted = status;
    }
    this.binding(session);
    this.cleanup();
    this.latestAnswer = id;
    const current = this.results.get(id);
    if (!current || current.pipeline_state === 'awaiting_input') this.results.set(id, submitted);
    this.question = undefined;
    this.showingReceipt = true;
    void this.refresh();
  }

  private async skip(session: number): Promise<void> {
    if (!this.question) return;
    await this.plugin.api.request('POST', `${this.route(session)}/practice/${encodeURIComponent(this.question.id)}/skip`, {});
    this.binding(session);
    this.cleanup();
    this.question = undefined;
    await this.acquire(session);
    if (this.isCurrent(session)) void this.refresh();
  }

  private renderProgress(): void {
    this.progress.empty();
    this.progress.hidden = this.overview;
    if (this.overview) return;
    action(this.progress, 'Home', () => this.openOverview(), {
      icon: 'arrow-left', disabled: this.recording || this.busy,
    }).setAttribute('aria-label', 'Back to Reka home');
    const summary = this.progress.createDiv({ cls: 'reka-session-summary' });
    const scope = this.noteScope?.title || (this.noteScope ? 'Current note' : this.plugin.connection?.localName);
    if (scope) iconLabel(summary, scope, this.noteScope ? 'file-text' : 'folder');
    if (this.summary && !this.noteScope) {
      const { available, reviewed } = this.summary;
      summary.createEl('p', { cls: 'reka-queue-count', text: reviewed ? `${available} available · ${reviewed} reviewed today` : `${available} available` });
    } else if (this.summaryError && !this.noteScope) {
      action(summary, 'Refresh practice count', () => { void this.refresh(); });
    }
  }

  private renderPractice(): void {
    this.practicePane.dataset.practiceMode = this.overview ? 'overview' : 'session';
    this.renderProgress();
    this.renderLatestAnswer();
    clearInterval(this.recordingClock);
    cancelAnimationFrame(this.waveformFrame);
    this.replacePreservingFocus(this.sessionBody, () => {
      if (this.overview) {
        renderOverview(this.sessionBody, {
          summary: this.summary,
          error: this.summaryError,
          librarySummary: this.homeLibrarySummary(),
          answersSummary: this.homeAnswerSummary(),
          library: () => this.showPage('library', true),
          answers: () => this.showPage('answers', true),
          syncStatus: () => this.openNotes(),
          question: this.question?.title,
          hasQuestion: !!this.question,
          hasRecording: !!this.blob,
          working: this.busy,
          start: () => { void this.startPractice(this.question ? this.noteScope?.id : undefined, this.question ? this.noteScope?.title : undefined); },
          progress: () => this.openProgress(),
        });
      } else if (this.showingReceipt && this.latestAnswer) this.renderReceipt(this.latestAnswer);
      else if (this.question) this.renderQuestion(this.question);
      else this.renderEmpty();
    });
  }

  private renderReceipt(id: string): void {
    const panel = this.sessionBody.createEl('section', { cls: 'reka-receipt' });
    this.receiptResult = undefined;
    const actions = panel.createDiv({ cls: 'reka-actions' });
    action(actions, 'Next question', () => {
      this.showingReceipt = false;
      void this.requestQuestion();
    }, { primary: true, icon: 'arrow-right', focus: 'next' });
    action(actions, 'View answer', () => {
      this.showPage('answers');
      this.history.open(id);
    }, { icon: 'message-square', focus: 'answer' });
    const card = panel.createEl('details', { cls: 'reka-answer' });
    card.open = true;
    this.updateReceipt();
  }

  private updateReceipt(): void {
    if (!this.latestAnswer) return;
    const result = this.results.get(this.latestAnswer);
    const card = this.sessionBody.querySelector<HTMLDetailsElement>('.reka-receipt .reka-answer');
    if (!card || !result || this.receiptResult === result) return;
    renderAnswer(card, this.latestAnswer, result, this.prompts.get(this.latestAnswer), this.answerActions);
    this.receiptResult = result;
  }

  private cancelRecording(): void {
    if (!this.recording || this.busy) return;
    this.cleanup();
    this.recorder = new Recorder();
    this.updateNavigation();
    this.renderPractice();
    this.sessionBody.querySelector<HTMLButtonElement>('[data-reka-focus="record"]')?.focus();
  }

  private renderEmpty(): void {
    const panel = this.sessionBody.createEl('section', { cls: 'reka-centered reka-empty' });
    setIcon(panel.createSpan({ cls: 'reka-state-mark', attr: { 'aria-hidden': 'true' } }), this.operation ? 'hourglass' : this.queueEmpty ? 'book-check' : 'book-open');
    const heading = (value: string) => panel.createEl('h2', { text: value });
    const description = (value: string) => panel.createEl('p', { cls: 'reka-help', text: value });
    const controls = panel.createDiv({ cls: 'reka-actions' });
    const retry = () => { void this.run(session => this.acquire(session, this.retryQuestion), 'Loading a question…'); };
    const manage = () => this.showPage('notes', true);
    if (this.operation) {
      heading(this.operation).setAttribute('role', 'status');
    } else if (this.retryQuestion !== undefined) {
      heading('Couldn’t load a question');
      if (this.error) description(this.error);
      action(controls, 'Try again', retry, { primary: true, focus: 'next' });
    } else if (!this.queueEmpty) {
      heading('Ready to practice?');
      description('Recall an idea from your notes and answer aloud.');
      action(controls, 'Get a question', retry, { primary: true, icon: 'mic', focus: 'next' });
    } else {
      const notes = this.notes?.filter(note => note.lifecycle === 'active' && (!this.noteScope || this.noteScope.id === note.id));
      const preparing = notes?.some(note => note.enrolled && note.extractionState === 'pending');
      const failed = notes?.some(note => note.enrolled && note.extractionState === 'failed');
      const nextDue = new Date(this.summary?.nextDue ?? 0);
      const hasNextReview = !this.noteScope && nextDue.getTime() > Date.now();
      if (this.notesLoading && !this.notes) {
        heading('Checking your notes…').setAttribute('role', 'status');
      } else if (preparing) {
        heading('Preparing questions');
        description('Reka is processing your published notes. Check again in a moment.');
      } else if (failed) {
        heading('Some notes need attention');
        description('Question preparation failed for a published note. Retry preparation in Sync and preparation.');
        action(controls, 'Sync and preparation', manage, { primary: true, focus: 'next' });
      } else if (notes && !notes.length && !this.noteScope) {
        heading('Start with a note');
        description('Add a Markdown note to your vault and sync it to prepare your first questions.');
        action(controls, 'Sync and preparation', manage, { primary: true, icon: 'folder', focus: 'next' });
      } else if (this.noteScope) {
        heading('No questions for this note');
        description('You can check this note again or practice the rest of your vault.');
        action(controls, 'Practice this vault', () => { void this.startPractice(); }, { primary: true, focus: 'next' });
      } else if (hasNextReview || (this.summary?.reviewed ?? 0) > 0) {
        heading('You’re caught up');
        if (hasNextReview) description(`Next review ${nextDue.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })}.`);
        action(controls, 'View progress', () => this.openProgress(), { primary: true, icon: 'chart-no-axes-column', focus: 'next' });
      } else {
        heading('No questions available yet');
        description(this.notesError ? 'Couldn’t check the status of your published notes.' : 'Check again or choose more notes to practice.');
      }
      if (!this.notesLoading || this.notes) {
        const hasPrimary = !!controls.firstElementChild;
        action(controls, 'Check for questions', retry, { primary: !hasPrimary, focus: hasPrimary ? 'check' : 'next' });
        if (!hasPrimary && !this.noteScope && !hasNextReview) action(controls, 'Sync and preparation', manage, { focus: 'notes' });
      }
    }
    panel.append(controls);
  }

  private renderQuestion(question: Question): void {
    const panel = this.sessionBody.createEl('section', { cls: 'reka-centered reka-question' });
    panel.dataset.audioState = this.recording ? 'recording' : this.blob ? 'preview' : 'prompt';
    if (question.title) iconLabel(panel, question.title, 'file-text');
    panel.createEl('h2', { cls: 'reka-prompt', text: question.prompt });
    if (question.scopeConflict) panel.createEl('p', { cls: 'reka-help', text: 'You have an unfinished question from another note.' });

    const response = panel.createDiv({ cls: 'reka-response' });
    if (this.recording) this.renderRecording(response);
    if (this.preview && !this.busy) {
      const preview = response.createDiv({ cls: 'reka-audio-preview' });
      iconLabel(preview, 'Recording ready', 'audio-lines');
      const audio = preview.createEl('audio', { attr: { controls: '', preload: 'none', src: this.preview, 'aria-label': 'Preview your recorded answer' } });
      audio.onplay = () => this.speaker.stop();
    }
    if (this.operation || this.error) {
      response.createEl('p', { cls: this.error ? 'reka-inline-error' : 'reka-stage-loader', text: this.error || this.operation, attr: { role: 'status' } });
    }
    const controls = response.createDiv({ cls: 'reka-actions reka-answer-actions' });
    if (question.scopeConflict) {
      action(controls, 'Continue this question', () => {
        this.noteScope = undefined;
        question.scopeConflict = false;
        this.renderPractice();
      }, { primary: true, disabled: this.busy, focus: 'record' });
      action(controls, 'Skip and switch', () => { void this.run(session => this.skip(session), 'Loading the next question…'); }, { disabled: this.busy });
    } else {
      const label = this.recording ? 'Stop recording' : this.blob ? 'Submit answer' : 'Record answer';
      const button = action(controls, label, () => {
        if (this.recording) void this.run(session => this.stopRecording(session));
        else if (this.blob) void this.run(session => this.send(session), 'Uploading your recording…');
        else void this.run(session => this.record(session), 'Opening your microphone…');
      }, { primary: true, icon: this.recording ? 'square' : this.blob ? 'arrow-up' : 'mic', disabled: this.busy, focus: 'record' });
      button.addClass('reka-voice-action');
      if (this.recording) {
        button.addClass('reka-stop');
        action(controls, 'Cancel recording', () => this.cancelRecording(), { disabled: this.busy, focus: 'cancel' });
      }
      if (this.blob) {
        action(controls, 'Rerecord', () => { void this.run(session => this.record(session), 'Opening your microphone…'); }, { disabled: this.busy, focus: 'rerecord' });
      }
    }
    if (!this.recording) {
      const tools = panel.createDiv({ cls: 'reka-actions reka-question-tools' });

      const read = action(tools, 'Read aloud', () => {
        if (this.speaker.isPlaying(`question:${question.id}`)) this.speaker.stop();
        else {
          this.practicePane.querySelector('audio')?.pause();
          this.speak(`question:${question.id}`);
        }
      }, { icon: 'volume-2', disabled: this.busy, focus: 'read' });
      read.addClass('reka-read-question');
      this.updateSpeechButton();
      if (!question.scopeConflict) {
        action(tools, this.blob ? 'Discard and skip' : 'Skip', () => { void this.run(session => this.skip(session), 'Loading the next question…'); },
          { icon: 'skip-forward', disabled: this.busy, focus: 'skip' });
      }
    }
  }

  private renderRecording(parent: HTMLElement): void {
    const state = parent.createDiv({ cls: 'reka-recording' });
    state.createEl('strong', { cls: 'reka-recording-label', text: 'Recording', attr: { role: 'status' } });
    const clock = state.createSpan({ cls: 'reka-recording-clock', attr: { 'aria-hidden': 'true' } });
    const canvas = state.createEl('canvas', { cls: 'reka-oscilloscope', attr: { 'aria-hidden': 'true' } });
    const hint = state.createEl('span', { cls: 'reka-meter-hint', attr: { role: 'status' } });
    const reduced = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    const context = canvas.getContext('2d');
    const style = getComputedStyle(state);
    const normal = style.getPropertyValue('--reka-accent');
    const warning = style.getPropertyValue('--reka-warn');
    let quietSince = Date.now();
    const draw = () => {
      if (!context) return;
      const width = Math.max(1, canvas.clientWidth), height = Math.max(1, canvas.clientHeight);
      const scale = window.devicePixelRatio || 1;
      if (canvas.width !== Math.round(width * scale) || canvas.height !== Math.round(height * scale)) {
        canvas.width = Math.round(width * scale);
        canvas.height = Math.round(height * scale);
      }
      context.setTransform(scale, 0, 0, scale, 0, 0);
      context.clearRect(0, 0, width, height);
      const samples = this.recorder.waveform();
      if (!samples) { hint.textContent = ''; quietSince = Date.now(); return; }
      const bars = 32;
      const step = width / bars;
      let peak = 0;
      const levels = Array.from({ length: bars }, (_, index) => {
        let level = 0;
        for (let i = Math.floor(index * samples.length / bars); i < Math.floor((index + 1) * samples.length / bars); i++) {
          level = Math.max(level, Math.abs(samples[i]!));
        }
        peak = Math.max(peak, level);
        return level;
      });
      if (peak > .006) quietSince = Date.now();
      const message = Date.now() - quietSince > 4000 ? 'Microphone is quiet. Try speaking closer.' : peak > .9 ? 'Try moving a little farther from the microphone.' : '';
      if (hint.textContent !== message) hint.textContent = message;
      context.fillStyle = peak > .9 ? warning : normal;
      levels.forEach((level, index) => {
        const bar = Math.max(2, Math.min(1, level * 2.5) * height);
        context.fillRect(index * step + step * .22, (height - bar) / 2, step * .56, bar);
      });
    };
    const tick = () => {
      const seconds = Math.max(0, Math.floor((Date.now() - this.recordingStartedAt) / 1000));
      clock.textContent = `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, '0')}`;
    };
    tick();
    this.recordingClock = setInterval(() => { tick(); if (reduced) draw(); }, 1000);
    draw();
    if (!reduced) {
      let last = 0;
      const frame = (time: number) => {
        if (time - last >= 50) { last = time; draw(); }
        this.waveformFrame = requestAnimationFrame(frame);
      };
      this.waveformFrame = requestAnimationFrame(frame);
    }
  }

  private updateSpeechButton(): void {
    const button = this.practicePane?.querySelector('.reka-read-question');
    const label = button?.lastElementChild;
    if (!button || !label || !this.question) return;
    const playing = this.speaker.isPlaying(`question:${this.question.id}`);
    label.textContent = playing ? 'Stop playback' : 'Read aloud';
    button.setAttribute('aria-pressed', String(playing));
  }

  private speak(value: string): void {
    if (this.speaker.isPlaying(value)) { this.speaker.stop(); return; }
    const preferences = this.plugin.settings.speech;
    try {
      this.speaker.speak(value, preferences?.rate ?? 1);
    } catch (error) {
      new Notice(messageOf(error));
    }
  }

  private renderLatestAnswer(): void {
    const id = this.latestAnswer ?? (this.overview ? this.ids().slice().reverse().find(attempt => this.results.has(attempt)) : undefined);
    const result = id ? this.results.get(id) : undefined;
    this.latest.hidden = !result || (this.showingReceipt && !this.overview);
    if (!id || !result) { this.latest.empty(); return; }
    this.latest.dataset.attempt = id;
    const status = this.latest.querySelector('[role="status"]') ?? this.latest.createSpan({ attr: { role: 'status' } });
    const label = !this.latestAnswer && result.completed ? 'Latest feedback' : answerStatus(result);
    if (status.textContent !== label) status.textContent = label;
    this.latest.dataset.answerState = answerState(result);
    const button = this.latest.querySelector('button') ?? action(this.latest, 'View answer', () => {
      this.showPage('answers');
      if (this.latest.dataset.attempt) this.history.open(this.latest.dataset.attempt);
    }, { icon: 'arrow-right' });
    button.disabled = this.recording;
    const link = result.completed ? 'View feedback' : 'View answer';
    if (button.lastElementChild?.textContent !== link) button.lastElementChild!.textContent = link;
  }

  private renderAnswers(): void {
    const entries = this.ids().slice().reverse().flatMap(id => {
      const result = this.results.get(id);
      return result ? [{ id, result, prompt: this.prompts.get(id) }] : [];
    });
    this.history.update(entries, {
      error: this.historyError || this.pollError,
      loading: this.historyLoading || (!entries.length && this.ids().length > 0 && !this.pollTimer),
      retry: !!this.historyError,
    });
  }

  private homeLibrarySummary(): string | undefined {
    const active = this.notes?.filter(note => note.lifecycle === 'active' && note.enrolled);
    if (!active?.length) return undefined;
    const ready = active.filter(note => note.extractionState === 'done').length;
    const preparing = active.filter(note => note.extractionState === 'pending').length;
    const failed = active.filter(note => note.extractionState === 'failed').length;
    return [`${ready} ready`, preparing && `${preparing} preparing`, failed && `${failed} need attention`].filter(Boolean).join(' · ');
  }

  private homeAnswerSummary(): string | undefined {
    const answers = [...this.results.values()];
    const pending = answers.filter(answer => answerState(answer) === 'pending').length;
    const attention = answers.filter(answer => answerState(answer) === 'attention').length;
    if (attention) return `${attention} ${attention === 1 ? 'answer needs' : 'answers need'} attention`;
    if (pending) return `${pending} ${pending === 1 ? 'answer is' : 'answers are'} awaiting feedback`;
    if (answers.length) return `${answers.length} ${answers.length === 1 ? 'answer' : 'answers'} with feedback`;
    return undefined;
  }

  private localSourcePath(path: string): string {
    return this.plugin.connection?.renames.find(rename => rename.from === path)?.to ?? path;
  }

  private async openSource(path: string): Promise<void> {
    if (/^[a-z][a-z0-9+.-]*:|[\\\u0000-\u001f]/i.test(path) || path.split('/').some(part => !part || part === '..')) {
      throw new Error('This answer doesn’t have a valid vault note path.');
    }
    const file = this.app.vault.getAbstractFileByPath(this.localSourcePath(path));
    if (!(file instanceof TFile)) throw new Error('The source note is missing from this vault. Check whether it moved or hasn’t synced to this device.');
    this.speaker.stop();
    const workspace = this.app.workspace;
    const opened = workspace.getLeavesOfType('markdown').find(leaf =>
      (Platform.isMobile || leaf.parent !== this.leaf.parent) && leaf.getViewState().state?.file === file.path);
    if (opened) {
      await workspace.revealLeaf(opened);
      return;
    }
    const leaf = Platform.isMobile ? workspace.getLeaf('tab') : workspace.createLeafBySplit(this.leaf, 'vertical', true);
    await leaf.openFile(file, { active: true });
  }

  private renderNotePages(): void {
    const status = { loading: this.notesLoading, error: this.notesError };
    if (this.page === 'notes') {
      this.replacePreservingFocus(this.notesPane, () => {
        renderSyncStatus(this.notesPane, this.plugin, this.notes, status, () => { void this.refreshNotes(); });
      });
    } else if (this.page === 'library') {
      this.replacePreservingFocus(this.libraryPane, () => {
        renderNoteLibrary(this.libraryPane, this.plugin, this.notes, this.librarySearch, status,
          path => this.openLearningStatus(path), () => this.openNotes());
      });
    }
  }

  private replacePreservingFocus(parent: HTMLElement, render: () => void): void {
    const active = parent.ownerDocument.activeElement;
    const focus = active instanceof HTMLElement && parent.contains(active) ? active.dataset.rekaFocus : undefined;
    parent.empty();
    render();
    if (!focus) return;
    const replacement = Array.from(parent.querySelectorAll<HTMLElement>('[data-reka-focus]:not(:disabled)'))
      .find(button => button.dataset.rekaFocus === focus);
    replacement?.focus({ preventScroll: true });
  }
}
