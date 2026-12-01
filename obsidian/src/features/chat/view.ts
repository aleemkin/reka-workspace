import { Notice, type ViewStateResult, WorkspaceLeaf } from 'obsidian';
import type RekaPlugin from '../../main';
import { messageOf } from '../../api/client';
import { aiMessage, type ChatInput, type ChatMessage, type ChatSubject, type ChatThread } from '../../api/learning-ai';
import { RekaTabView } from '../base-view';
import { action, pill, renderMarkdownOrText } from '../ui';
import { CHAT_VIEW, chatSubjectKey, type ChatViewState, type RekaViewType } from '../workspace';

const evaluationStarters = [
  'Why was my answer graded this way?',
  'What key points did I miss?',
  'Give me a concise way to remember this',
];

export class ChatView extends RekaTabView {
  private state: ChatViewState = {
    subject: { concept_id: '' },
    topic: 'Follow-up chat',
  };

  private request?: AbortController;
  private userAborted = false;
  private threads: ChatThread[] = [];
  private thread?: ChatThread;
  private messages: ChatMessage[] = [];
  private pending?: ChatInput;
  private loading = false;
  private streaming = false;
  private loadedSubjectKey = '';
  private renderedMessagesKey = '';
  private renderedContextKey = '';

  private rootEl?: HTMLElement;
  private conceptPaneEl?: HTMLElement;
  private toolbarEl?: HTMLElement;
  private contextEl?: HTMLElement;
  private pickerEl?: HTMLSelectElement;
  private newBtn?: HTMLButtonElement;
  private reloadBtn?: HTMLButtonElement;
  private deleteBtn?: HTMLButtonElement;
  private historyEl!: HTMLElement;
  private statusEl!: HTMLElement;
  private formEl!: HTMLFormElement;
  private promptEl!: HTMLTextAreaElement;
  private sendBtn!: HTMLButtonElement;
  private stopBtn!: HTMLButtonElement;
  private retryBtn!: HTMLButtonElement;

  constructor(leaf: WorkspaceLeaf, plugin: RekaPlugin) {
    super(leaf, plugin);
  }

  getViewType(): RekaViewType {
    return CHAT_VIEW;
  }

  getIcon(): string {
    return 'message-square';
  }

  getDisplayText(): string {
    const topic = this.state.topic?.trim();
    if (!topic) return 'Follow-up';
    const short = topic.length > 28 ? `${topic.slice(0, 27)}…` : topic;
    return `Follow-up: ${short}`;
  }

  getState(): Record<string, unknown> {
    return { ...this.state };
  }

  async setState(state: unknown, result: ViewStateResult): Promise<void> {
    const raw = (state && typeof state === 'object' ? state : {}) as Partial<ChatViewState>;
    const subject: ChatSubject = raw.subject && typeof raw.subject === 'object' && 'evaluation_id' in raw.subject && typeof raw.subject.evaluation_id === 'string'
      ? { evaluation_id: raw.subject.evaluation_id }
      : { concept_id: raw.subject && typeof raw.subject === 'object' && 'concept_id' in raw.subject && typeof raw.subject.concept_id === 'string' ? raw.subject.concept_id : '' };

    const nextKey = chatSubjectKey(subject);
    const changed = nextKey !== chatSubjectKey(this.state.subject);

    this.state = {
      subject,
      topic: typeof raw.topic === 'string' && raw.topic.trim() ? raw.topic : 'Follow-up chat',
      conceptId: typeof raw.conceptId === 'string' ? raw.conceptId : ('concept_id' in subject ? subject.concept_id : undefined),
      notePath: typeof raw.notePath === 'string' ? raw.notePath : undefined,
      attemptId: typeof raw.attemptId === 'string' ? raw.attemptId : undefined,
    };
    result.history = true;
    await super.setState(state, result);

    if (changed) {
      this.resetChatState();
      this.rootEl = undefined;
    }
    if (!this.closed) this.renderView();
  }

