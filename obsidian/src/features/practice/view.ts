import { WorkspaceLeaf, setIcon } from 'obsidian';
import type RekaPlugin from '../../main';
import { RekaTabView } from '../base-view';
import { action, iconLabel, renderMarkdownOrText } from '../ui';
import { PRACTICE_VIEW, type RekaViewType } from '../workspace';
import { buildAnswerActions } from '../answers/actions';
import { answerState, answerStatus, renderAnswer } from './answers';
import { renderOverview } from './overview';
import type { Question } from '../../state/store';

/**
 * PracticeView provides the Home overview and active spoken recall session in Obsidian.
 */
export class PracticeView extends RekaTabView {
  private recordingClock?: ReturnType<typeof setInterval>;
  private waveformFrame = 0;

  private progressEl!: HTMLElement;
  private sessionBodyEl!: HTMLElement;
  private latestEl!: HTMLElement;
  private receiptResult?: Record<string, unknown>;
  private scaffolded = false;

  constructor(leaf: WorkspaceLeaf, plugin: RekaPlugin) {
    super(leaf, plugin);
  }

  getViewType(): RekaViewType {
    return PRACTICE_VIEW;
  }

  getIcon(): string {
    return 'mic';
  }

  getDisplayText(): string {
    const store = this.plugin.store;
    if (!store.overview && store.noteScope?.title) return `Practice · ${store.noteScope.title}`;
    if (!store.overview) return 'Daily practice';
    return 'Reka';
  }

  protected override paneClass(): string {
    const store = this.plugin.store;
    return store.overview ? 'reka-pane reka-practice-pane' : 'reka-pane reka-practice-pane reka-session-pane';
  }

  override handleSystemBack(): boolean {
    const store = this.plugin.store;
    if (store.overview) return false;
    if (store.recording) {
      store.cancelRecording();
      return true;
    }
    if (!store.busy) store.openOverview();
    return true;
  }

  protected override onMounted(): void {
    this.registerDomEvent(this.contentEl, 'keydown', event => {
      const store = this.plugin.store;
      if (!store.account || store.busy || event.defaultPrevented || event.repeat ||
        event.altKey || event.ctrlKey || event.metaKey || event.shiftKey || event.isComposing) return;
      const target = event.target;
      if (!(target instanceof HTMLElement) || target.closest('input, textarea, select, audio, [contenteditable="true"]')) return;
      if (event.key === 'Escape' && !store.overview) {
        event.preventDefault();
        if (store.recording) store.cancelRecording();
        else store.openOverview();
      } else if (event.key === ' ' && !target.closest('button, a, summary')) {
        const primary = this.sessionBodyEl?.querySelector<HTMLButtonElement>('.mod-cta:not(:disabled)');
        if (primary) {
          event.preventDefault();
          primary.click();
        }
      }
    });
  }

  protected override onBeforeClose(): void {
    clearInterval(this.recordingClock);
    cancelAnimationFrame(this.waveformFrame);
    this.scaffolded = false;
  }

  protected renderContent(pane: HTMLElement): void {
    const store = this.plugin.store;
    if (!this.scaffolded || !pane.contains(this.sessionBodyEl)) {
      pane.empty();
      this.progressEl = pane.createDiv({ cls: 'reka-progress' });
      this.sessionBodyEl = pane.createDiv({ cls: 'reka-session-body' });
      this.latestEl = pane.createEl('footer', { cls: 'reka-latest-answer' });
      this.latestEl.hidden = true;
      this.scaffolded = true;
    }

    pane.dataset.practiceMode = store.overview ? 'overview' : 'session';
    this.renderProgress();
    this.renderLatestAnswer();

    clearInterval(this.recordingClock);
    cancelAnimationFrame(this.waveformFrame);

    this.replacePreservingFocus(this.sessionBodyEl, () => {
      if (store.overview) {
        renderOverview(this.sessionBodyEl, {
          summary: store.summary,
          error: store.summaryError,
          syncStatus: () => { void this.plugin.openSyncTab(); },
          question: store.question?.title,
          hasQuestion: !!store.question,
          hasRecording: !!store.blob,
          working: store.busy,
          start: () => {
            void store.startPractice(store.question ? store.noteScope?.id : undefined, store.question ? store.noteScope?.title : undefined);
          },
          progress: () => { void this.plugin.openProgressTab(); },
        });
      } else if (store.showingReceipt && store.latestAnswer) {
        this.renderReceipt(store.latestAnswer);
      } else if (store.question) {
        this.renderQuestion(store.question);
      } else {
        this.renderEmpty();
      }
    });
  }

