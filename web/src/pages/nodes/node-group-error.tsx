import { AlertTriangle } from "lucide-react"

import { Button } from "@/components/ui/button"
import { t } from "@/lib/i18n"

export interface NodeGroupErrorProps {
  message: string
  onRetry: () => void
}

/** Failure banner shown above a grouped list when a group page cannot load. */
export function NodeGroupError({ message, onRetry }: NodeGroupErrorProps) {
  return (
    <div
      role="alert"
      className="flex flex-col gap-2 border-b border-border bg-destructive/5 px-4 py-3 text-sm sm:flex-row sm:items-center sm:justify-between"
    >
      <span className="flex min-w-0 items-start gap-2 text-destructive">
        <AlertTriangle className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
        <span className="min-w-0 break-words">
          {t("Failed to load node groups")}: {message}
        </span>
      </span>
      <Button
        variant="outline"
        size="sm"
        data-group-retry-all
        onClick={onRetry}
        className="self-start sm:self-auto"
      >
        {t("Retry")}
      </Button>
    </div>
  )
}
