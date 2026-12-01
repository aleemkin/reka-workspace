import { Platform, TFile, WorkspaceLeaf } from 'obsidian';
import type RekaPlugin from '../main';
import type { ChatSubject } from '../api/learning-ai';
import { enforceRekaTabLimit, touchRekaLeaf } from './tab-limit';
import { action } from './ui';

export const PRACTICE_VIEW = 'reka-practice';
export const LIBRARY_VIEW = 'reka-library';
export const NOTE_VIEW = 'reka-note';
export const CONCEPT_VIEW = 'reka-concept';
export const CHAT_VIEW = 'reka-chat';
export const ANSWERS_VIEW = 'reka-answers';
export const ANSWER_VIEW = 'reka-answer';
export const PROGRESS_VIEW = 'reka-progress';
export const SYNC_VIEW = 'reka-sync';
export const SETTINGS_VIEW = 'reka-settings';

export const ALL_REKA_VIEWS = [
  PRACTICE_VIEW,
  LIBRARY_VIEW,
  NOTE_VIEW,
  CONCEPT_VIEW,
  CHAT_VIEW,
  ANSWERS_VIEW,
  ANSWER_VIEW,
  PROGRESS_VIEW,
  SYNC_VIEW,
  SETTINGS_VIEW,
] as const;

export type RekaViewType = (typeof ALL_REKA_VIEWS)[number];

export interface NoteViewState {
  path: string;
  conceptId?: string;
}

export interface ConceptViewState {
  conceptId: string;
  notePath?: string;
  title?: string;
}

export interface ChatViewState {
  subject: ChatSubject;
  topic: string;
  conceptId?: string;
  notePath?: string;
  attemptId?: string;
}

export interface AnswersViewState {
  attemptId?: string;
}

export interface AnswerViewState {
  attemptId: string;
  title?: string;
}

export function chatSubjectKey(subject: ChatSubject): string {
  return 'concept_id' in subject ? `concept:${subject.concept_id}` : `eval:${subject.evaluation_id}`;
}

export async function openRekaTab(
  plugin: RekaPlugin,
  type: RekaViewType,
  state?: Record<string, unknown>,
  match?: (leafState: Record<string, unknown> | undefined) => boolean,
  options?: { splitFrom?: WorkspaceLeaf; newTab?: boolean },
): Promise<WorkspaceLeaf> {
  const { workspace } = plugin.app;
  let leaf: WorkspaceLeaf | undefined;
  if (!options?.newTab) {
    const candidates = workspace.getLeavesOfType(type);
    leaf = match
      ? candidates.find(candidate => match(candidate.getViewState().state))
      : candidates[0];
  }
  if (!leaf) {
    if (options?.splitFrom && !Platform.isMobile) {
      leaf = workspace.createLeafBySplit(options.splitFrom, 'vertical', false);
    } else {
      leaf = workspace.getLeaf('tab');
    }
  }
  await leaf.loadIfDeferred();
  await leaf.setViewState({ type, state, active: true });
  touchRekaLeaf(leaf);
  const protectedTypes = plugin.store.recording || (plugin.store.busy && !!plugin.store.question)
    ? [PRACTICE_VIEW]
    : [];
  enforceRekaTabLimit(workspace, ALL_REKA_VIEWS, { keepLeaf: leaf, protectedTypes });
  await workspace.revealLeaf(leaf);
  return leaf;
}

export async function openSourceFile(plugin: RekaPlugin, path: string, sourceLeaf?: WorkspaceLeaf): Promise<void> {
  if (/^[a-z][a-z0-9+.-]*:|[\\\u0000-\u001f]/i.test(path) || path.split('/').some(part => !part || part === '..')) {
    throw new Error('This answer doesn’t have a valid vault note path.');
  }
  const resolved = plugin.store.localSourcePath(path);
  const file = plugin.app.vault.getAbstractFileByPath(resolved);
  if (!(file instanceof TFile)) {
    throw new Error('The source note is missing from this vault. Check whether it moved or hasn’t synced to this device.');
  }
  plugin.store.stopPlayback();
  const { workspace } = plugin.app;
  const opened = workspace.getLeavesOfType('markdown').find(leaf =>
    (Platform.isMobile || !sourceLeaf || leaf.parent !== sourceLeaf.parent) && leaf.getViewState().state?.file === file.path);
  if (opened) {
    await workspace.revealLeaf(opened);
    return;
  }
  const leaf = Platform.isMobile || !sourceLeaf
    ? workspace.getLeaf('tab')
    : workspace.createLeafBySplit(sourceLeaf, 'vertical', true);
  await leaf.openFile(file, { active: true });
}

