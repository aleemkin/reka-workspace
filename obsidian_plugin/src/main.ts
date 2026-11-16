import { Notice, Plugin, TAbstractFile, TFile, requestUrl } from 'obsidian';
import { PRACTICE_VIEW, PracticeView } from './practice';
import { RekaApi } from './api';
import { Auth } from './auth';
import { Binding, NoteSource, PublishReport, Settings, defaultSettings, messageOf, SERVER } from './models';
import { Publisher, queueRename } from './publisher';
import { ConnectModal, PreviewModal, RekaSettingsTab, ReportModal } from './ui';

const PUBLISH_QUIET_MS = 60_000;

export default class RekaPlugin extends Plugin {
  declare settings: Settings;
  auth!: Auth;
  api!: RekaApi;
  busy = false;
  status = 'Sign in to connect your notes.';
  report: PublishReport | null = null;
  private tab!: RekaSettingsTab;
  private statusBar!: HTMLElement;
  private active = true;
  private ready = false;
  private timer: number | null = null;
  private dirty = false;
  private saving: Promise<void> = Promise.resolve();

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
      try { json = JSON.parse(response.text); } catch { /* Non-JSON failures still retain their HTTP status. */ }
      return { status: response.status, json };
    }, () => this.auth.token(), token => this.auth.expire(token));
    this.registerView(PRACTICE_VIEW, leaf => new PracticeView(leaf, this));
    this.addRibbonIcon('mic', 'Reka: practice', () => { void this.openPractice(); });
    this.addCommand({ id: 'practice', name: 'Practice your vault', callback: () => { void this.openPractice(); } });
    this.addCommand({ id: 'practice-note', name: 'Practice current note', callback: () => {
      const file = this.app.workspace.getActiveFile();
      const id = file && this.settings.binding?.receipts[file.path]?.noteId;
      if (!id) { new Notice('Publish this note before practicing it.'); return; }
      void this.openPractice(id);
    } });
    this.tab = new RekaSettingsTab(this.app, this);
    this.addSettingTab(this.tab);
    this.statusBar = this.addStatusBarItem();
    this.statusBar.addClass('reka-status');
    this.statusBar.onclick = () => this.openReview();
    this.addRibbonIcon('sprout', 'Reka: review and publish notes', () => this.openReview());
    this.addCommand({ id: 'publish', name: 'Review and publish notes', callback: () => this.openReview() });
    this.addCommand({ id: 'sign-in', name: 'Sign in with Google', callback: () => { void this.signIn(); } });
    this.addCommand({ id: 'last-report', name: 'Show last publishing report', callback: () => this.showReport() });
    // Obsidian dispatches the host + path as the action for this URI.
    this.registerObsidianProtocolHandler('reka/auth', params => {
      void this.finishSignIn(params).catch(error => this.fail(error));
    });
    this.registerEvent(this.app.vault.on('create', () => this.changed()));
    this.registerEvent(this.app.vault.on('modify', () => this.changed()));
    this.registerEvent(this.app.vault.on('delete', () => this.changed()));
    this.registerEvent(this.app.vault.on('rename', (file, oldPath) => {
      this.recordRename(file, oldPath);
      this.changed();
    }));
    this.registerDomEvent(document, 'visibilitychange', () => {
      if (!document.hidden) this.schedule();
    });
    this.registerInterval(window.setInterval(() => this.schedule(), 5 * 60_000));
    this.app.workspace.onLayoutReady(() => {
      this.ready = true;
      void this.restore();
    });
    this.render();
  }

  async openPractice(noteId?: string): Promise<void> {
    if (!this.auth.token() || !this.settings.binding) { new Notice('Sign in and connect this vault first.'); return; }
    const leaf = this.app.workspace.getLeavesOfType(PRACTICE_VIEW)[0] ?? this.app.workspace.getLeaf('tab');
    await leaf.setViewState({ type: PRACTICE_VIEW, active: true });
    if (leaf.view instanceof PracticeView) leaf.view.setNoteScope(noteId);
    await this.app.workspace.revealLeaf(leaf);
  }
  onunload(): void {
    this.active = false;
    if (this.timer !== null) window.clearTimeout(this.timer);
  }
  async save(): Promise<void> {
    const snapshot = JSON.parse(JSON.stringify(this.settings)) as Settings;
    this.saving = this.saving.catch(() => {}).then(() => this.saveData(snapshot));
    await this.saving;
  }
  render(): void {
    if (!this.active) return;
    this.statusBar?.setText(this.busy ? 'Reka · publishing' : this.auth?.token() ? 'Reka · connected' : 'Reka · sign in');
    this.statusBar?.setAttribute('aria-label', this.status);
    if (this.tab?.containerEl.isShown()) this.tab.display();
  }
  private async restore(): Promise<void> {
    try {
      await this.auth.restore(this.api);
      if (!this.active) return;
      this.onAuthChanged();
      this.schedule();
    } catch (error) {
      if (this.active) { this.status = messageOf(error); this.render(); }
    }
  }
  private onAuthChanged(): void {
    if (!this.active) return;
    for (const leaf of this.app.workspace.getLeavesOfType(PRACTICE_VIEW)) if (leaf.view instanceof PracticeView) leaf.view.resetAccount();
    const user = this.auth.session?.user;
    const binding = this.settings.binding;
    if (user && binding && user.id !== binding.ownerId) {
      this.settings.autoPublish = false;
      this.settings.binding = null;
      this.settings.lastPublishedAt = null;
      void this.save().catch(error => this.fail(error));
      this.status = 'Signed in with a different account. Connect this vault before publishing.';
    } else this.status = this.auth.token()
      ? binding ? 'Ready to review your selected notes.' : 'Signed in. Connect this vault to continue.'
      : 'Sign in to continue. Your vault connection is saved.';
    this.render();
  }
  async signIn(): Promise<void> {
    if (['localhost', '127.0.0.1', '[::1]'].includes(new URL(SERVER).hostname)) { await this.auth.development(this.api); return; }

    if (this.busy) return;
    try {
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
      this.schedule();
    }
  }
  async signOut(): Promise<void> {
    if (this.busy) return;
    this.busy = true;
    this.settings.autoPublish = false;
    this.render();
    let revoked = true;
    try {
      if (this.auth.token()) await this.api.request('POST', 'auth/logout');
    } catch { revoked = false; }
    finally {
      this.auth.clear();
      try { await this.save(); } catch (error) { this.fail(error); }
      this.busy = false;
      this.status = revoked ? 'Signed out. Published notes remain in your Reka account.'
        : 'Signed out locally. The server session could not be revoked; it expires within 24 hours.';
      this.render();
    }
  }
  async connect(): Promise<void> {
    if (this.busy || !this.auth.token()) return;
    this.busy = true;
    this.status = 'Checking your Reka vaults…';
    this.render();
    try {
      const vaults = await this.api.vaults();
      if (!this.active) return;
      const name = this.app.vault.getName();
      const selected = await new ConnectModal(this.app, name, vaults.filter(vault => vault.name === name)).choose();
      if (selected === null || !this.active) return;
      const ownerId = this.auth.session!.user.id;
      // Persist a stable chosen ID before creating. A timeout/retry cannot create duplicate vaults.
      const vaultId = selected || crypto.randomUUID();
      this.settings.binding = { ownerId, vaultId, localName: name,
        receipts: {}, renames: [], published: false };
      this.settings.autoPublish = false;
      this.settings.lastPublishedAt = null;
      await this.save();
      const vault = await this.api.connect(vaultId, name);
      if (vault.id !== vaultId || vault.user_id !== ownerId) throw new Error('Reka returned a different vault owner. Publishing stopped.');
      this.status = 'Vault connected. Review which notes to publish next.';
    } catch (error) { this.fail(error); }
    finally { this.busy = false; this.render(); }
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
  openReview(): void { void this.publish(false); }
  showReport(): void {
    if (this.report) new ReportModal(this.app, this.report).open();
    else new Notice('No publishing report yet. Review and publish your notes first.');
  }
  private source(): NoteSource {
    return {
      list: () => this.app.vault.getMarkdownFiles().map(file => ({ path: file.path, mtime: file.stat.mtime, size: file.stat.size })),
      read: async path => {
        const file = this.app.vault.getAbstractFileByPath(path);
        return file instanceof TFile ? this.app.vault.read(file) : null;
      },
    };
  }
  private checkOwner(): void {
    if (!this.active) throw new Error('Publishing stopped because the plugin was closed.');
    if (!this.auth.token()) throw new Error('Sign in to Reka before publishing.');
    if (!this.settings.binding || this.settings.binding.ownerId !== this.auth.session?.user.id) {
      throw new Error('Connect this vault to the signed-in Reka account first.');
    }
  }
  private async publish(automatic: boolean): Promise<void> {
    if (this.busy || !this.active || !this.ready) return;
    if (automatic && (!this.settings.autoPublish || !this.auth.token() || !this.settings.binding?.published)) return;
    this.busy = true;
    this.dirty = false;
    this.render();
    try {
      this.checkOwner();
      const binding = this.settings.binding!;
      if (binding.localName !== this.app.vault.getName()) throw new Error('The local vault was renamed. Update its name in Reka settings before publishing.');
      // Reaffirm ownership and finish any previously interrupted vault registration.
      const vault = await this.api.connect(binding.vaultId, binding.localName);
      if (vault.id !== binding.vaultId || vault.user_id !== binding.ownerId) throw new Error('Vault ownership could not be verified.');
      const publisher = new Publisher(this.api, this.source(), this.settings, () => this.save(),
        () => this.checkOwner(), message => { this.status = message; this.statusBar?.setAttribute('aria-label', message); });
      const plan = await publisher.prepare();
      let archive = this.settings.archiveMissing;
      if (!automatic) {
        const approved = await new PreviewModal(this.app, plan, this.auth.session!.user.email).choose();
        if (approved === null || !this.active) { this.status = 'Review cancelled. No note content was uploaded.'; return; }
        archive = approved;
      }
      this.report = await publisher.publish(plan, archive);
      this.status = `${this.report.uploaded} published · ${this.report.unchanged} unchanged · ${this.report.archived} archived${this.report.issues.length ? ` · ${this.report.issues.length} need attention` : ''}`;
      if (!automatic || this.report.issues.length) new Notice(`Reka: ${this.status}`, 8000);
      if (!automatic) this.showReport();
    } catch (error) {
      this.status = messageOf(error);
      if (!automatic) new Notice(this.status, 8000);
    } finally {
      this.busy = false;
      this.render();
      if (this.dirty) this.schedule();
    }
  }
  private recordRename(_file: TAbstractFile, oldPath: string): void {
    if (!this.ready || !this.settings.binding) return;
    queueRename(this.settings.binding, oldPath, _file.path);
    void this.save().catch(error => this.fail(error));
  }
  private changed(): void {
    if (!this.ready) return;
    this.dirty = true;
    this.schedule();
  }
  schedule(): void {
    if (!this.ready || !this.active || !this.settings.autoPublish) return;
    if (this.timer !== null) window.clearTimeout(this.timer);
    // Publish once the vault has been quiet for a minute, not while typing:
    // each published revision may be extracted, which costs model calls.
    this.timer = window.setTimeout(() => { this.timer = null; void this.publish(true); }, PUBLISH_QUIET_MS);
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
    installationId: typeof saved.installationId === 'string' && /^[a-f0-9-]{36}$/.test(saved.installationId) ? saved.installationId : defaults.installationId,
    includeFolders: folders(saved.includeFolders), excludeFolders: folders(saved.excludeFolders),
    autoPublish: saved.autoPublish === true, archiveMissing: saved.archiveMissing === true,
    enrollNewNotes: saved.enrollNewNotes !== false,
    practiceAttempts: Object.fromEntries(Object.entries(saved.practiceAttempts ?? {}).filter(([, ids]) => Array.isArray(ids)).map(([key, ids]) => [key, folders(ids).slice(-50)])),
    speech: { voice: typeof saved.speech?.voice === 'string' ? saved.speech.voice : '', rate: typeof saved.speech?.rate === 'number' && Number.isFinite(saved.speech.rate) ? Math.max(.5,Math.min(2,saved.speech.rate)) : 1, allowRemote: saved.speech?.allowRemote === true },
    lastPublishedAt: typeof saved.lastPublishedAt === 'number' ? saved.lastPublishedAt : null,
  };
  const binding = saved.binding as Binding | undefined;
  if (binding && typeof binding.ownerId === 'string' && typeof binding.vaultId === 'string' && typeof binding.localName === 'string') {
    settings.binding = { ownerId: binding.ownerId, vaultId: binding.vaultId, localName: binding.localName,
      published: binding.published === true, receipts: {}, renames: [] };
    for (const [path, receipt] of Object.entries(binding.receipts ?? {})) {
      if (receipt && typeof receipt.noteId === 'string' && typeof receipt.hash === 'string') settings.binding.receipts[path] = receipt;
    }
    if (Array.isArray(binding.renames)) settings.binding.renames = binding.renames.filter(rename => rename &&
      typeof rename.from === 'string' && typeof rename.to === 'string' && typeof rename.noteId === 'string');
  } else settings.autoPublish = false;
  return settings;
}
