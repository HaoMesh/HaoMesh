import { useCallback, useEffect, useMemo, useState, type ReactNode } from "react"

import {
  I18nContext,
  STORAGE_KEY,
  ensureLanguageLoaded,
  getActiveLanguage,
  isLanguageLoaded,
  setCurrentLang,
  translate,
  type I18nContextValue,
  type Language,
} from "./i18n-core"

export function I18nProvider({ children }: { children: ReactNode }) {
  const [lang, setLangState] = useState<Language>(() => getActiveLanguage())
  // English is always ready. Chinese starts `false` only when its chunk is not
  // in memory yet: the subtree is held back for the few ms the local chunk
  // needs to load, which avoids a flash of English text.
  const [dictReady, setDictReady] = useState<boolean>(() => isLanguageLoaded(getActiveLanguage()))

  useEffect(() => {
    setCurrentLang(lang)
    document.documentElement.lang = lang === "zh" ? "zh-CN" : "en"
    window.localStorage.setItem(STORAGE_KEY, lang)
  }, [lang])

  useEffect(() => {
    let cancelled = false
    if (!isLanguageLoaded(lang)) {
      void ensureLanguageLoaded(lang).then(() => {
        if (cancelled) return
        setDictReady(true)
      })
    }
    return () => {
      cancelled = true
    }
  }, [lang])

  const setLang = useCallback((next: Language) => {
    // Switch only after the dictionary is in memory, so no frame ever renders
    // untranslated source strings in the target language.
    if (isLanguageLoaded(next)) {
      setCurrentLang(next)
      setLangState(next)
      setDictReady(true)
      return
    }
    void ensureLanguageLoaded(next).then(() => {
      setCurrentLang(next)
      setLangState(next)
      setDictReady(true)
    })
  }, [])

  const translateForLang = useCallback(
    (text: string, params?: Record<string, string | number>) => translate(lang, text, params),
    [lang],
  )
  const value = useMemo<I18nContextValue>(
    () => ({ lang, setLang, t: translateForLang }),
    [lang, setLang, translateForLang],
  )

  return (
    <I18nContext.Provider value={value}>{dictReady ? children : null}</I18nContext.Provider>
  )
}
