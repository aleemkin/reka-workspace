import type { Workspace, WorkspaceLeaf } from 'obsidian';

export const MAX_REKA_TABS = 15;

const leafOrder = new WeakMap<WorkspaceLeaf, number>();
let sequence = 0;

export function touchRekaLeaf(leaf: WorkspaceLeaf): number {
  const next = ++sequence;
  leafOrder.set(leaf, next);
  return next;
}

export function enforceRekaTabLimit(
  workspace: Workspace,
  viewTypes: readonly string[],
  options: { maxTabs?: number; keepLeaf?: WorkspaceLeaf; protectedTypes?: readonly string[] } = {},
): number {
  const maxTabs = options.maxTabs ?? MAX_REKA_TABS;
  const leaves = viewTypes.flatMap(type => workspace.getLeavesOfType(type));
  if (leaves.length <= maxTabs) return 0;

  for (const leaf of leaves) {
    if (!leafOrder.has(leaf)) {
      leafOrder.set(leaf, ++sequence);
    }
  }

  const protectedTypes = new Set(options.protectedTypes ?? []);
  const candidates = leaves
    .filter(leaf => {
      if (leaf === options.keepLeaf) return false;
      const state = leaf.getViewState();
      if (state.pinned) return false;
      if (protectedTypes.has(state.type)) return false;
      return true;
    })
    .sort((a, b) => (leafOrder.get(a) ?? 0) - (leafOrder.get(b) ?? 0));

  let excess = leaves.length - maxTabs;
  let closed = 0;
  for (const leaf of candidates) {
    if (excess <= 0) break;
    leaf.detach();
    excess--;
    closed++;
  }
  return closed;
}
