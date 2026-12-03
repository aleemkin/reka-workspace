import { Notice, Platform, Plugin, FuzzySuggestModal, Menu, TAbstractFile, TFile, TFolder, WorkspaceLeaf, requestUrl } from 'obsidian';
import type { ChatSubject } from './api/learning-ai';
import { LearningAi } from './api/learning-ai';
import { messageOf, RekaApi } from './api/client';
import { SERVER, type RemoteVault } from './api/models';
import { SpeechPlayback } from './audio/speech';
import { ChatGPTConnection } from './auth/chatgpt';
import { Auth } from './auth/session';
import { AnswerDetailView } from './features/answers/answer-view';
import { AnswersView } from './features/answers/answers-view';
import { RekaTabView } from './features/base-view';
import { ChatView } from './features/chat/view';
import { ConceptView } from './features/library/concept-view';
import { collectMarkdownPaths, formatEnrollmentResult, summarizeEnrollment } from './features/library/enrollment';
import { FileExplorerPauseBadges } from './features/library/explorer-badges';
import { LibraryView } from './features/library/library-view';
import { NoteView } from './features/library/note-view';
import { MobileNavbarController } from './features/mobile-bar';
import { PracticeView } from './features/practice/view';
import { ProgressView } from './features/progress/progress-view';
import { defaultSettings, type Settings } from './features/settings/state';
import { RekaSettingsTab } from './features/settings/tab';
import { SettingsView } from './features/settings/view';
import { SyncView } from './features/sync/sync-view';
import {
  ALL_REKA_VIEWS,
  ANSWERS_VIEW,
  ANSWER_VIEW,
  CHAT_VIEW,
  CONCEPT_VIEW,
  LIBRARY_VIEW,
  NOTE_VIEW,
  PRACTICE_VIEW,
  PROGRESS_VIEW,
  SETTINGS_VIEW,
  SYNC_VIEW,
  chatSubjectKey,
  openRekaTab,
  openSourceFile,
} from './features/workspace';
import { enforceRekaTabLimit, touchRekaLeaf } from './features/tab-limit';
import { RekaStore } from './state/store';
import type { Binding } from './sync/types';
import { VaultSync, queueRename } from './sync/vault';

const SYNC_QUIET_MS = 10_000;

/**
 * Reka Obsidian Plugin.
 *
 * Provides spaced retrieval practice, PouchDB sync with CouchDB, audio answer recording,
 * dedicated concept & follow-up tutor tabs, and ChatGPT PKCE integration directly inside Obsidian.
 */
export default class RekaPlugin extends Plugin {
  declare settings: Settings;
  auth!: Auth;
  api!: RekaApi;
  speechPlayback!: SpeechPlayback;
  learningAi!: LearningAi;
  chatGPT!: ChatGPTConnection;
  store!: RekaStore;
  mobileBar!: MobileNavbarController;
  busy = false;
  restoring = true;
  status = '';

  private tab!: RekaSettingsTab;
  private statusBar!: HTMLElement;
  private active = true;
  private ready = false;
  private timer: number | null = null;
  private dirty = false;
  private saving: Promise<void> = Promise.resolve();
  private openingPractice?: Promise<WorkspaceLeaf>;
  private activeSync?: VaultSync;
  private stopWatch?: () => void;
  private watching?: string;
  private explorerBadges?: FileExplorerPauseBadges;
  private stopExplorerSync?: () => void;

  get connection(): Binding | null {
    const binding = this.settings.binding;
    return binding && this.auth.token() && this.auth.session?.user.id === binding.ownerId ? binding : null;
  }

