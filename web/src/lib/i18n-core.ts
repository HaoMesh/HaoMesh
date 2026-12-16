import { createContext, useContext } from "react"

export type Language = "en" | "zh"

export const STORAGE_KEY = "haomesh-lang"

// Module-level language lets simple helpers and leaf components call t()
// without a hook. The active language is committed here by I18nProvider; the
// authenticated subtree is re-keyed on language change (see AuthProvider), so
// module-level translations are re-evaluated there while I18nProvider itself
// never remounts the tree (that would tear down AuthProvider's session state).
let currentLang: Language | null = null

// The zh dictionary is a large chunk that English users never need. It is
// imported on demand; `zhLoadPromise` de-duplicates concurrent requests.
let zhDict: Record<string, string> | null = null
let zhLoadPromise: Promise<void> | null = null

function detectLanguage(): Language {
  if (typeof window === "undefined") return "en"
  const stored = window.localStorage.getItem(STORAGE_KEY)
  if (stored === "zh" || stored === "en") return stored
  return navigator.language?.toLowerCase().startsWith("zh") ? "zh" : "en"
}

function activeLanguage(): Language {
  if (!currentLang) currentLang = detectLanguage()
  return currentLang
}

export function getActiveLanguage(): Language {
  return activeLanguage()
}

export function setCurrentLang(lang: Language) {
  currentLang = lang
}

/**
 * True when `translate` can be exact for `lang`: English is the source
 * language and always available, Chinese needs its dictionary in memory.
 */
export function isLanguageLoaded(lang: Language): boolean {
  return lang === "en" || zhDict !== null
}

/**
 * Load the dictionary for `lang` if it is not in memory yet.
 *
 * Resolves once the dictionary is usable — or once loading has failed, in
 * which case `translate` keeps falling back to the source (English) strings.
 * Concurrent callers share a single in-flight import, and a failed import is
 * dropped from the cache so a later attempt can retry.
 */
export function ensureLanguageLoaded(lang: Language): Promise<void> {
  if (lang !== "zh" || zhDict !== null) return Promise.resolve()
  if (zhLoadPromise) return zhLoadPromise
  zhLoadPromise = import("@/i18n/zh")
    .then((mod) => {
      zhDict = mod.zh
    })
    .catch(() => {
      zhLoadPromise = null
    })
  return zhLoadPromise
}

function interpolate(template: string, params?: Record<string, string | number>) {
  if (!params) return template
  return template.replace(/\{(\w+)\}/g, (match, key: string) => {
    const value = params[key]
    return value === undefined ? match : String(value)
  })
}

export function translate(lang: Language, text: string, params?: Record<string, string | number>) {
  const template = lang === "zh" ? (zhDict?.[text] ?? text) : text
  return interpolate(template, params)
}

/** Translate with the currently active language (see I18nProvider). */
export function t(text: string, params?: Record<string, string | number>) {
  return translate(activeLanguage(), text, params)
}

export interface I18nContextValue {
  lang: Language
  setLang: (lang: Language) => void
  t: (text: string, params?: Record<string, string | number>) => string
}

export const I18nContext = createContext<I18nContextValue | null>(null)

export function useI18n() {
  const value = useContext(I18nContext)
  if (!value) throw new Error("useI18n must be used inside I18nProvider")
  return value
}

export function useLanguageToggle() {
  const { lang, setLang, t } = useI18n()
  const next = lang === "zh" ? "en" : "zh"
  return {
    lang,
    label: lang === "zh" ? "EN" : "中文",
    title: lang === "zh" ? t("Switch to English") : t("切换到中文"),
    toggle: () => setLang(next),
  }
}