  private isConceptSplit(): boolean {
    return 'concept_id' in this.state.subject && !!this.state.subject.concept_id;
  }

  protected override paneClass(): string {
    return this.isConceptSplit()
      ? 'reka-pane reka-chat-pane reka-chat-split-pane'
      : 'reka-pane reka-chat-pane';
  }

  protected override onMounted(): void {
    if (this.plugin.connection) {
      void this.plugin.store.refreshLearning();
    }
  }

  protected override onBeforeClose(): void {
    this.resetChatState();
    this.rootEl = undefined;
  }

  private resetChatState(): void {
    this.request?.abort();
    this.request = undefined;
    this.userAborted = false;
    this.threads = [];
    this.thread = undefined;
    this.messages = [];
    this.pending = undefined;
    this.loading = false;
    this.streaming = false;
    this.loadedSubjectKey = '';
    this.renderedMessagesKey = '';
    this.renderedContextKey = '';
  }

  private hasValidSubject(): boolean {
    return 'concept_id' in this.state.subject
      ? !!this.state.subject.concept_id
      : !!this.state.subject.evaluation_id;
  }

  protected renderContent(pane: HTMLElement): void {
    if (!this.hasValidSubject()) {
      this.rootEl = undefined;
      pane.empty();
      const empty = pane.createEl('section', { cls: 'reka-centered' });
      empty.createEl('h2', { text: 'No topic selected', attr: { tabindex: '-1', 'data-reka-focus': 'page-heading' } });
      empty.createEl('p', { cls: 'reka-help', text: 'Open a concept or answer evaluation and select Ask a follow-up to start a conversation.' });
      const actions = empty.createDiv({ cls: 'reka-actions' });
      action(actions, 'Open Library', () => { void this.plugin.openLibraryTab(); }, { primary: true, icon: 'book-open' });
      action(actions, 'Open Answers', () => { void this.plugin.openAnswersTab(); }, { icon: 'message-square-text' });
      return;
    }

    const wantSplit = this.isConceptSplit();
    const hasSplit = !!this.conceptPaneEl;
    if (!this.rootEl || !pane.contains(this.rootEl) || wantSplit !== hasSplit) {
      pane.empty();
      this.renderedContextKey = '';
      this.renderedMessagesKey = '';
      this.buildChatScaffold(pane, wantSplit);
    }

    this.renderToolbarAndContext();
    this.renderControls();
    if (!this.streaming) {
      this.renderMessagesIfChanged();
    }

    const subjectKey = chatSubjectKey(this.state.subject);
    if (this.loadedSubjectKey !== subjectKey && !this.loading && this.plugin.auth.token()) {
      this.loadedSubjectKey = subjectKey;
      void this.loadThreads();
    }
  }