  async onload(): Promise<void> {
    this.settings = loadSettings(await this.loadData());
    await this.save();
    const key = `reka-${this.settings.installationId}`;
    this.auth = new Auth({
      get: name => this.app.secretStorage.getSecret(name),
      set: (name, value) => this.app.secretStorage.setSecret(name, value),
    }, key, () => this.onAuthChanged());
    this.api = new RekaApi(async request => {
      const response = await requestUrl({ ...request, throw: false });
      let json: unknown = null;
      try { json = JSON.parse(response.text); } catch {}
      return { status: response.status, json };
    }, () => this.auth.token(), token => this.auth.expire(token));
    this.speechPlayback = new SpeechPlayback(this.api);
    this.learningAi = new LearningAi(this.api);
    this.store = new RekaStore(this, message => {
      if (this.active) new Notice(message);
    });
    this.explorerBadges = new FileExplorerPauseBadges(this);
    this.stopExplorerSync = this.store.subscribe(() => this.explorerBadges?.schedule());
    this.mobileBar = new MobileNavbarController(this);

    const hostKey = 'reka-chatgpt-host-id';
    const savedHost = this.app.secretStorage.getSecret(hostKey);
    const host = savedHost || `urn:uuid:${crypto.randomUUID()}`;
    if (!savedHost) this.app.secretStorage.setSecret(hostKey, host);
    this.chatGPT = new ChatGPTConnection(
      this.api,
      () => this.auth.token(),
      host,
      url => require('electron').shell.openExternal(url),
      () => this.render(),
    );

    this.registerView(PRACTICE_VIEW, leaf => new PracticeView(leaf, this));
    this.registerView(LIBRARY_VIEW, leaf => new LibraryView(leaf, this));
    this.registerView(NOTE_VIEW, leaf => new NoteView(leaf, this));
    this.registerView(CONCEPT_VIEW, leaf => new ConceptView(leaf, this));
    this.registerView(CHAT_VIEW, leaf => new ChatView(leaf, this));
    this.registerView(ANSWERS_VIEW, leaf => new AnswersView(leaf, this));
    this.registerView(ANSWER_VIEW, leaf => new AnswerDetailView(leaf, this));
    this.registerView(PROGRESS_VIEW, leaf => new ProgressView(leaf, this));
    this.registerView(SYNC_VIEW, leaf => new SyncView(leaf, this));
    this.registerView(SETTINGS_VIEW, leaf => new SettingsView(leaf, this));

    this.addRibbonIcon('mic', 'Open Reka', () => { void this.openHomeTab(); });

    this.addCommand({ id: 'practice', name: 'Practice your vault', callback: () => { void this.openPracticeTab(); } });
    this.addCommand({ id: 'open-library', name: 'Open library', callback: () => { void this.openLibraryTab(); } });
    this.addCommand({ id: 'open-answers', name: 'Open answers', callback: () => { void this.openAnswersTab(); } });
    this.addCommand({ id: 'learning-map', name: 'Open learning progress', callback: () => { void this.openProgressTab(); } });
    this.addCommand({
      id: 'practice-note',
      name: 'Practice current note',
      checkCallback: checking => {
        const file = this.app.workspace.getActiveFile();
        if (!file || file.extension !== 'md') return false;
        if (!checking) void this.practiceNote(file).catch(error => this.fail(error));
        return true;
      },
    });
    this.addCommand({
      id: 'toggle-note-enrollment',
      name: 'Pause or resume practice for current note',
      checkCallback: checking => {
        const file = this.app.workspace.getActiveFile();
        if (!file || file.extension !== 'md' || !this.connection?.connected) return false;
        const note = this.store.findNoteForPath(file.path);
        if (this.store.notes && note?.lifecycle !== 'active') return false;
        if (!checking) {
          const enrolled = note ? !note.enrolled : false;
          void this.updateEnrollment([file.path], enrolled);
        }
        return true;
      },
    });
    this.addCommand({ id: 'sync-notes', name: 'Sync notes now', callback: () => this.syncNow() });
    this.addCommand({ id: 'sign-in', name: 'Sign in with Google', callback: () => { void this.signIn(); } });
    this.addCommand({ id: 'sync-status', name: 'Open sync and preparation', callback: () => { void this.openSyncTab(); } });
    this.addCommand({ id: 'download-vault', name: 'Download a vault from Reka', callback: () => { void this.downloadVault().catch(error => this.fail(error)); } });

    this.registerEvent(this.app.workspace.on('active-leaf-change', leaf => {
      if (leaf && (ALL_REKA_VIEWS as readonly string[]).includes(leaf.getViewState().type)) {
        touchRekaLeaf(leaf);
      }
    }));
    this.registerEvent(this.app.workspace.on('file-menu', (menu, file) => {
      if (file instanceof TFile || file instanceof TFolder) this.addFileOrFolderActions(menu, [file]);
    }));
    this.registerEvent(this.app.workspace.on('files-menu', (menu, files) => {
      this.addFileOrFolderActions(menu, files);
    }));
    this.registerEvent(this.app.workspace.on('layout-change', () => {
      this.explorerBadges?.schedule();
    }));
    this.registerEvent(this.app.workspace.on('editor-menu', (menu, _editor, info) => {
      if (info.file) this.addNoteActions(menu, info.file);
    }));

    this.tab = new RekaSettingsTab(this.app, this);
    this.addSettingTab(this.tab);

    this.statusBar = this.addStatusBarItem();
    this.statusBar.addClass('reka-status');
    this.statusBar.setAttribute('role', 'button');
    this.statusBar.tabIndex = 0;
    this.statusBar.onclick = () => { void this.openSyncTab(); };
    this.statusBar.onkeydown = event => {
      if (event.key !== 'Enter' && event.key !== ' ') return;
      event.preventDefault();
      this.statusBar.click();
    };

    this.registerObsidianProtocolHandler('reka/auth', params => {
      void this.finishSignIn(params).catch(error => this.fail(error));
    });
    this.registerEvent(this.app.vault.on('create', () => this.changed()));
    this.registerEvent(this.app.vault.on('modify', () => this.changed()));
    this.registerEvent(this.app.vault.on('delete', () => this.changed()));
    this.registerEvent(this.app.vault.on('rename', (file, oldPath) => {
      if (this.ready && this.connection) {
        queueRename(this.connection, oldPath, file.path);
        void this.save().catch(error => this.fail(error));
      }
      this.changed();
    }));
    this.registerDomEvent(document, 'visibilitychange', () => {
      if (!document.hidden) this.schedule();
    });
    if (Platform.isAndroidApp) {
      this.registerDomEvent(document, 'backbutton' as keyof DocumentEventMap, event => {
        if (this.handleAndroidBack()) {
          event.preventDefault();
          event.stopImmediatePropagation();
        }
      }, { capture: true });
    }
    this.registerInterval(window.setInterval(() => this.schedule(), 5 * 60_000));
    this.app.workspace.onLayoutReady(() => {
      this.ready = true;
      this.mobileBar.init();
      this.explorerBadges?.schedule();
      void this.restore();
    });
    this.render();
  }

