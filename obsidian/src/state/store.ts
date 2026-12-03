import type RekaPlugin from '../main';
import { ApiError, messageOf, object, text } from '../api/client';
import type { RemoteNote } from '../api/models';
import { Recorder, Speaker } from '../audio/recording';
import type { AnswerPrompt } from '../features/practice/answers';
import type { PracticeSummary } from '../features/practice/overview';
import { LearningConcept, LearningReport, readConcepts, readLearningReport } from '../features/library/map-data';

export interface Scope {
  id: string;
  title?: string;
}

export interface Question {
  id: string;
  noteId: string;
  conceptId?: string;
  prompt: string;
  title: string;
  scopeConflict: boolean;
}

export interface AnswerEntry {
  id: string;
  result: Record<string, unknown>;
  prompt?: AnswerPrompt;
}

export type StoreListener = () => void;

/**
 * Shared reactive store owned by RekaPlugin so all open workspace tabs
 * (Practice, Library, Note, Concept, Chat, Answers, Progress, Sync)
 * stay synchronized without duplicating polling or data fetches.
 */
export class RekaStore {
  account?: string;
  session = 0;
  disposed = false;

  startup?: Promise<void>;
  overview = true;
  noteScope?: Scope;
  question?: Question;
  busy = false;
  queueEmpty = false;
  retryQuestion?: boolean;
  operation = '';
  error = '';

  summary?: PracticeSummary;
  summaryRefreshing = false;
  summaryError = '';

  notes?: RemoteNote[];
  notesLoading = false;
  notesError = '';
  updatingNoteIds = new Set<string>();
  syncedAt: number | null = null;

  concepts?: LearningConcept[];
  report?: LearningReport;
  learningLoading = false;
  learningStale = true;
  learningUnavailable: string[] = [];

  showingReceipt = false;
  latestAnswer?: string;
  results = new Map<string, Record<string, unknown>>();
  prompts = new Map<string, AnswerPrompt>();
  historyLoading = false;
  historyError = '';
  pollError = '';
  pollInitialized = false;

  blob?: Blob;
  preview?: string;
  recording = false;
  recordingStartedAt = 0;
  recorder = new Recorder();
  speaker: Speaker;

  private listeners = new Set<StoreListener>();
  private pollTimer?: ReturnType<typeof setTimeout>;
  private durationTimer?: ReturnType<typeof setTimeout>;
  private notesRequest?: Promise<void>;
  private onError: (message: string) => void;

  constructor(private plugin: RekaPlugin, onError: (message: string) => void) {
    this.onError = onError;
    this.speaker = new Speaker(
      () => this.notify(),
      error => this.onError(error.message),
      (...args) => this.plugin.speechPlayback.play(...args),
    );
  }

  subscribe(listener: StoreListener): () => void {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  }

  notify(): void {
    if (this.disposed) return;
    for (const listener of [...this.listeners]) listener();
  }

  dispose(): void {
    this.disposed = true;
    this.session++;
    this.cleanupAudio();
    clearTimeout(this.pollTimer);
    this.pollTimer = undefined;
    this.listeners.clear();
  }

  syncWithPlugin(): void {
    if (this.disposed) return;
    const binding = this.plugin.restoring ? null : this.plugin.connection;
    const nextAccount = binding ? `${binding.ownerId}:${binding.vaultId}` : undefined;
    const accountChanged = nextAccount !== this.account;

    if (accountChanged) {
      this.reset();
      this.account = nextAccount;
      if (binding) {
        const currentSession = this.session;
        this.startup = this.run(session => this.acquire(session, true), 'Looking for your last question…');
        void this.refreshSummary();
        void this.refreshNotes();
        void this.loadHistory(currentSession).then(() => this.poll(currentSession));
      }
    }

    if (this.account) {
      const published = this.plugin.settings.lastSyncedAt;
      const syncChanged = published !== this.syncedAt;
      this.syncedAt = published;
      if (syncChanged) {
        this.invalidateLearning();
        void this.refreshNotes();
      }
    }
    this.notify();
  }

  onWindowHidden(): void {
    this.stopPlayback();
    if (this.recording) void this.run(session => this.stopRecording(session));
  }