interface PrimaryTabDef {
  type: RekaViewType;
  label: string;
  icon: string;
  open: (plugin: RekaPlugin) => void;
}

const primaryTabs: PrimaryTabDef[] = [
  { type: PRACTICE_VIEW, label: 'Home', icon: 'mic', open: plugin => { void plugin.openHomeTab(); } },
  { type: LIBRARY_VIEW, label: 'Library', icon: 'book-open', open: plugin => { void plugin.openLibraryTab(); } },
  { type: ANSWERS_VIEW, label: 'Answers', icon: 'message-square-text', open: plugin => { void plugin.openAnswersTab(); } },
  { type: PROGRESS_VIEW, label: 'Progress', icon: 'chart-no-axes-column', open: plugin => { void plugin.openProgressTab(); } },
  { type: SYNC_VIEW, label: 'Sync', icon: 'refresh-cw', open: plugin => { void plugin.openSyncTab(); } },
];

export function renderWorkspaceHeader(
  header: HTMLElement,
  plugin: RekaPlugin,
  activeType: RekaViewType,
  options: { showStatus?: boolean; locked?: boolean; onCloseTab?: () => void } = {},
): void {
  header.empty();
  const top = header.createDiv({ cls: 'reka-topbar-row' });

  const brand = top.createDiv({ cls: 'reka-workspace-context' });
  const locked = options.locked ?? false;
  if (activeType !== PRACTICE_VIEW && options.onCloseTab) {
    const closeBtn = action(brand, 'Close', options.onCloseTab, {
      icon: 'x',
      subtle: true,
      disabled: locked,
      focus: 'close-tab',
      title: 'Close tab',
    });
    closeBtn.addClass('reka-close-tab');
  } else {
    const identity = brand.createDiv({ cls: 'reka-workspace-identity' });
    identity.createEl('strong', { text: 'Reka' });
    const vault = plugin.app.vault.getName();
    const vaultEl = identity.createSpan({ cls: 'reka-workspace-vault', text: vault });
    vaultEl.title = vault;
  }

  const connected = !plugin.restoring && !!plugin.connection;

  if (connected) {
    const nav = top.createEl('nav', { cls: 'reka-top-nav', attr: { 'aria-label': 'Reka sections' } });
    for (const tab of primaryTabs) {
      const btn = action(nav, tab.label, () => {
        if (tab.type === PRACTICE_VIEW && activeType === PRACTICE_VIEW) {
          plugin.store.openOverview();
        } else {
          tab.open(plugin);
        }
      }, { icon: tab.icon, subtle: true, disabled: locked && tab.type !== activeType, focus: `nav-${tab.type}` });
      btn.addClass('reka-top-nav-item');
      if (tab.type === activeType) btn.setAttribute('aria-current', 'page');
    }
  }

  const actions = top.createDiv({ cls: 'reka-workspace-actions' });
  if (connected) {
    const syncLabel = plugin.busy ? 'Syncing…' : 'Sync now';
    const syncBtn = action(actions, syncLabel, () => plugin.syncNow(), {
      icon: 'refresh-cw',
      subtle: true,
      disabled: locked || plugin.busy,
      focus: 'workspace-sync',
      title: syncLabel,
    });
    syncBtn.addClass('reka-header-icon-action');
  }
  const settingsBtn = action(actions, 'Settings', () => { void plugin.openSettingsTab(); }, {
    icon: 'settings-2',
    subtle: true,
    disabled: locked || activeType === SETTINGS_VIEW,
    focus: 'workspace-settings',
    title: 'Settings',
  });
  settingsBtn.addClass('reka-header-icon-action');

  if (options.showStatus !== false && connected && plugin.status) {
    header.createEl('p', { cls: 'reka-workspace-status', text: plugin.status, attr: { role: 'status' } });
  }
}
