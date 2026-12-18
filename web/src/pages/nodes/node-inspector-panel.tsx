import { Suspense } from "react"

import type { ProxyNode } from "@/lib/api"
import { NodeInspectorDrawer } from "@/pages/nodes/node-inspector-drawer"

export interface NodeInspectorPanelProps {
  node: ProxyNode | null
  /** Position of the shown node among the loaded rows, -1 when not indexed. */
  detailIndex: number
  loadedCount: number
  onPrevious: () => void
  onNext: () => void
  onClose: () => void
  onTag: () => void
  onToggleEnabled: () => void
  onEditDisplay: () => void
  toggling: boolean
  onTogglePromote: (promote: boolean) => void
  promoting: boolean
  promoteError: string | null
  onToggleRole: (roleTag: "role:relay" | "role:landing", enabled: boolean) => void
  /** Role tag currently being updated, or null. */
  updatingRole: string | null
}

/**
 * The lazy node inspector drawer plus the position/navigation wiring the page
 * derives from the loaded rows. Renders nothing when no node is open.
 */
export function NodeInspectorPanel({
  node,
  detailIndex,
  loadedCount,
  onPrevious,
  onNext,
  onClose,
  onTag,
  onToggleEnabled,
  onEditDisplay,
  toggling,
  onTogglePromote,
  promoting,
  promoteError,
  onToggleRole,
  updatingRole,
}: NodeInspectorPanelProps) {
  if (!node) return null
  return (
    <Suspense fallback={null}>
      <NodeInspectorDrawer
        node={node}
        docked={false}
        position={
          detailIndex >= 0
            ? { index: detailIndex + 1, total: loadedCount }
            : undefined
        }
        canPrevious={detailIndex > 0}
        canNext={detailIndex >= 0 && detailIndex < loadedCount - 1}
        onPrevious={onPrevious}
        onNext={onNext}
        onClose={onClose}
        onTag={onTag}
        onToggleEnabled={onToggleEnabled}
        onEditDisplay={onEditDisplay}
        toggling={toggling}
        onTogglePromote={onTogglePromote}
        promoting={promoting}
        promoteError={promoteError}
        onToggleRole={onToggleRole}
        updatingRole={updatingRole}
      />
    </Suspense>
  )
}