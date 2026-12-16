import { useEffect, useRef } from "react"

import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { t } from "@/lib/i18n"

export type ConfirmRequest = {
  title: string
  description: string
  confirmLabel: string
  /** Destructive actions use the red button. Set false for apply/rollback style actions. */
  destructive?: boolean
  /**
   * Element to focus after the dialog closes. Needed when the dialog was
   * opened from a menu item that unmounts with the menu, otherwise focus
   * falls back to <body>.
   */
  returnFocus?: HTMLElement | null
  action: () => void
}

export function ConfirmDialog({
  request,
  onOpenChange,
}: {
  request: ConfirmRequest | null
  onOpenChange: (open: boolean) => void
}) {
  // The request becomes null while the dialog is still animating out, so the
  // target must survive the rerender as a ref. Remember it when the request
  // opens rather than reading props during render.
  const returnFocusRef = useRef<HTMLElement | null>(null)
  useEffect(() => {
    // Only a new request resets the target; the request becomes null while
    // the dialog animates out and that must keep the previous target.
    if (request) returnFocusRef.current = request.returnFocus ?? null
  }, [request])

  return (
    <AlertDialog open={request !== null} onOpenChange={onOpenChange}>
      <AlertDialogContent
        onCloseAutoFocus={(event) => {
          const target = returnFocusRef.current
          if (!target?.isConnected) return
          event.preventDefault()
          target.focus()
        }}
      >
        <AlertDialogHeader>
          <AlertDialogTitle>{request?.title ?? t("Confirm action")}</AlertDialogTitle>
          <AlertDialogDescription>{request?.description ?? ""}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel asChild>
            <Button variant="outline">{t("Cancel")}</Button>
          </AlertDialogCancel>
          <AlertDialogAction asChild>
            <Button
              variant={request?.destructive === false ? "default" : "destructive"}
              onClick={() => request?.action()}
            >
              {request?.confirmLabel ?? "Confirm"}
            </Button>
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