  private handleAndroidBack(): boolean {
    if (document.querySelector('.modal-container, .menu, .suggestion-container, .popover')) return false;
    const left = this.app.workspace.leftSplit as { collapsed?: boolean } | null;
    const right = this.app.workspace.rightSplit as { collapsed?: boolean } | null;
    if (left && left.collapsed === false) return false;
    if (right && right.collapsed === false) return false;
    const active = this.app.workspace.getActiveViewOfType(RekaTabView);
    return active ? active.handleSystemBack() : false;
  }

  private addFileOrFolderActions(menu: Menu, targets: readonly TAbstractFile[]): void {
    if (targets.length === 1 && targets[0] instanceof TFile) {
      this.addNoteActions(menu, targets[0]);
      return;
    }
    const paths = collectMarkdownPaths(targets);
    if (paths.length) this.addEnrollmentActions(menu, targets, paths);
  }

  private addNoteActions(menu: Menu, file: TFile): void {
    if (file.extension !== 'md') return;
    menu.addItem(item => item.setTitle('Practice this note').setIcon('mic').setSection('reka')
      .onClick(() => { void this.practiceNote(file).catch(error => this.fail(error)); }));
    menu.addItem(item => item.setTitle('View learning status').setIcon('graduation-cap').setSection('reka')
      .onClick(() => { void this.openNoteTab(file.path); }));
    const paths = collectMarkdownPaths([file]);
    if (paths.length) this.addEnrollmentActions(menu, [file], paths);
  }

