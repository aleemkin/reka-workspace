import { setIcon } from 'obsidian';

export function action(parent: HTMLElement, label: string, onClick: () => void, options: {
  primary?: boolean; icon?: string; disabled?: boolean; focus?: string;
} = {}): HTMLButtonElement {
  const button = parent.createEl('button', { cls: 'reka-button', attr: { type: 'button' } });
  if (options.primary) button.addClass('mod-cta');
  if (options.icon) setIcon(button.createSpan({ cls: 'reka-icon', attr: { 'aria-hidden': 'true' } }), options.icon);
  button.createSpan({ text: label });
  if (options.focus) button.dataset.rekaFocus = options.focus;
  button.disabled = options.disabled ?? false;
  button.onclick = onClick;
  return button;
}

export function iconLabel(parent: HTMLElement, label: string, icon: string): HTMLParagraphElement {
  const line = parent.createEl('p', { cls: 'reka-icon-label' });
  setIcon(line.createSpan({ cls: 'reka-icon', attr: { 'aria-hidden': 'true' } }), icon);
  line.createSpan({ text: label });
  return line;
}

export function pageHeading(parent: HTMLElement, title: string, icon: string, detail?: string): HTMLElement {
  const header = parent.createEl('header', { cls: 'reka-page-heading' });
  const mark = header.createSpan({ cls: 'reka-page-mark', attr: { 'aria-hidden': 'true' } });
  setIcon(mark, icon);
  const copy = header.createDiv({ cls: 'reka-page-heading-copy' });
  copy.createEl('h2', { cls: 'reka-page-title', text: title, attr: { tabindex: '-1', 'data-reka-focus': 'page-heading' } });
  if (detail) copy.createEl('p', { cls: 'reka-help', text: detail });
  return header;
}
