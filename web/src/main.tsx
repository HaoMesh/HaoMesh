// 字体样式必须先于 index.css 注入，保证首屏 @font-face 可用
import "@fontsource-variable/geist"
import "@fontsource-variable/geist-mono"
import "./index.css"

import { StrictMode } from "react"
import { createRoot } from "react-dom/client"
import { I18nProvider } from "./lib/i18n"
import { AuthProvider } from "./lib/auth-context"
import { ErrorBoundary } from "./components/error-boundary.tsx"
import App from "./App.tsx"
import { Toaster } from "./components/ui/toaster"
import { TooltipProvider } from "./components/ui/tooltip"

const THEME_KEY = "haomesh-theme"
const systemTheme = window.matchMedia("(prefers-color-scheme: dark)")

const applyTheme = () => {
  const stored = localStorage.getItem(THEME_KEY)
  const isDark = stored === "dark" || (stored !== "light" && systemTheme.matches)

  const root = document.documentElement
  root.classList.toggle("dark", isDark)
  root.dataset.theme = isDark ? "dark" : "light"
  root.style.colorScheme = isDark ? "dark" : "light"
}

applyTheme()
// Follow OS theme changes while the user has not picked a theme manually.
systemTheme.addEventListener("change", applyTheme)
window.addEventListener("storage", (event) => {
  if (event.key === THEME_KEY) applyTheme()
})

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <I18nProvider>
      <ErrorBoundary fullPage>
        <TooltipProvider>
          <AuthProvider>
            <App />
            <Toaster />
          </AuthProvider>
        </TooltipProvider>
      </ErrorBoundary>
    </I18nProvider>
  </StrictMode>,
)
