export interface ShareCredential {
  token: string
  path: string
  url: string
}

const STORAGE_KEY = "haomesh-share-credentials"

function isCredential(value: unknown): value is ShareCredential {
  if (typeof value !== "object" || value === null) return false
  const item = value as Partial<ShareCredential>
  return typeof item.token === "string" && typeof item.path === "string" && typeof item.url === "string"
}

export function readShareCredentials(): Record<string, ShareCredential> {
  if (typeof window === "undefined") return {}
  try {
    const raw = window.sessionStorage.getItem(STORAGE_KEY)
    if (!raw) return {}
    const parsed: unknown = JSON.parse(raw)
    if (typeof parsed !== "object" || parsed === null) return {}
    const out: Record<string, ShareCredential> = {}
    for (const [id, value] of Object.entries(parsed)) {
      if (isCredential(value)) out[id] = value
    }
    return out
  } catch {
    return {}
  }
}

export function writeShareCredentials(credentials: Record<string, ShareCredential>) {
  if (typeof window === "undefined") return
  try {
    if (Object.keys(credentials).length === 0) window.sessionStorage.removeItem(STORAGE_KEY)
    else window.sessionStorage.setItem(STORAGE_KEY, JSON.stringify(credentials))
  } catch {
    // sessionStorage can be unavailable in private/sandboxed contexts.
  }
}