  private addEnrollmentActions(menu: Menu, targets: readonly TAbstractFile[], paths: readonly string[]): void {
    if (!this.connection?.connected) return;
    const isBatch = targets.length > 1 || targets.some(target => target instanceof TFolder);
    const notes = this.store.notes;
    if (!notes) {
      void this.store.refreshNotes();
      menu.addItem(item => item.setTitle(isBatch ? 'Pause practice for folder' : 'Pause practice')
        .setIcon('pause').setSection('reka').onClick(() => { void this.updateEnrollment(paths, false); }));
      menu.addItem(item => item.setTitle(isBatch ? 'Resume practice for folder' : 'Resume practice')
        .setIcon('play').setSection('reka').onClick(() => { void this.updateEnrollment(paths, true); }));
      return;
    }

    const summary = summarizeEnrollment(paths, notes, this.store.resolvedNotePaths());
    if (!summary.tracked) return;

    if (summary.enrolledCount > 0) {
      const label = isBatch
        ? `Pause practice (${summary.enrolledCount} ${summary.enrolledCount === 1 ? 'note' : 'notes'})`
        : 'Pause practice';
      menu.addItem(item => item.setTitle(label).setIcon('pause').setSection('reka')
        .onClick(() => { void this.updateEnrollment(paths, false); }));
    }
    if (summary.pausedCount > 0) {
      const label = isBatch
        ? `Resume practice (${summary.pausedCount} ${summary.pausedCount === 1 ? 'note' : 'notes'})`
        : 'Resume practice';
      menu.addItem(item => item.setTitle(label).setIcon('play').setSection('reka')
        .onClick(() => { void this.updateEnrollment(paths, true); }));
    }
  }

  private async updateEnrollment(paths: readonly string[], enrolled: boolean): Promise<void> {
    try {
      const result = await this.store.setPathsEnrollment(paths, enrolled);
      if (this.active) new Notice(formatEnrollmentResult(enrolled, result));
    } catch (error) {
      this.fail(error);
    }
  }

  private async practiceNote(file: TFile): Promise<void> {
    const binding = this.connection;
    if (binding?.connected) {
      const notes = await this.api.notes(binding.vaultId);
      if (this.connection !== binding) return;
      const beforeMove = binding.renames.find(move => move.to === file.path)?.from;
      const note = notes.find(row => row.path === file.path) ?? notes.find(row => row.path === beforeMove);
      if (note?.lifecycle === 'active' && note.enrolled && note.extractionState === 'done') {
        await this.openPracticeTab(note.id, file.basename, file);
        return;
      }
    }
    await this.openNoteTab(file.path);
  }

  async openHomeTab(): Promise<void> {
    try {
      await openRekaTab(this, PRACTICE_VIEW);
      this.store.openOverview();
    } catch (error) {
      this.fail(error);
    }
  }

  async openPracticeTab(noteId?: string, title?: string, file?: TFile): Promise<void> {
    try {
      this.openingPractice ??= this.revealPractice(file).finally(() => { this.openingPractice = undefined; });
      await this.openingPractice;
      await this.store.startPractice(noteId, title ?? file?.basename);
    } catch (error) {
      this.fail(error);
    }
  }

  private async revealPractice(file?: TFile): Promise<WorkspaceLeaf> {
    const workspace = this.app.workspace;
    let leaf = workspace.getLeavesOfType(PRACTICE_VIEW)[0];
    if (!leaf && file && !Platform.isMobile) {
      let source = workspace.getLeavesOfType('markdown').find(candidate => candidate.getViewState().state?.file === file.path);
      if (!source) {
        source = workspace.getLeaf('tab');
        await source.openFile(file);
      }
      leaf = workspace.createLeafBySplit(source, 'vertical', false);
    }
    leaf ??= workspace.getLeaf('tab');
    await leaf.loadIfDeferred();
    if (!(leaf.view instanceof PracticeView)) await leaf.setViewState({ type: PRACTICE_VIEW, active: true });
    touchRekaLeaf(leaf);
    enforceRekaTabLimit(workspace, ALL_REKA_VIEWS, { keepLeaf: leaf });
    await workspace.revealLeaf(leaf);
    return leaf;
  }