  private buildChatScaffold(pane: HTMLElement, split: boolean): void {
    const shell = pane.createDiv({ cls: split ? 'reka-chat-split' : 'reka-chat-tab' });
    this.rootEl = shell;

    if (split) {
      this.conceptPaneEl = shell.createEl('aside', {
        cls: 'reka-chat-concept-pane',
        attr: { 'aria-label': 'Concept reference' },
      });
      this.toolbarEl = undefined;
      this.pickerEl = undefined;
      this.newBtn = undefined;
      this.reloadBtn = undefined;
      this.deleteBtn = undefined;
      this.contextEl = undefined;
    } else {
      this.conceptPaneEl = undefined;
      this.toolbarEl = shell.createDiv({ cls: 'reka-chat-toolbar' });

      const controls = shell.createDiv({ cls: 'reka-chat-thread-bar' });
      this.pickerEl = controls.createEl('select', { attr: { 'aria-label': 'Conversation' } });
      this.pickerEl.onchange = () => {
        const selected = this.threads.find(item => item.id === this.pickerEl!.value);
        void this.loadThread(selected);
      };
      this.newBtn = action(controls, 'New conversation', () => {
        if (this.loading) return;
        this.thread = undefined;
        this.messages = [];
        this.pending = undefined;
        this.statusEl.textContent = '';
        this.renderedMessagesKey = '';
        this.renderControls();
        this.renderMessagesIfChanged();
        this.promptEl.focus();
      }, { icon: 'plus', subtle: true, focus: 'chat-new' });
      this.reloadBtn = action(controls, 'Refresh', () => { void this.loadThreads(this.thread?.id); }, {
        icon: 'refresh-cw', subtle: true, focus: 'chat-reload',
      });
      this.deleteBtn = action(controls, 'Delete', () => { void this.deleteThread(); }, {
        icon: 'trash-2', subtle: true, danger: true, focus: 'chat-delete',
      });

      this.contextEl = shell.createDiv({ cls: 'reka-chat-context-slot' });
    }

    const chatColumn = split ? shell.createDiv({ cls: 'reka-chat-main-pane' }) : shell;

    this.historyEl = chatColumn.createDiv({
      cls: 'reka-chat-feed',
      attr: { 'aria-label': 'Conversation messages', tabindex: '0' },
    });

    const composerWrap = chatColumn.createDiv({ cls: 'reka-chat-composer-wrap' });
    this.statusEl = composerWrap.createEl('p', { cls: 'reka-dialog-status', attr: { role: 'status' } });
    this.formEl = composerWrap.createEl('form', { cls: 'reka-chat-composer' });
    this.promptEl = this.formEl.createEl('textarea', {
      attr: {
        rows: '1',
        maxlength: '12000',
        placeholder: 'Ask a follow-up…',
        'aria-label': 'Your follow-up question',
      },
    });
    this.promptEl.oninput = () => this.resizePrompt();
    this.promptEl.onkeydown = event => {
      if (event.key === 'Enter' && !event.shiftKey && !event.isComposing && !event.altKey && !event.ctrlKey && !event.metaKey) {
        event.preventDefault();
        this.submitPrompt();
      }
    };

    const submitActions = this.formEl.createDiv({ cls: 'reka-actions reka-chat-composer-actions' });
    this.retryBtn = action(submitActions, 'Retry reply', () => {
      if (this.pending) void this.send(this.pending, true);
    }, { icon: 'rotate-cw' });
    this.stopBtn = action(submitActions, 'Stop', () => {
      this.userAborted = true;
      this.request?.abort();
    }, { icon: 'square', danger: true });
    this.sendBtn = action(submitActions, 'Send', () => this.submitPrompt(), { primary: true, icon: 'send', focus: 'chat-send' });
    this.sendBtn.type = 'submit';
    this.formEl.onsubmit = event => {
      event.preventDefault();
      this.submitPrompt();
    };
  }

  private resizePrompt(): void {
    this.promptEl.style.height = 'auto';
    this.promptEl.style.height = `${Math.min(this.promptEl.scrollHeight, 180)}px`;
  }

  private submitPrompt(): void {
    const content = this.promptEl.value.trim();
    if (!content || this.loading || !!this.pending) return;
    void this.send({ id: crypto.randomUUID(), content }, false);
  }

