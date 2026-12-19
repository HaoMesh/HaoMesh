export type EditorTab = "nodes" | "processing" | "quotas"

export const EDITOR_TABS: readonly EditorTab[] = ["nodes", "processing", "quotas"]

/** Step navigation targets for the share editor footer. */
export function stepNav(current: EditorTab) {
  const index = EDITOR_TABS.indexOf(current)
  return {
    index,
    isLast: index === EDITOR_TABS.length - 1,
    next: index < EDITOR_TABS.length - 1 ? EDITOR_TABS[index + 1] : null,
    prev: index > 0 ? EDITOR_TABS[index - 1] : null,
  }
}