  async openLibraryTab(): Promise<void> {
    try { await openRekaTab(this, LIBRARY_VIEW); }
    catch (error) { this.fail(error); }
  }

  async openNoteTab(path: string, conceptId?: string): Promise<void> {
    try {
      await openRekaTab(
        this,
        NOTE_VIEW,
        { path, conceptId },
        state => state?.path === path,
      );
    } catch (error) {
      this.fail(error);
    }
  }

  async openConceptTab(conceptId: string, notePath?: string, title?: string, options?: { newTab?: boolean }): Promise<void> {
    try {
      await openRekaTab(
        this,
        CONCEPT_VIEW,
        { conceptId, notePath, title },
        options?.newTab ? undefined : state => state?.conceptId === conceptId,
        options,
      );
    } catch (error) {
      this.fail(error);
    }
  }

  async openChatTab(
    subject: ChatSubject,
    topic: string,
    context?: { conceptId?: string; notePath?: string; attemptId?: string },
  ): Promise<void> {
    if (!this.active || !this.auth.token()) return;
    try {
      const targetKey = chatSubjectKey(subject);
      await openRekaTab(
        this,
        CHAT_VIEW,
        {
          subject,
          topic,
          conceptId: context?.conceptId,
          notePath: context?.notePath,
          attemptId: context?.attemptId,
        },
        state => {
          const existing = state?.subject as ChatSubject | undefined;
          return !!existing && typeof existing === 'object' && chatSubjectKey(existing) === targetKey;
        },
      );
    } catch (error) {
      this.fail(error);
    }
  }

  async openAnswersTab(attemptId?: string): Promise<void> {
    try { await openRekaTab(this, ANSWERS_VIEW, attemptId ? { attemptId } : undefined); }
    catch (error) { this.fail(error); }
  }

  async openAnswerTab(attemptId: string, title?: string): Promise<void> {
    try {
      await openRekaTab(
        this,
        ANSWER_VIEW,
        { attemptId, title },
        state => state?.attemptId === attemptId,
      );
    } catch (error) {
      this.fail(error);
    }
  }

  async openProgressTab(): Promise<void> {
    try { await openRekaTab(this, PROGRESS_VIEW); }
    catch (error) { this.fail(error); }
  }

  async openSyncTab(focusRecovery = false): Promise<void> {
    try { await openRekaTab(this, SYNC_VIEW, focusRecovery ? { focusRecovery: true } : undefined); }
    catch (error) { this.fail(error); }
  }

  async openSettingsTab(): Promise<void> {
    try { await openRekaTab(this, SETTINGS_VIEW); }
    catch (error) { this.fail(error); }
  }

  openSourceNote(path: string, sourceLeaf?: WorkspaceLeaf): Promise<void> {
    return openSourceFile(this, path, sourceLeaf);
  }

  openAiRecovery(): void {
    if (!this.active || !this.auth.token()) return;
    void this.openSyncTab(true);
  }

  onunload(): void {
    this.active = false;
    this.stopExplorerSync?.();
    this.explorerBadges?.dispose();
    this.mobileBar?.dispose();
    this.store?.dispose();
    this.speechPlayback?.clear();
    this.chatGPT?.cancel();
    this.activeSync?.stop();
    this.stopWatch?.();
    if (this.timer !== null) window.clearTimeout(this.timer);
    for (const type of ALL_REKA_VIEWS) {
      this.app.workspace.detachLeavesOfType(type);
    }
  }

  async save(): Promise<void> {
    const snapshot = JSON.parse(JSON.stringify(this.settings)) as Settings;
    this.saving = this.saving.catch(() => {}).then(() => this.saveData(snapshot));
    await this.saving;
  }

