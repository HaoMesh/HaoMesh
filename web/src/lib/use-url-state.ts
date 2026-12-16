import { useCallback, useEffect, useState } from "react"

/**
 * URL hash state shared by list pages. The hash layout matches the existing
 * router in App.tsx: `#<view>?<key>=<value>&...`.
 *
 * Invalid or unknown values are ignored by the per-key codecs, so a hand-edited
 * or stale URL never throws and never produces an impossible filter state.
 */

export type UrlStateValues = Record<string, string>

export interface UrlParamSpec<T extends string> {
  parse: (raw: string | null) => T
  serialize: (value: T) => string | null
}

export type UrlStateSpec<T extends UrlStateValues> = {
  [K in keyof T]: UrlParamSpec<T[K]>
}

function currentHashParams(view: string): URLSearchParams | null {
  const hash = window.location.hash.replace(/^#/, "")
  const queryIndex = hash.indexOf("?")
  const path = queryIndex >= 0 ? hash.slice(0, queryIndex) : hash
  if (path !== view) return null
  return new URLSearchParams(queryIndex >= 0 ? hash.slice(queryIndex + 1) : "")
}

function readParams<T extends UrlStateValues>(
  view: string,
  spec: UrlStateSpec<T>,
): T {
  const params = currentHashParams(view)
  const next = {} as T
  for (const key of Object.keys(spec) as Array<keyof T>) {
    next[key] = spec[key].parse(params?.get(String(key)) ?? null)
  }
  return next
}

export interface UseUrlStateOptions {
  /** Existing query keys owned by a parent container (e.g. `tab`, `ntab`) to preserve on replaceState. */
  preserveKeys?: readonly string[]
}

export function useUrlState<T extends UrlStateValues>(
  view: string,
  spec: UrlStateSpec<T>,
  options?: UseUrlStateOptions,
): [T, (patch: Partial<T>) => void] {
  // The spec is a fresh object on every render but its codecs never change for
  // the lifetime of a page, so keeping the first instance avoids ref access in
  // render and keeps effect dependencies stable.
  const [specValue] = useState(spec)
  const [preserveKeys] = useState(options?.preserveKeys)

  const readState = useCallback(
    (): T => readParams(view, specValue),
    [view, specValue],
  )
  const [state, setState] = useState<T>(readState)

  // state -> URL. replaceState keeps the back button clean, matching the node
  // list page; it also does not emit hashchange, so this effect cannot loop.
  useEffect(() => {
    const existing = currentHashParams(view)
    // A background keep-alive view must never overwrite the hash of the view
    // the operator is actually looking at.
    if (!existing) return
    const params = new URLSearchParams()
    if (preserveKeys && preserveKeys.length > 0) {
      for (const keep of preserveKeys) {
        const val = existing.get(keep)
        if (val) params.set(keep, val)
      }
    }
    for (const key of Object.keys(specValue) as Array<keyof T>) {
      const serialized = specValue[key].serialize(state[key])
      if (serialized != null) params.set(String(key), serialized)
    }
    const suffix = params.toString()
    const nextHash = `#${view}${suffix ? `?${suffix}` : ""}`
    if (window.location.hash !== nextHash) {
      window.history.replaceState(null, "", nextHash)
    }
  }, [state, specValue, view, preserveKeys])

  // URL -> state for hash changes we did not write ourselves, e.g. the command
  // palette jumping to `#sources?source=…` while the page is already mounted.
  useEffect(() => {
    const sync = () => {
      const params = currentHashParams(view)
      if (!params) return
      setState((current) => {
        const next = {} as T
        let changed = false
        for (const key of Object.keys(specValue) as Array<keyof T>) {
          next[key] = specValue[key].parse(params.get(String(key)))
          if (next[key] !== current[key]) changed = true
        }
        return changed ? next : current
      })
    }
    window.addEventListener("hashchange", sync)
    return () => window.removeEventListener("hashchange", sync)
  }, [specValue, view])

  const update = useCallback((patch: Partial<T>) => {
    setState((current) => ({ ...current, ...patch }))
  }, [])

  return [state, update]
}

/** Free-text parameter; empty strings are omitted from the URL. */
export function textParam(): UrlParamSpec<string> {
  return {
    parse: (raw) => raw ?? "",
    serialize: (value) => (value.trim() ? value : null),
  }
}

/** Enumerated parameter; unknown values fall back and the default is omitted. */
export function choiceParam<T extends string>(
  allowed: readonly T[],
  fallback: T,
): UrlParamSpec<T> {
  return {
    parse: (raw) =>
      raw && (allowed as readonly string[]).includes(raw)
        ? (raw as T)
        : fallback,
    serialize: (value) => (value === fallback ? null : value),
  }
}

/** Builds a cross-page hash without duplicating the router's string format. */
export function buildHash(
  view: string,
  params: Record<string, string | null | undefined> = {},
): string {
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(params)) {
    if (value) search.set(key, value)
  }
  const suffix = search.toString()
  return `#${view}${suffix ? `?${suffix}` : ""}`
}