  private renderToolbarAndContext(): void {
    const store = this.plugin.store;
    const isConcept = 'concept_id' in this.state.subject;
    const conceptId = this.state.conceptId ?? ('concept_id' in this.state.subject ? this.state.subject.concept_id : undefined);
    const concept = conceptId ? store.findConcept(conceptId) : undefined;
    const evalEntry = 'evaluation_id' in this.state.subject
      ? store.findEvaluation(this.state.subject.evaluation_id)
      : undefined;
    const notePath = this.state.notePath
      ?? (concept ? (store.resolvedNotePaths().get(concept.noteId) ?? (concept.notePath ? store.localSourcePath(concept.notePath) : undefined)) : undefined);
    const attemptId = this.state.attemptId ?? evalEntry?.id;

    const contextSignature = JSON.stringify([
      this.state.topic,
      isConcept,
      concept?.id,
      concept?.title,
      concept?.statement,
      store.learningLoading,
      evalEntry?.id,
      evalEntry?.result?.overall,
      evalEntry?.result?.transcript,
      notePath,
      attemptId,
    ]);
    if (this.renderedContextKey === contextSignature) return;
    this.renderedContextKey = contextSignature;

    if (this.conceptPaneEl) {
      this.renderConceptSplitPane(this.conceptPaneEl, conceptId, notePath);
      return;
    }

    if (this.toolbarEl) {
      this.toolbarEl.empty();
      const titleGroup = this.toolbarEl.createDiv({ cls: 'reka-chat-title-group' });
      const badgeRow = titleGroup.createDiv({ cls: 'reka-badge-row' });
      pill(badgeRow, 'Answer follow-up', 'done');
      titleGroup.createEl('h2', {
        cls: 'reka-chat-topic',
        text: this.state.topic,
        attr: { tabindex: '-1', 'data-reka-focus': 'page-heading' },
      });

      const links = this.toolbarEl.createDiv({ cls: 'reka-actions' });
      if (conceptId) {
        action(links, 'Open concept', () => {
          void this.plugin.openConceptTab(conceptId, notePath, concept?.title ?? this.state.topic);
        }, { icon: 'lightbulb', subtle: true, focus: 'chat-open-concept' });
      }
      if (attemptId) {
        action(links, 'Open answer', () => {
          void this.plugin.openAnswerTab(attemptId, this.state.topic);
        }, { icon: 'message-square-text', subtle: true, focus: 'chat-open-answer' });
      }
      if (notePath) {
        action(links, 'Open source note', () => {
          void this.plugin.openSourceNote(notePath, this.leaf).catch(error => new Notice(messageOf(error)));
        }, { icon: 'file-text', subtle: true, focus: 'chat-open-source' });
      }
    }

    if (this.contextEl) {
      this.contextEl.empty();
      if (evalEntry) {
        const details = this.contextEl.createEl('details', { cls: 'reka-chat-context-card' });
        details.open = true;
        details.createEl('summary', { text: 'Answer & grading context' });
        const body = details.createDiv({ cls: 'reka-chat-context-body' });
        if (evalEntry.prompt?.question) {
          body.createEl('p', { cls: 'reka-chat-context-question', text: evalEntry.prompt.question });
        }
        const transcript = typeof evalEntry.result.transcript === 'string' ? evalEntry.result.transcript : '';
        if (transcript) {
          const quote = body.createEl('blockquote');
          quote.createEl('p', { text: transcript });
        }
        const feedback = typeof evalEntry.result.feedback_spoken === 'string'
          ? evalEntry.result.feedback_spoken
          : typeof evalEntry.result.explanation === 'string' ? evalEntry.result.explanation : '';
        if (feedback) body.createEl('p', { cls: 'reka-help', text: feedback });
      }
    }
  }

  private renderConceptSplitPane(pane: HTMLElement, conceptId: string | undefined, notePath: string | undefined): void {
    const store = this.plugin.store;
    pane.empty();

    const concept = conceptId ? store.findConcept(conceptId) : undefined;
    if (!concept) {
      if (store.learningLoading || !store.concepts) {
        pane.createEl('p', { cls: 'reka-stage-loader', text: 'Loading concept…', attr: { role: 'status' } });
      } else {
        pane.createEl('h3', { cls: 'reka-chat-concept-title', text: this.state.topic });
        pane.createEl('p', { cls: 'reka-help', text: 'Concept details are unavailable right now.' });
      }
      return;
    }

    pane.createEl('h3', { cls: 'reka-chat-concept-title', text: concept.title });
    if (concept.statement) {
      const statementEl = pane.createDiv({ cls: 'reka-chat-concept-statement' });
      void renderMarkdownOrText(this.plugin.app, statementEl, concept.statement, notePath ?? '', this);
    } else {
      pane.createEl('p', { cls: 'reka-help', text: 'No concept explanation recorded.' });
    }
  }