  onWindowVisible(): void {
    if (!this.account) return;
    void this.refreshSummary();
    void this.refreshNotes();
    if (this.learningStale) void this.refreshLearning();
  }

  isCurrent(session: number): boolean {
    const binding = this.plugin.connection;
    return !this.disposed && session === this.session && !!binding && this.account === `${binding.ownerId}:${binding.vaultId}`;
  }

  binding(session: number) {
    if (!this.isCurrent(session)) throw new Error('This vault connection changed. Open Reka again to continue.');
    return this.plugin.connection!;
  }

  private route(session: number): string {
    return `vaults/${encodeURIComponent(this.binding(session).vaultId)}`;
  }

  attemptIds(): string[] {
    return this.plugin.settings.practiceAttempts?.[this.account ?? ''] ?? [];
  }

  private async saveAttempts(ids: string[], session: number): Promise<void> {
    this.binding(session);
    this.plugin.settings.practiceAttempts ??= {};
    this.plugin.settings.practiceAttempts[this.account!] = ids.slice(-50);
    await this.plugin.save();
  }

  localSourcePath(path: string): string {
    return this.plugin.connection?.renames.find(rename => rename.from === path)?.to ?? path;
  }

  resolvedNotePaths(): Map<string, string> {
    const binding = this.plugin.connection;
    const moves = new Map((binding?.renames ?? []).map(rename => [rename.noteId, rename.to]));
    return new Map((this.notes ?? []).map(note => [note.id, moves.get(note.id) ?? note.path]));
  }

  findConcept(conceptId: string): LearningConcept | undefined {
    return this.concepts?.find(concept => concept.id === conceptId);
  }

  findNoteForPath(path: string): RemoteNote | undefined {
    const paths = this.resolvedNotePaths();
    return this.notes?.find(note => (paths.get(note.id) ?? note.path) === path);
  }

  findEvaluation(evaluationId: string): AnswerEntry | undefined {
    for (const [attemptId, result] of this.results.entries()) {
      if (result.id === evaluationId) {
        return { id: attemptId, result, prompt: this.prompts.get(attemptId) };
      }
    }
    return undefined;
  }

  answerEntries(): AnswerEntry[] {
    return this.attemptIds().slice().reverse().flatMap(id => {
      const result = this.results.get(id);
      return result ? [{ id, result, prompt: this.prompts.get(id) }] : [];
    });
  }

  reset(): void {
    this.session++;
    this.cleanupAudio();
    this.recorder = new Recorder();
    clearTimeout(this.pollTimer);
    this.pollTimer = undefined;
    this.startup = undefined;
    this.overview = true;
    this.noteScope = undefined;
    this.question = undefined;
    this.busy = false;
    this.queueEmpty = false;
    this.retryQuestion = undefined;
    this.operation = '';
    this.error = '';
    this.summary = undefined;
    this.summaryRefreshing = false;
    this.summaryError = '';
    this.notes = undefined;
    this.notesLoading = false;
    this.notesError = '';
    this.notesRequest = undefined;
    this.updatingNoteIds.clear();
    this.syncedAt = null;
    this.concepts = undefined;
    this.report = undefined;
    this.learningLoading = false;
    this.learningStale = true;
    this.learningUnavailable = [];
    this.showingReceipt = false;
    this.latestAnswer = undefined;
    this.results.clear();
    this.prompts.clear();
    this.historyLoading = false;
    this.historyError = '';
    this.pollError = '';
    this.pollInitialized = false;
  }

  invalidateLearning(): void {
    this.learningStale = true;
    if (this.account) void this.refreshLearning();
  }

  async refreshLearning(force = false): Promise<void> {
    const session = this.session;
    const binding = this.plugin.connection;
    if (!binding || this.learningLoading || !this.isCurrent(session)) return;
    if (!force && !this.learningStale && this.concepts && this.report) return;
    this.learningLoading = true;
    this.learningStale = false;
    this.notify();

    const [notes, concepts, report] = await Promise.allSettled([
      this.plugin.api.notes(binding.vaultId),
      readConcepts(this.plugin.api, binding.vaultId),
      readLearningReport(this.plugin.api, binding.vaultId),
    ]);
    if (!this.isCurrent(session)) return;
    this.learningLoading = false;
    this.learningUnavailable = [];
    if (notes.status === 'fulfilled') this.notes = notes.value;
    else this.learningUnavailable.push('sync status');
    if (concepts.status === 'fulfilled') this.concepts = concepts.value;
    else this.learningUnavailable.push('concept schedules');
    if (report.status === 'fulfilled') this.report = report.value;
    else this.learningUnavailable.push('review report');

    if (this.learningStale) void this.refreshLearning();
    else this.notify();
  }

