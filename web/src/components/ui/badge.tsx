import * as React from "react"
import { cva, type VariantProps } from "class-variance-authority"
import { cn } from "@/lib/utils"
import { Slot } from "radix-ui"

const badgeVariants = cva(
  "group/badge inline-flex h-5 w-fit shrink-0 items-center justify-center gap-1 overflow-hidden rounded-[4px] border border-transparent px-1.5 text-[11px] font-medium tabular-nums whitespace-nowrap t-color focus-visible:border-focus focus-visible:ring-3 focus-visible:ring-focus/25 has-data-[icon=inline-end]:pr-1 has-data-[icon=inline-start]:pl-1 aria-invalid:border-[var(--red-solid)] aria-invalid:ring-3 aria-invalid:ring-[var(--red-bg)] [&>svg]:pointer-events-none [&>svg]:size-3!",
  {
    variants: {
      variant: {
        default: "border-hairline bg-inset text-fg",
        secondary: "border-transparent bg-inset text-fg-secondary",
        destructive:
          "border-[var(--red-border)] bg-[var(--red-bg)] text-[var(--red-fg)]",
        outline: "border-line bg-transparent text-fg",
        ghost:
          "border-transparent text-fg-secondary hover:bg-hover hover:text-fg",
        link: "border-transparent text-accent-link underline-offset-4 hover:underline",
      },
    },
    defaultVariants: {
      variant: "default",
    },
  }
)

function Badge({
  className,
  variant = "default",
  asChild = false,
  ...props
}: React.ComponentProps<"span"> &
  VariantProps<typeof badgeVariants> & { asChild?: boolean }) {
  const Comp = asChild ? Slot.Root : "span"

  return (
    <Comp
      data-slot="badge"
      data-variant={variant}
      className={cn(badgeVariants({ variant }), className)}
      {...props}
    />
  )
}

export { Badge }