  private renderControls(): void {
    if (this.pickerEl && this.newBtn && this.reloadBtn && this.deleteBtn) {
      const active = this.contentEl.ownerDocument.activeElement;
      const pickerFocused = active === this.pickerEl;

      this.pickerEl.empty();
      this.pickerEl.createEl('option', { text: 'New conversation', attr: { value: '' } });
      for (const thread of this.threads) {
        this.pickerEl.createEl('option', {
          text: new Date(thread.createdAt).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' }),
          attr: { value: thread.id },
        });
      }
      this.pickerEl.value = this.thread?.id ?? '';
      if (pickerFocused) this.pickerEl.focus();

      this.pickerEl.disabled = this.newBtn.disabled = this.reloadBtn.disabled = this.loading;
      this.deleteBtn.hidden = !this.thread;
      this.deleteBtn.disabled = this.loading;
    }

    this.promptEl.disabled = this.sendBtn.disabled = this.loading || !!this.pending;
    this.sendBtn.hidden = this.streaming;
    this.stopBtn.hidden = !this.streaming;
    this.retryBtn.hidden = !this.pending || this.streaming;
    this.retryBtn.disabled = this.loading;
  }

  private renderMessagesIfChanged(force = false): void {
    const signature = JSON.stringify([
      this.thread?.id ?? '',
      this.loading,
      this.messages.map(m => [m.id, m.role, m.content.length]),
    ]);
    if (!force && this.renderedMessagesKey === signature) return;
    this.renderedMessagesKey = signature;

    this.historyEl.empty();
    const inner = this.historyEl.createDiv({ cls: 'reka-chat-feed-inner' });

    if (!this.messages.length) {
      const empty = inner.createDiv({ cls: 'reka-chat-empty' });
      empty.createEl('p', {
        cls: 'reka-help',
        text: this.loading
          ? 'Loading conversation…'
          : 'Ask a follow-up question below to explore this further.',
      });
      if (!this.loading && !this.isConceptSplit()) {
        const chips = empty.createDiv({ cls: 'reka-starter-chips' });
        for (const prompt of evaluationStarters) {
          action(chips, prompt, () => {
            if (this.loading || this.pending) return;
            void this.send({ id: crypto.randomUUID(), content: prompt }, false);
          }, { subtle: true });
        }
      }
      return;
    }

    for (const message of this.messages) {
      this.addMessage(inner, message.role, message.content);
    }
    this.historyEl.scrollTop = this.historyEl.scrollHeight;
  }

  private addMessage(container: HTMLElement, role: ChatMessage['role'], content: string): HTMLElement {
    const row = container.createEl('div', {
      cls: `reka-chat-turn reka-chat-turn-${role}`,
    });
    const body = row.createDiv({ cls: 'reka-chat-turn-body' });
    if (content) {
      void renderMarkdownOrText(this.plugin.app, body, content, this.state.notePath ?? '', this);
    }
    return body;
  }

  private async loadThreads(id?: string): Promise<void> {
    await this.run(async () => {
      const threads = await this.plugin.learningAi.threads(this.state.subject);
      if (this.closed) return;
      this.threads = threads;
      await this.read(id ? this.threads.find(item => item.id === id) : this.threads[0]);
    });
  }

  private async loadThread(thread?: ChatThread): Promise<void> {
    await this.run(() => this.read(thread));
  }

  private async read(thread?: ChatThread): Promise<void> {
    const messages = thread ? await this.plugin.learningAi.readThread(thread.id) : [];
    if (this.closed) return;
    if (thread?.id !== this.thread?.id) {
      this.promptEl.value = '';
      this.resizePrompt();
    }
    this.thread = thread;
    this.messages = messages;
    this.pending = undefined;
    const latestQuestion = [...messages].reverse().find(message => message.role === 'user');
    const prefix = thread ? `${thread.id}:` : '';
    if (latestQuestion && prefix && latestQuestion.id.startsWith(prefix) &&
      !messages.some(message => message.id === `${latestQuestion.id}:answer`)) {
      this.pending = { id: latestQuestion.id.slice(prefix.length), content: latestQuestion.content };
      this.statusEl.textContent = 'The last question has no saved reply. A retry may incur AI usage again.';
    }
  }

