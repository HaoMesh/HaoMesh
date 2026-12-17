import { Toaster as SonnerToaster } from "sonner"

/**
 * Top-center notification surface for background outcomes (an inspection batch
 * finishing or failing). Mounted once at the app root so a toast raised from a
 * page stays visible after the operator navigates away.
 */
export function Toaster() {
  return (
    <SonnerToaster
      position="top-center"
      closeButton
      richColors
      offset={16}
      toastOptions={{
        classNames: {
          toast: "border-border bg-card text-foreground",
          description: "text-muted-foreground",
        },
      }}
    />
  )
}
