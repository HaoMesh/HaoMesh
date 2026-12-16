import { useState } from "react"
import { Moon, Sun } from "lucide-react"

import { Button } from "@/components/ui/button"
import { useI18n } from "@/lib/i18n"

/**
 * ThemeToggle flips the document `dark` class and persists the choice under
 * `nodehub-theme`. It is shared by the app shell and the auth screen, which
 * renders before the shell mounts.
 */
export function ThemeToggle({ className }: { className?: string }) {
  const { t } = useI18n()
  const [dark, setDark] = useState(() =>
    typeof document !== "undefined" && document.documentElement.classList.contains("dark"),
  )

  const toggle = () => {
    const next = !dark
    setDark(next)
    document.documentElement.classList.toggle("dark", next)
    localStorage.setItem("nodehub-theme", next ? "dark" : "light")
  }

  return (
    <Button
      variant="ghost"
      size="icon-sm"
      className={className}
      onClick={toggle}
      aria-label={dark ? t("Switch to light theme") : t("Switch to dark theme")}
      title={dark ? t("Switch to light theme") : t("Switch to dark theme")}
    >
      {dark ? <Sun className="size-4" /> : <Moon className="size-4" />}
    </Button>
  )
}
