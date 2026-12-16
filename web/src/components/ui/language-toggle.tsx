import { Button } from "@/components/ui/button"
import { useLanguageToggle } from "@/lib/i18n"

function LanguageToggle({ className }: { className?: string }) {
  const { label, title, toggle } = useLanguageToggle()
  return (
    <Button
      variant="ghost"
      size="sm"
      className={className}
      onClick={toggle}
      aria-label={title}
      title={title}
    >
      {label}
    </Button>
  )
}

export { LanguageToggle }