  private async deleteThread(): Promise<void> {
    const thread = this.thread;
    if (!thread || !window.confirm('Delete this conversation and all of its messages?')) return;
    await this.run(async () => {
      await this.plugin.learningAi.deleteThread(thread.id);
      if (this.closed) return;
      this.threads = this.threads.filter(item => item.id !== thread.id);
      this.thread = undefined;
      this.messages = [];
      this.pending = undefined;
      this.promptEl.value = '';
      this.resizePrompt();
      this.statusEl.textContent = 'Conversation deleted.';
    });
  }

  private async send(input: ChatInput, retrying: boolean): Promise<void> {
    if (this.loading || this.closed || (!retrying && this.pending)) return;
    await this.run(async () => {
      const thread = this.thread ?? await this.plugin.learningAi.createThread(this.state.subject);
      if (this.closed) return;
      if (!this.thread) this.threads = [thread, ...this.threads];
      this.thread = thread;
      this.pending = input;
      const messageId = `${thread.id}:${input.id}`;
      if (!this.messages.some(message => message.id === messageId)) {
        this.messages.push({ id: messageId, role: 'user', content: input.content });
      }
      this.promptEl.value = '';
      this.resizePrompt();
      this.streaming = true;
      this.userAborted = false;
      this.renderControls();
      this.renderMessagesIfChanged(true);

      const inner = this.historyEl.querySelector<HTMLElement>('.reka-chat-feed-inner') ?? this.historyEl;
      const output = this.addMessage(inner, 'assistant', '');
      output.classList.add('reka-chat-streaming');
      this.historyEl.scrollTop = this.historyEl.scrollHeight;
      this.statusEl.textContent = 'Waiting for a reply…';

      const controller = new AbortController();
      this.request = controller;
      const timeout = setTimeout(() => controller.abort(), 6 * 60_000);
      try {
        const reply = await this.plugin.learningAi.reply(thread.id, input, controller.signal, delta => {
          if (this.closed) return;
          const follow = this.historyEl.scrollHeight - this.historyEl.scrollTop - this.historyEl.clientHeight < 64;
          output.append(delta);
          if (follow) this.historyEl.scrollTop = this.historyEl.scrollHeight;
        });
        if (this.closed) return;
        this.messages.push(reply);
        this.pending = undefined;
        this.statusEl.textContent = '';
      } catch (error) {
        if (this.closed) return;
        const stored = await this.plugin.learningAi.readThread(thread.id).catch(() => null);
        if (this.closed) return;
        if (stored?.some(message => message.id === `${messageId}:answer`)) {
          this.messages = stored;
          this.pending = undefined;
          this.statusEl.textContent = '';
        } else {
          this.statusEl.textContent = this.userAborted
            ? 'Generation stopped. You can retry the reply if needed.'
            : `${controller.signal.aborted ? 'The reply timed out.' : aiMessage(error)} Retrying may incur AI usage again.`;
        }
      } finally {
        clearTimeout(timeout);
        this.request = undefined;
        this.streaming = false;
        this.userAborted = false;
      }
    });
  }

  private async run(work: () => Promise<void>): Promise<void> {
    if (this.loading || this.closed) return;
    this.loading = true;
    this.statusEl.textContent = '';
    this.renderControls();
    this.renderMessagesIfChanged();
    try {
      await work();
    } catch (error) {
      if (!this.closed) this.statusEl.textContent = aiMessage(error);
    } finally {
      this.loading = false;
      if (!this.closed) {
        this.renderControls();
        this.renderMessagesIfChanged(true);
      }
    }
  }
}