  private renderProgress(): void {
    const store = this.plugin.store;
    this.progressEl.empty();
    this.progressEl.hidden = store.overview;
    if (store.overview) return;

    action(this.progressEl, 'Home', () => store.openOverview(), {
      icon: 'arrow-left', disabled: store.recording || store.busy,
    }).setAttribute('aria-label', 'Back to Reka home');

    const summary = this.progressEl.createDiv({ cls: 'reka-session-summary' });
    const scope = store.noteScope?.title || (store.noteScope ? 'Current note' : this.plugin.connection?.localName);
    if (scope) iconLabel(summary, scope, store.noteScope ? 'file-text' : 'folder');
    if (store.summary && !store.noteScope) {
      const { available, reviewed } = store.summary;
      summary.createEl('p', {
        cls: 'reka-queue-count',
        text: reviewed ? `${available} available · ${reviewed} reviewed today` : `${available} available`,
      });
    } else if (store.summaryError && !store.noteScope) {
      action(summary, 'Refresh practice count', () => { void store.refreshSummary(); });
    }
  }

  private renderReceipt(id: string): void {
    const store = this.plugin.store;
    const panel = this.sessionBodyEl.createEl('section', { cls: 'reka-receipt' });
    this.receiptResult = undefined;
    const actions = panel.createDiv({ cls: 'reka-actions' });
    action(actions, 'Next question', () => {
      store.showingReceipt = false;
      void store.requestQuestion();
    }, { primary: true, icon: 'arrow-right', focus: 'next' });
    action(actions, 'Open answer in tab', () => {
      void this.plugin.openAnswerTab(id, store.prompts.get(id)?.question);
    }, { icon: 'arrow-up-right', focus: 'answer-tab' });
    action(actions, 'All answers', () => {
      void this.plugin.openAnswersTab(id);
    }, { icon: 'message-square-text', subtle: true, focus: 'answer' });

    const card = panel.createEl('details', { cls: 'reka-answer' });
    card.open = true;
    const result = store.results.get(id);
    if (result && this.receiptResult !== result) {
      renderAnswer(card, id, result, store.prompts.get(id), buildAnswerActions(this.plugin, this.leaf, { allowOpenInTab: false }));
      this.receiptResult = result;
    }
  }