  render(): void {
    if (!this.active) return;
    this.statusBar?.setText(this.busy ? 'Reka · working' : this.connection ? 'Reka' : 'Reka · setup');
    this.statusBar?.setAttribute('aria-label', `Open Reka sync and preparation. ${this.status}`);
    if (this.tab?.containerEl.isShown()) this.tab.sync();
    this.store?.syncWithPlugin();
  }

  private async restore(): Promise<void> {
    try {
      await this.auth.restore(this.api);
      if (!this.active) return;
      this.onAuthChanged();
      if (this.auth.token()) await this.connect();
      this.schedule();
    } catch (error) {
      this.status = messageOf(error);
    } finally {
      this.restoring = false;
      this.render();
    }
  }

  private onAuthChanged(): void {
    this.speechPlayback?.clear();
    if (!this.active) return;
    this.chatGPT.cancel();
    this.activeSync?.stop();
    this.stopWatch?.(); this.stopWatch = undefined; this.watching = undefined;
    const user = this.auth.session?.user;
    const binding = this.settings.binding;
    if (user && binding && user.id !== binding.ownerId) {
      this.settings.autoSync = false;
      this.settings.binding = null;
      this.settings.lastSyncedAt = null;
      void this.save().catch(error => this.fail(error));
      this.status = 'Signed in with a different account. Connect this vault before syncing.';
    } else this.status = '';
    this.render();
  }

  async signIn(): Promise<void> {
    if (this.busy) return;
    try {
      if (['localhost', '127.0.0.1', '[::1]'].includes(new URL(SERVER).hostname)) {
        await this.auth.development(this.api);
        await this.connect();
        return;
      }
      const url = await this.auth.begin();
      if (!this.active) return;
      window.open(url, '_blank');
      this.status = 'Complete Google sign-in in your browser, then return to Obsidian.';
      this.render();
    } catch (error) { this.fail(error); }
  }

  private async finishSignIn(params: Record<string, string>): Promise<void> {
    if (this.busy || !this.active) return;
    if (await this.auth.callback(params, this.api)) {
      new Notice('Signed in to Reka.');
      await this.connect();
      this.schedule();
    }
  }

  async signOut(): Promise<void> {
    if (this.busy) return;
    this.speechPlayback.clear();
    this.chatGPT.cancel();
    this.busy = true;
    this.settings.autoSync = false;
    this.render();
    let revoked = true;
    try {
      if (this.auth.token()) await this.api.request('POST', 'auth/logout');
    } catch { revoked = false; }
    finally {
      this.activeSync?.stop(); this.stopWatch?.(); this.stopWatch = undefined; this.watching = undefined;
      this.speechPlayback.clear();
      this.auth.clear();
      try { await this.save(); } catch (error) { this.fail(error); }
      this.busy = false;
      this.status = revoked ? 'Signed out. Synced notes remain in your Reka account.'
        : 'Signed out locally. The server session could not be revoked; it expires within 24 hours.';
      this.render();
    }
  }

  async connect(): Promise<void> {
    const owner = this.auth.session?.user.id;
    if (!owner || this.busy) return;
    this.busy = true;
    try {
      const sync = new VaultSync(this.app, this.api, this.settings.installationId);
      const saved = await sync.connection(owner);
      const vaultId = saved ?? (this.settings.binding?.ownerId === owner ? this.settings.binding.vaultId : undefined) ?? crypto.randomUUID();
      const name = this.app.vault.getName();
      const previous = this.settings.binding?.ownerId === owner && this.settings.binding.vaultId === vaultId ? this.settings.binding : undefined;
      this.settings.binding = { ownerId: owner, vaultId, localName: name, receipts: previous?.receipts ?? {}, renames: previous?.renames ?? [], connected: false };
      await this.save();
      const vault = await this.api.connect(vaultId, name);
      if (!this.active || this.auth.session?.user.id !== owner) return;
      if (vault.user_id !== owner) throw new Error('Vault ownership could not be verified.');
      this.settings.binding.connected = true;
      await this.save();
    } finally {
      this.busy = false;
      this.schedule();
      this.render();
    }
  }