  async refreshSummary(): Promise<void> {
    const session = this.session;
    if (this.summaryRefreshing || !this.isCurrent(session)) return;
    this.summaryRefreshing = true;
    if (!this.notes && !this.notesError) void this.refreshNotes();
    try {
      const data = await this.plugin.api.request('GET', `${this.route(session)}/practice/summary`);
      if (!this.isCurrent(session)) return;
      this.summary = {
        available: Number(data.total_available ?? 0),
        reviewed: Number(data.reviewed_today ?? 0),
        nextDue: Number(data.next_due_at ?? 0),
      };
      this.summaryError = '';
    } catch (error) {
      if (this.isCurrent(session)) this.summaryError = messageOf(error);
    } finally {
      if (this.isCurrent(session)) {
        this.summaryRefreshing = false;
        this.notify();
      }
    }
  }

  async refreshNotes(): Promise<void> {
    if (this.notesRequest) return this.notesRequest;
    const session = this.session;
    if (!this.isCurrent(session)) return;
    const published = this.syncedAt;
    this.notesLoading = true;
    this.notesError = '';
    this.notify();
    let request!: Promise<void>;
    request = (async () => {
      try {
        const notes = await this.plugin.api.notes(this.binding(session).vaultId);
        this.binding(session);
        this.notes = notes;
      } catch (error) {
        if (this.isCurrent(session)) this.notesError = messageOf(error);
      } finally {
        if (this.notesRequest === request) this.notesRequest = undefined;
        if (this.isCurrent(session)) {
          this.notesLoading = false;
          if (published !== this.syncedAt) void this.refreshNotes();
          else this.notify();
        }
      }
    })();
    this.notesRequest = request;
    return request;
  }

  /**
   * Updates the practice enrollment state for one or more tracked notes while preserving cached extraction status.
   */
  async setNotesEnrollment(
    noteIds: readonly string[],
    enrolled: boolean,
  ): Promise<{ updated: number; failed: number; error?: string }> {
    const session = this.session;
    this.binding(session);
    const uniqueIds = [...new Set(noteIds)].filter(Boolean);
    if (!uniqueIds.length) return { updated: 0, failed: 0 };

    if (!this.notes) await this.refreshNotes();
    this.binding(session);

    const targets = uniqueIds.filter(id => {
      const existing = this.notes?.find(note => note.id === id);
      return !existing || (existing.lifecycle === 'active' && existing.enrolled !== enrolled);
    });
    if (!targets.length) return { updated: 0, failed: 0 };

    for (const id of targets) this.updatingNoteIds.add(id);
    this.notify();

    let updated = 0;
    let failed = 0;
    let lastError: string | undefined;
    try {
      for (const id of targets) {
        this.binding(session);
        try {
          const patched = await this.plugin.api.setNoteEnrollment(id, enrolled);
          this.binding(session);
          this.applyPatchedNote(patched);
          updated++;
        } catch (error) {
          if (!this.isCurrent(session)) throw error;
          failed++;
          lastError = messageOf(error);
        } finally {
          if (this.isCurrent(session)) this.updatingNoteIds.delete(id);
        }
      }
    } finally {
      if (this.isCurrent(session)) {
        for (const id of targets) this.updatingNoteIds.delete(id);
        this.notify();
        if (updated > 0) void this.refreshSummary();
      }
    }
    return { updated, failed, ...(lastError ? { error: lastError } : {}) };
  }