  private renderEmpty(): void {
    const store = this.plugin.store;
    const panel = this.sessionBodyEl.createEl('section', { cls: 'reka-centered reka-empty' });
    setIcon(
      panel.createSpan({ cls: 'reka-state-mark', attr: { 'aria-hidden': 'true' } }),
      store.operation ? 'hourglass' : store.queueEmpty ? 'book-check' : 'book-open',
    );
    const heading = (value: string) => panel.createEl('h2', { text: value });
    const description = (value: string) => panel.createEl('p', { cls: 'reka-help', text: value });
    const controls = panel.createDiv({ cls: 'reka-actions' });
    const retry = () => { void store.run(session => store.acquire(session, store.retryQuestion), 'Loading a question…'); };
    const manage = () => { void this.plugin.openSyncTab(); };

    if (store.operation) {
      heading(store.operation).setAttribute('role', 'status');
    } else if (store.retryQuestion !== undefined) {
      heading('Couldn’t load a question');
      if (store.error) description(store.error);
      action(controls, 'Try again', retry, { primary: true, focus: 'next' });
    } else if (!store.queueEmpty) {
      heading('Ready to practice?');
      description('Recall an idea from your notes and answer aloud.');
      action(controls, 'Get a question', retry, { primary: true, icon: 'mic', focus: 'next' });
    } else {
      const notes = store.notes?.filter(note => note.lifecycle === 'active' && (!store.noteScope || store.noteScope.id === note.id));
      const preparing = notes?.some(note => note.enrolled && note.extractionState === 'pending');
      const failed = notes?.some(note => note.enrolled && note.extractionState === 'failed');
      const nextDue = new Date(store.summary?.nextDue ?? 0);
      const hasNextReview = !store.noteScope && nextDue.getTime() > Date.now();
      if (store.notesLoading && !store.notes) {
        heading('Checking your notes…').setAttribute('role', 'status');
      } else if (preparing) {
        heading('Preparing questions');
        description('Reka is processing your published notes. Check again in a moment.');
      } else if (failed) {
        heading('Some notes need attention');
        description('Question preparation failed for a published note. Retry preparation in Sync and preparation.');
        action(controls, 'Sync and preparation', manage, { primary: true, focus: 'next' });
      } else if (notes && !notes.length && !store.noteScope) {
        heading('Start with a note');
        description('Add a Markdown note to your vault and sync it to prepare your first questions.');
        action(controls, 'Sync and preparation', manage, { primary: true, icon: 'folder', focus: 'next' });
      } else if (store.noteScope) {
        heading('No questions for this note');
        description('You can check this note again or practice the rest of your vault.');
        action(controls, 'Practice this vault', () => { void store.startPractice(); }, { primary: true, focus: 'next' });
      } else if (hasNextReview || (store.summary?.reviewed ?? 0) > 0) {
        heading('You’re caught up');
        if (hasNextReview) description(`Next review ${nextDue.toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })}.`);
        action(controls, 'View progress', () => { void this.plugin.openProgressTab(); }, { primary: true, icon: 'chart-no-axes-column', focus: 'next' });
      } else {
        heading('No questions available yet');
        description(store.notesError ? 'Couldn’t check the status of your published notes.' : 'Check again or choose more notes to practice.');
      }
      if (!store.notesLoading || store.notes) {
        const hasPrimary = !!controls.firstElementChild;
        action(controls, 'Check for questions', retry, { primary: !hasPrimary, focus: hasPrimary ? 'check' : 'next' });
        if (!hasPrimary && !store.noteScope && !hasNextReview) action(controls, 'Sync and preparation', manage, { focus: 'notes' });
      }
    }
    panel.append(controls);
  }

