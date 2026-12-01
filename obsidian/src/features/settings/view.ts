import { WorkspaceLeaf } from 'obsidian';
import type RekaPlugin from '../../main';
import { RekaTabView } from '../base-view';
import { SETTINGS_VIEW, type RekaViewType } from '../workspace';
import { SettingsPanel } from './tab';

export class SettingsView extends RekaTabView {
  private panel?: SettingsPanel;

  constructor(leaf: WorkspaceLeaf, plugin: RekaPlugin) {
    super(leaf, plugin);
  }

  getViewType(): RekaViewType {
    return SETTINGS_VIEW;
  }

  getIcon(): string {
    return 'settings-2';
  }

  getDisplayText(): string {
    return 'Reka Settings';
  }

  protected override requiresConnection(): boolean {
    return false;
  }

  protected override showStatusInHeader(): boolean {
    return false;
  }

  protected override paneClass(): string {
    return 'reka-pane reka-workspace-settings reka-settings';
  }

  protected override onBeforeClose(): void {
    this.panel = undefined;
  }

  protected renderContent(pane: HTMLElement): void {
    this.panel ??= new SettingsPanel(pane, this.plugin, 'Settings');
    this.panel.sync();
  }
}
