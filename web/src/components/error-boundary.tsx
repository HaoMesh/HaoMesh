import { Component, type ErrorInfo, type ReactNode } from "react"
import { AlertTriangle, RefreshCw } from "lucide-react"

import { Button } from "@/components/ui/button"
import { t } from "@/lib/i18n"

interface ErrorBoundaryProps {
  children: ReactNode
  /** When this value changes, an errored boundary resets itself. */
  resetKey?: string
  /** Optional human-readable label describing the wrapped area. */
  scopeLabel?: string
  fullPage?: boolean
}

interface ErrorBoundaryState {
  error: Error | null
  hasError: boolean
  prevResetKey?: string
}

const CHUNK_ERROR_PATTERNS = [
  "Failed to fetch dynamically imported module",
  "Importing a module script failed",
  "ChunkLoadError",
] as const

function isChunkLoadError(message: string): boolean {
  return CHUNK_ERROR_PATTERNS.some((pattern) => message.includes(pattern))
}

export class ErrorBoundary extends Component<
  ErrorBoundaryProps,
  ErrorBoundaryState
> {
  state: ErrorBoundaryState = {
    error: null,
    hasError: false,
    prevResetKey: this.props.resetKey,
  }

  static getDerivedStateFromError(error: Error): Partial<ErrorBoundaryState> {
    return { error, hasError: true }
  }

  static getDerivedStateFromProps(
    props: ErrorBoundaryProps,
    state: ErrorBoundaryState,
  ): Partial<ErrorBoundaryState> | null {
    if (props.resetKey !== state.prevResetKey) {
      return {
        error: null,
        hasError: false,
        prevResetKey: props.resetKey,
      }
    }
    return null
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error("[ErrorBoundary]", error.message, info.componentStack)
  }

  private handleRetry = () => {
    this.setState({ error: null, hasError: false })
  }

  private handleReload = () => {
    window.location.reload()
  }

  render() {
    const { children, fullPage = false, scopeLabel } = this.props
    const { error, hasError } = this.state
    if (!hasError || !error) return children

    const chunkError = isChunkLoadError(error.message)
    const title = chunkError
      ? t("A new version is available")
      : t("Something went wrong")
    const description = chunkError
      ? t(
          "This page could not be loaded because a resource is out of date. Reload the page to continue.",
        )
      : t(
          "An unexpected error interrupted this area. You can retry, and reload the page if the problem persists.",
        )

    return (
      <div
        role="alert"
        className={
          fullPage
            ? "flex min-h-screen w-full items-center justify-center bg-background p-6"
            : "flex min-h-[240px] w-full items-center justify-center bg-background p-4"
        }
      >
        <div className="w-full max-w-lg rounded-lg border border-border bg-card p-6 shadow-sm">
          <div className="flex items-start gap-3">
            <AlertTriangle
              aria-hidden="true"
              className="mt-0.5 size-5 shrink-0 text-status-danger"
            />
            <div className="min-w-0 flex-1">
              {scopeLabel ? (
                <p className="mb-1 truncate text-xs font-medium uppercase tracking-wide text-muted-foreground">
                  {scopeLabel}
                </p>
              ) : null}
              <h2 className="text-base font-semibold text-foreground">
                {title}
              </h2>
              <p className="mt-1 text-sm text-muted-foreground">{description}</p>
              <div className="mt-4 flex flex-wrap gap-2">
                <Button size="sm" onClick={this.handleRetry}>
                  <RefreshCw aria-hidden="true" className="mr-1.5 size-4" />
                  {t("Retry")}
                </Button>
                <Button size="sm" variant="outline" onClick={this.handleReload}>
                  {t("Reload page")}
                </Button>
              </div>
              <details className="mt-4 rounded-md bg-status-danger/10 p-3">
                <summary className="cursor-pointer text-xs font-medium text-status-danger">
                  {t("Error details")}
                </summary>
                <pre className="mt-2 max-h-48 overflow-auto whitespace-pre-wrap break-words font-mono text-xs text-status-danger">
                  {error.message}
                </pre>
              </details>
            </div>
          </div>
        </div>
      </div>
    )
  }
}