  async downloadVault(): Promise<void> {
    const owner = this.auth.session?.user.id;
    if (!owner || this.busy) return;
    const selected = await new VaultPicker(this.app, await this.api.vaults()).choose();
    if (!selected) return;
    if (!this.active || this.busy || this.auth.session?.user.id !== owner) return;
    const existing = await new VaultSync(this.app, this.api, this.settings.installationId).connection(owner);
    if (existing !== selected && this.app.vault.getMarkdownFiles().length) throw new Error('Download this vault into an empty local vault.');
    if (existing && existing !== selected) await new VaultSync(this.app, this.api, this.settings.installationId).resetEmptyConnection(owner);
    if (this.settings.binding?.vaultId !== selected) this.settings.autoSync = false;
    this.settings.binding = { ownerId: owner, vaultId: selected, localName: this.app.vault.getName(), receipts: {}, renames: [], connected: true };
    await this.save();
    await this.syncNotes(false);
  }

  async reconnectName(): Promise<void> {
    if (this.busy || !this.settings.binding) return;
    this.busy = true;
    this.render();
    try {
      this.checkOwner();
      const name = this.app.vault.getName();
      await this.api.connect(this.settings.binding.vaultId, name);
      this.settings.binding.localName = name;
      await this.save();
      this.status = 'Vault name updated. Source links will use the new name.';
    } catch (error) { this.fail(error); }
    finally { this.busy = false; this.render(); }
  }

  syncNow(): void {
    if (this.connection) void this.syncNotes(false);
    else void this.openSyncTab();
  }

  private checkOwner(): void {
    if (!this.active) throw new Error('Sync stopped because the plugin was closed.');
    if (!this.auth.token()) throw new Error('Sign in to Reka before syncing.');
    if (!this.settings.binding || this.settings.binding.ownerId !== this.auth.session?.user.id) {
      throw new Error('Connect this vault to the signed-in Reka account first.');
    }
  }

  private async syncNotes(automatic: boolean): Promise<void> {
    if (this.busy || !this.active || !this.ready) return;
    if (automatic && (!this.settings.autoSync || !this.auth.token() || !this.settings.binding?.connected)) return;
    this.busy = true;
    this.dirty = false;
    this.render();
    try {
      this.checkOwner();
      const binding = this.settings.binding!;
      if (binding.localName !== this.app.vault.getName()) throw new Error('The local vault was renamed. Update its name in Reka settings before syncing.');

      const vault = await this.api.connect(binding.vaultId, binding.localName);
      if (vault.id !== binding.vaultId || vault.user_id !== binding.ownerId) throw new Error('Vault ownership could not be verified.');
      this.activeSync = new VaultSync(this.app, this.api, this.settings.installationId, binding.renames.slice());
      const result = await this.activeSync.run(binding.ownerId, binding.vaultId);
      this.checkOwner();
      binding.renames = binding.renames.filter(move => !result.files[move.to] || result.files[move.to]!.deleted);
      binding.receipts = Object.fromEntries(Object.entries(result.files).filter(([, file]) => !file.deleted)
        .map(([path, file]) => [path, { hash: file.hash, noteId: file.note_id }]));
      binding.connected = true;
      this.settings.lastSyncedAt = Date.now();
      await this.save();
      this.status = result.conflicts ? `Synced · ${result.conflicts} conflicts preserved` : 'All synced';
      if (result.skipped) this.status += ` · ${result.skipped} notes exceed 5 MB`;
      if (result.conflicts || result.skipped) new Notice(this.status, 8000);
    } catch (error) {
      this.status = messageOf(error);
      if (!automatic) new Notice(this.status, 8000);
    } finally {
      this.busy = false;
      this.render();
      if (this.dirty) this.schedule();
    }
  }

  private changed(): void {
    if (!this.ready) return;
    this.dirty = true;
    this.schedule();
  }

