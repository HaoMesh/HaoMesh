/**
 * Copy text to the clipboard across secure and non-secure contexts.
 *
 * The synchronous selection path runs first: it has to stay inside the click
 * gesture. Awaiting navigator.clipboard first can spend the transient user
 * activation when the API is blocked, and then the legacy fallback silently
 * fails (the common "copy button does nothing" bug on plain-http LAN origins).
 */
function copyWithSelection(value: string): boolean {
  if (typeof document === "undefined" || typeof document.execCommand !== "function") {
    return false
  }
  const area = document.createElement("textarea")
  area.value = value
  area.setAttribute("readonly", "")
  area.setAttribute("aria-hidden", "true")
  area.style.position = "fixed"
  area.style.top = "0"
  area.style.left = "0"
  area.style.width = "1px"
  area.style.height = "1px"
  area.style.padding = "0"
  area.style.border = "0"
  area.style.opacity = "0"
  area.style.fontSize = "16px"

  const previous = (document.activeElement ?? null) as HTMLElement | null
  document.body.appendChild(area)
  try {
    area.focus({ preventScroll: true })
    area.select()
    area.setSelectionRange(0, value.length)
    return document.execCommand("copy")
  } catch {
    return false
  } finally {
    document.body.removeChild(area)
    try {
      previous?.focus({ preventScroll: true })
    } catch {
      // Focus restoration is best effort.
    }
  }
}

async function copyToClipboard(value: string) {
  if (copyWithSelection(value)) return
  if (typeof navigator !== "undefined" && navigator.clipboard?.writeText) {
    await navigator.clipboard.writeText(value)
    return
  }
  throw new Error("Clipboard copy failed")
}

export { copyToClipboard, copyWithSelection }