  /**
   * Resolves vault paths to tracked active notes and updates their practice enrollment state.
   */
  async setPathsEnrollment(
    paths: readonly string[],
    enrolled: boolean,
  ): Promise<{ updated: number; failed: number; tracked: number; error?: string }> {
    const session = this.session;
    this.binding(session);
    if (!this.notes) {
      await this.refreshNotes();
      this.binding(session);
      if (!this.notes && this.notesError) throw new Error(this.notesError);
    }
    const resolved = this.resolvedNotePaths();
    const pathSet = new Set(paths);
    const matching = (this.notes ?? []).filter(
      note => note.lifecycle === 'active' && pathSet.has(resolved.get(note.id) ?? note.path),
    );
    if (!matching.length) return { updated: 0, failed: 0, tracked: 0 };
    const result = await this.setNotesEnrollment(matching.map(note => note.id), enrolled);
    return { ...result, tracked: matching.length };
  }

  private applyPatchedNote(patched: RemoteNote): void {
    const existing = this.notes ?? [];
    let matched = false;
    this.notes = existing.map(note => {
      if (note.id !== patched.id) return note;
      matched = true;
      return { ...note, ...patched, extractionState: patched.extractionState ?? note.extractionState };
    });
    if (!matched) this.notes = [...existing, patched];
  }

  async loadHistory(session = this.session): Promise<void> {
    if (!this.isCurrent(session) || this.historyLoading) return;
    this.historyLoading = true;
    this.historyError = '';
    this.notify();
    try {
      const history = await this.plugin.api.request('GET', `${this.route(session)}/practice/history?limit=20`);
      this.binding(session);
      const ids = new Set<string>();
      for (const raw of Array.isArray(history.reviews) ? [...history.reviews].reverse() : []) {
        const item = object(raw);
        if (typeof item.attempt_id !== 'string') continue;
        ids.add(item.attempt_id);
        if (!this.prompts.has(item.attempt_id)) {
          this.prompts.set(item.attempt_id, {
            title: String(item.note_title ?? ''),
            question: String(item.question_text ?? ''),
            conceptId: typeof item.concept_id === 'string' ? item.concept_id : undefined,
          });
        }
      }
      for (const id of this.attemptIds()) {
        ids.delete(id);
        ids.add(id);
      }
      if (ids.size) await this.saveAttempts([...ids], session);
    } catch (error) {
      if (this.isCurrent(session)) this.historyError = messageOf(error);
    } finally {
      if (this.isCurrent(session)) {
        this.historyLoading = false;
        this.notify();
      }
    }
  }

  async refreshAnswers(): Promise<void> {
    const session = this.session;
    if (!this.isCurrent(session)) return;
    await this.loadHistory(session);
    if (!this.isCurrent(session)) return;
    await this.poll(session);
  }

  private async poll(session: number): Promise<void> {
    if (!this.isCurrent(session)) return;
    clearTimeout(this.pollTimer);
    this.pollTimer = undefined;
    let completed = false;
    try {
      for (const id of this.attemptIds().slice(-20).reverse()) {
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
        this.pollInitialized = true;
        clearTimeout(this.pollTimer);
        this.pollTimer = setTimeout(() => { void this.poll(session); }, 5000);
        if (completed) {
          this.invalidateLearning();
          void this.refreshSummary();
        }
        this.notify();
      }
    }
  }

  async run(work: (session: number) => Promise<void>, label = ''): Promise<void> {
    const session = this.session;
    if (this.busy || !this.isCurrent(session)) return;
    this.busy = true;
    this.operation = label;
    this.error = '';
    this.notify();
    try {
      await work(session);
    } catch (error) {
      if (this.isCurrent(session)) this.error = messageOf(error);
    } finally {
      if (this.isCurrent(session)) {
        this.operation = '';
        this.busy = false;
        this.notify();
      }
    }
  }

  openOverview(): void {
    if (this.recording || (this.busy && this.question)) return;
    this.stopPlayback();
    this.overview = true;
    this.notify();
  }

  async startPractice(noteId?: string, title?: string): Promise<void> {
    if (!this.account) return;
    const session = this.session;
    await this.startup;
    if (!this.isCurrent(session) || this.recording || this.busy) return;
    this.overview = false;
    this.showingReceipt = false;
    this.noteScope = noteId ? { id: noteId, title } : undefined;
    this.notify();
    if (this.question) {
      this.question.scopeConflict = !!noteId && this.question.noteId !== noteId;
      this.notify();
    } else {
      await this.requestQuestion();
    }
  }