  schedule(): void {
    if (!this.ready || !this.active) return;
    if (!this.settings.autoSync || !this.connection) {
      if (this.timer !== null) window.clearTimeout(this.timer);
      this.timer = null;
      this.stopWatch?.(); this.stopWatch = undefined; this.watching = undefined;
      return;
    }
    const binding = this.connection;
    const key = `${binding.ownerId}:${binding.vaultId}`;
    if (this.watching !== key) {
      this.stopWatch?.();
      this.watching = key;
      this.stopWatch = new VaultSync(this.app, this.api, this.settings.installationId).watch(
        binding.ownerId,
        binding.vaultId,
        () => this.changed(),
        error => { if (this.active) { this.status = messageOf(error); this.render(); } },
      );
    }
    if (this.timer !== null) window.clearTimeout(this.timer);
    this.timer = window.setTimeout(() => { this.timer = null; void this.syncNotes(true); }, SYNC_QUIET_MS);
  }

  fail(error: unknown): void {
    if (!this.active) return;
    this.status = messageOf(error);
    new Notice(this.status, 8000);
    this.render();
  }
}

function loadSettings(value: unknown): Settings {
  const defaults = defaultSettings();
  if (!value || typeof value !== 'object') return defaults;
  const saved = value as Partial<Settings>;
  const folders = (input: unknown): string[] => Array.isArray(input) ? input.filter((item): item is string => typeof item === 'string') : [];
  const settings: Settings = {
    ...defaults,
    appearance: ['obsidian', 'oled', 'sepia', 'slate', 'paper'].includes(saved.appearance ?? '') ? saved.appearance! : defaults.appearance,
    installationId: typeof saved.installationId === 'string' && /^[a-f0-9-]{36}$/.test(saved.installationId) ? saved.installationId : defaults.installationId,
    autoSync: saved.autoSync === true,
    practiceAttempts: Object.fromEntries(Object.entries(saved.practiceAttempts ?? {}).filter(([, ids]) => Array.isArray(ids)).map(([key, ids]) => [key, folders(ids).slice(-50)])),
    speech: { rate: typeof saved.speech?.rate === 'number' && Number.isFinite(saved.speech.rate) ? Math.max(.5, Math.min(2, saved.speech.rate)) : 1 },
    lastSyncedAt: typeof saved.lastSyncedAt === 'number' ? saved.lastSyncedAt : null,
  };
  const binding = saved.binding as Binding | undefined;
  if (binding && typeof binding.ownerId === 'string' && typeof binding.vaultId === 'string' && typeof binding.localName === 'string') {
    settings.binding = {
      ownerId: binding.ownerId,
      vaultId: binding.vaultId,
      localName: binding.localName,
      connected: binding.connected === true,
      receipts: {},
      renames: [],
    };
    for (const [path, receipt] of Object.entries(binding.receipts ?? {})) {
      if (receipt && typeof receipt.noteId === 'string' && typeof receipt.hash === 'string') settings.binding.receipts[path] = receipt;
    }
    if (Array.isArray(binding.renames)) {
      settings.binding.renames = binding.renames.filter(rename => rename &&
        typeof rename.from === 'string' && typeof rename.to === 'string' && typeof rename.noteId === 'string');
    }
  } else settings.autoSync = false;
  return settings;
}

class VaultPicker extends FuzzySuggestModal<RemoteVault> {
  private finish?: (id: string | null) => void;
  constructor(app: RekaPlugin['app'], private vaults: RemoteVault[]) { super(app); this.setPlaceholder('Download a vault from Reka'); }
  getItems(): RemoteVault[] { return this.vaults; }
  getItemText(vault: RemoteVault): string { return vault.name; }
  onChooseItem(vault: RemoteVault): void { this.finish?.(vault.id); this.finish = undefined; }
  onClose(): void { queueMicrotask(() => { this.finish?.(null); this.finish = undefined; }); }
  choose(): Promise<string | null> { return new Promise(resolve => { this.finish = resolve; this.open(); }); }
}
