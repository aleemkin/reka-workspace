import { App, Component, MarkdownRenderer, setIcon } from 'obsidian';

export function renderMarkdownOrText(
  app: App,
  target: HTMLElement,
  content: string,
  sourcePath = '',
  component?: Component,
): Promise<void> {
  target.addClass('reka-markdown');
  target.setText(content);
  const scratch = document.createElement('div');
  const host = component ?? new Component();
  if (!component) host.load();
  return MarkdownRenderer.render(app, content, scratch, sourcePath, host)
    .then(() => {
      if (scratch.childNodes.length > 0 && target.isConnected) {
        target.replaceChildren(...Array.from(scratch.childNodes));
      }
    })
    .catch(() => {
      // Keep plain text fallback on parse/render failure.
    });
}

export function action(parent: HTMLElement, label: string, onClick: () => void, options: {
  primary?: boolean;
  subtle?: boolean;
  danger?: boolean;
  icon?: string;
  disabled?: boolean;
  focus?: string;
  title?: string;
} = {}): HTMLButtonElement {
  const button = parent.createEl('button', { cls: 'reka-button', attr: { type: 'button' } });
  if (options.primary) button.addClass('mod-cta');
  if (options.subtle) button.addClass('reka-button-subtle');
  if (options.danger) button.addClass('reka-button-danger');
  if (options.icon) setIcon(button.createSpan({ cls: 'reka-icon', attr: { 'aria-hidden': 'true' } }), options.icon);
  button.createSpan({ text: label });
  if (options.focus) button.dataset.rekaFocus = options.focus;
  if (options.title) {
    button.title = options.title;
    button.setAttribute('aria-label', options.title);
  }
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

export function pill(parent: HTMLElement, text: string, tone?: string): HTMLSpanElement {
  const el = parent.createSpan({ cls: 'reka-pill', text });
  if (tone) el.dataset.state = tone;
  return el;
}

export function copyAction(parent: HTMLElement, getText: () => string, label = 'Copy', focus?: string): HTMLButtonElement {
  const button = action(parent, label, () => {
    const content = getText();
    if (!content) return;
    void navigator.clipboard.writeText(content).then(() => {
      const span = button.lastElementChild;
      if (span) span.textContent = 'Copied';
      window.setTimeout(() => {
        if (button.isConnected && span) span.textContent = label;
      }, 1500);
    }).catch(() => {});
  }, { icon: 'copy', subtle: true, focus });
  return button;
}