  private renderQuestion(question: Question): void {
    const store = this.plugin.store;
    const panel = this.sessionBodyEl.createEl('section', { cls: 'reka-centered reka-question' });
    panel.dataset.audioState = store.recording ? 'recording' : store.blob ? 'preview' : 'prompt';

    if (question.title) {
      const notePath = store.resolvedNotePaths().get(question.noteId);
      if (notePath) {
        action(panel, question.title, () => {
          void this.plugin.openNoteTab(notePath, question.conceptId);
        }, { icon: 'file-text', subtle: true, focus: 'question-note' }).addClass('reka-question-note-link');
      } else {
        iconLabel(panel, question.title, 'file-text');
      }
    }

    const promptEl = panel.createEl('h2', { cls: 'reka-prompt' });
    void renderMarkdownOrText(this.app, promptEl, question.prompt, '', this);
    if (question.scopeConflict) panel.createEl('p', { cls: 'reka-help', text: 'You have an unfinished question from another note.' });

    const response = panel.createDiv({ cls: 'reka-response' });
    if (store.recording) this.renderRecording(response);
    if (store.preview && !store.busy) {
      const preview = response.createDiv({ cls: 'reka-audio-preview' });
      iconLabel(preview, 'Recording ready', 'audio-lines');
      const audio = preview.createEl('audio', { attr: { controls: '', preload: 'none', src: store.preview, 'aria-label': 'Preview your recorded answer' } });
      audio.onplay = () => store.speaker.stop();
    }
    if (store.operation || store.error) {
      response.createEl('p', { cls: store.error ? 'reka-inline-error' : 'reka-stage-loader', text: store.error || store.operation, attr: { role: 'status' } });
    }
    const controls = response.createDiv({ cls: 'reka-actions reka-answer-actions' });
    if (question.scopeConflict) {
      action(controls, 'Continue this question', () => store.clearScopeConflict(), { primary: true, disabled: store.busy, focus: 'record' });
      action(controls, 'Skip and switch', () => { void store.run(session => store.skip(session), 'Loading the next question…'); }, { disabled: store.busy });
    } else {
      const label = store.recording ? 'Stop recording' : store.blob ? 'Submit answer' : 'Record answer';
      const button = action(controls, label, () => {
        if (store.recording) void store.run(session => store.stopRecording(session));
        else if (store.blob) void store.run(session => store.send(session), 'Uploading your recording…');
        else void store.run(session => store.record(session), 'Opening your microphone…');
      }, { primary: true, icon: store.recording ? 'square' : store.blob ? 'arrow-up' : 'mic', disabled: store.busy, focus: 'record' });
      button.addClass('reka-voice-action');
      if (store.recording) {
        button.addClass('reka-stop');
        action(controls, 'Cancel recording', () => store.cancelRecording(), { disabled: store.busy, focus: 'cancel' });
      }
      if (store.blob) {
        action(controls, 'Rerecord', () => { void store.run(session => store.record(session), 'Opening your microphone…'); }, { disabled: store.busy, focus: 'rerecord' });
      }
    }
    if (!store.recording) {
      const tools = panel.createDiv({ cls: 'reka-actions reka-question-tools' });
      const read = action(tools, 'Read aloud', () => {
        if (store.speaker.isPlaying(`question:${question.id}`)) store.speaker.stop();
        else {
          this.paneEl.querySelector('audio')?.pause();
          store.speak(`question:${question.id}`);
        }
      }, { icon: 'volume-2', disabled: store.busy, focus: 'read' });
      read.addClass('reka-read-question');
      this.updateSpeechButton();
      if (!question.scopeConflict) {
        action(tools, store.blob ? 'Discard and skip' : 'Skip', () => {
          void store.run(session => store.skip(session), 'Loading the next question…');
        }, { icon: 'skip-forward', disabled: store.busy, focus: 'skip' });
      }
      if (question.conceptId) {
        const notePath = store.resolvedNotePaths().get(question.noteId);
        action(tools, 'Read concept', () => {
          void this.plugin.openConceptTab(question.conceptId!, notePath);
        }, { icon: 'lightbulb', disabled: store.busy, focus: 'question-concept' });
      }
    }
  }

  private renderRecording(parent: HTMLElement): void {
    const store = this.plugin.store;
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
      const samples = store.recorder.waveform();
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
      const seconds = Math.max(0, Math.floor((Date.now() - store.recordingStartedAt) / 1000));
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
    const store = this.plugin.store;
    const button = this.paneEl?.querySelector('.reka-read-question');
    const label = button?.lastElementChild;
    if (!button || !label || !store.question) return;
    const playing = store.speaker.isPlaying(`question:${store.question.id}`);
    label.textContent = playing ? 'Stop playback' : 'Read aloud';
    button.setAttribute('aria-pressed', String(playing));
  }

  private renderLatestAnswer(): void {
    const store = this.plugin.store;
    const id = store.latestAnswer ?? (store.overview ? store.attemptIds().slice().reverse().find(attempt => store.results.has(attempt)) : undefined);
    const result = id ? store.results.get(id) : undefined;
    this.latestEl.hidden = !result || (store.showingReceipt && !store.overview);
    if (!id || !result) { this.latestEl.empty(); return; }
    this.latestEl.dataset.attempt = id;
    const status = this.latestEl.querySelector('[role="status"]') ?? this.latestEl.createSpan({ attr: { role: 'status' } });
    const label = !store.latestAnswer && result.completed ? 'Latest feedback' : answerStatus(result);
    if (status.textContent !== label) status.textContent = label;
    this.latestEl.dataset.answerState = answerState(result);
    const button = this.latestEl.querySelector('button') ?? action(this.latestEl, 'View answer', () => {
      const attemptId = this.latestEl.dataset.attempt;
      if (attemptId) void this.plugin.openAnswerTab(attemptId, store.prompts.get(attemptId)?.question);
    }, { icon: 'arrow-up-right' });
    button.disabled = store.recording;
    const link = result.completed ? 'Open feedback' : 'Open answer';
    if (button.lastElementChild?.textContent !== link) button.lastElementChild!.textContent = link;
  }
}