  requestQuestion(observe = false): Promise<void> {
    return this.run(session => this.acquire(session, observe), 'Loading a question…');
  }

  clearScopeConflict(): void {
    if (!this.question) return;
    this.noteScope = undefined;
    this.question.scopeConflict = false;
    this.notify();
  }

  async acquire(session: number, observe = false): Promise<void> {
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
      conceptId: typeof data.concept_id === 'string' ? data.concept_id : undefined,
      prompt: text(data.question_text),
      title: String(data.note_title || data.concept_title || ''),
      scopeConflict: data.scope_conflict === true,
    };
    this.queueEmpty = data.done === true && !observe;
    this.retryQuestion = undefined;
    if (this.question) {
      const { id, title, prompt, conceptId } = this.question;
      this.prompts.set(id, { title, question: prompt, conceptId });
      await this.saveAttempts([...this.attemptIds().filter(value => value !== id), id], session);
    }
    if (this.queueEmpty) void this.refreshNotes();
  }

  async record(session: number): Promise<void> {
    this.stopPlayback();
    const recorder = this.recorder;
    try { await recorder.start(); }
    catch (error) {
      if (error instanceof DOMException && error.name === 'NotAllowedError') {
        throw new Error('Allow microphone access for Obsidian in your device settings, then try recording again.');
      }
      if (error instanceof DOMException && error.name === 'NotFoundError') {
        throw new Error('Connect a microphone, then try recording again.');
      }
      throw error;
    }
    if (!this.isCurrent(session)) { recorder.cancel(); return; }
    if (typeof document !== 'undefined' && document.hidden) {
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

  async stopRecording(session: number): Promise<void> {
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

  cancelRecording(): void {
    if (!this.recording || this.busy) return;
    this.cleanupAudio();
    this.recorder = new Recorder();
    this.notify();
  }

  async send(session: number): Promise<void> {
    const question = this.question, blob = this.blob;
    if (!question || !blob) return;
    const id = question.id;
    const route = `attempts/${encodeURIComponent(id)}`;
    await this.saveAttempts([...this.attemptIds().filter(value => value !== id), id], session);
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
    this.cleanupAudio();
    this.latestAnswer = id;
    const current = this.results.get(id);
    if (!current || current.pipeline_state === 'awaiting_input') this.results.set(id, submitted);
    this.question = undefined;
    this.showingReceipt = true;
    void this.refreshSummary();
  }

  async skip(session: number): Promise<void> {
    if (!this.question) return;
    await this.plugin.api.request('POST', `${this.route(session)}/practice/${encodeURIComponent(this.question.id)}/skip`, {});
    this.binding(session);
    this.cleanupAudio();
    this.question = undefined;
    await this.acquire(session);
    if (this.isCurrent(session)) void this.refreshSummary();
  }

  rerecord(id: string): void {
    void this.run(async session => {
      await this.plugin.api.request('POST', `attempts/${encodeURIComponent(id)}/recording/retry`, {});
      this.binding(session);
      this.results.delete(id);
      if (this.latestAnswer === id) this.latestAnswer = undefined;
      this.showingReceipt = false;
      this.overview = false;
      this.noteScope = undefined;
      await this.acquire(session);
    }, 'Reopening the question…');
  }

  async reportAnswer(id: string): Promise<void> {
    this.binding(this.session);
    await this.plugin.api.request('POST', `evaluations/${encodeURIComponent(id)}/flag`, { reason: 'other' });
  }

  speak(value: string): void {
    if (this.speaker.isPlaying(value)) { this.speaker.stop(); return; }
    const preferences = this.plugin.settings.speech;
    try {
      this.speaker.speak(value, preferences?.rate ?? 1);
    } catch (error) {
      this.onError(messageOf(error));
    }
  }

  stopPlayback(): void {
    this.speaker.stop();
  }

  private cleanupAudio(): void {
    this.speaker.stop();
    this.recorder.cancel();
    this.recording = false;
    clearTimeout(this.durationTimer);
    if (this.preview) URL.revokeObjectURL(this.preview);
    this.preview = undefined;
    this.blob = undefined;
  }
}
