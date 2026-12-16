import * as React from "react"
import { cva, type VariantProps } from "class-variance-authority"
import { cn } from "@/lib/utils"
import { Slot } from "radix-ui"

const buttonVariants = cva(
  "group/button inline-flex shrink-0 items-center justify-center rounded-md border border-transparent bg-clip-padding font-medium whitespace-nowrap t-color outline-none select-none focus-visible:border-focus focus-visible:ring-3 focus-visible:ring-focus/25 disabled:pointer-events-none disabled:opacity-50 aria-invalid:border-[var(--red-solid)] aria-invalid:ring-3 aria-invalid:ring-[var(--red-bg)] [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
  {
    variants: {
      variant: {
        default: "bg-primary text-primary-foreground hover:bg-accent-hover",
        outline:
          "border-line bg-surface text-fg hover:bg-hover hover:border-line-strong aria-expanded:bg-hover dark:bg-inset dark:hover:bg-hover",
        secondary:
          "bg-inset text-fg hover:bg-hover aria-expanded:bg-hover",
        ghost:
          "text-fg-secondary hover:bg-hover hover:text-fg aria-expanded:bg-hover",
        destructive:
          "bg-[var(--red-bg)] border-[var(--red-border)] text-[var(--red-fg)] hover:bg-[color-mix(in_oklab,var(--red-solid)_18%,transparent)]",
        link: "text-accent-link underline-offset-4 hover:underline",
      },
      size: {
        default:
          "h-8 gap-1.5 px-2.5 text-[13px] has-data-[icon=inline-end]:pr-2 has-data-[icon=inline-start]:pl-2 max-md:h-10",
        xs: "h-6 gap-1 px-2 text-xs has-data-[icon=inline-end]:pr-1.5 has-data-[icon=inline-start]:pl-1.5 max-md:h-10 [&_svg:not([class*='size-'])]:size-3",
        sm: "h-7 gap-1 px-2.5 text-[13px] has-data-[icon=inline-end]:pr-1.5 has-data-[icon=inline-start]:pl-1.5 max-md:h-10 [&_svg:not([class*='size-'])]:size-3.5",
        lg: "h-9 gap-1.5 px-2.5 text-[13px] has-data-[icon=inline-end]:pr-2 has-data-[icon=inline-start]:pl-2 max-md:h-10",
        icon: "size-8 max-md:size-10",
        "icon-xs":
          "size-6 max-md:size-10 [&_svg:not([class*='size-'])]:size-3",
        "icon-sm": "size-7 max-md:size-10",
        "icon-lg": "size-9 max-md:size-10",
      },
    },
    defaultVariants: {
      variant: "default",
      size: "default",
    },
  }
)

function Button({
  className,
  variant = "default",
  size = "default",
  asChild = false,
  ...props
}: React.ComponentProps<"button"> &
  VariantProps<typeof buttonVariants> & {
    asChild?: boolean
  }) {
  const Comp = asChild ? Slot.Root : "button"

  return (
    <Comp
      data-slot="button"
      data-variant={variant}
      data-size={size}
      className={cn(buttonVariants({ variant, size, className }))}
      {...props}
    />
  )
}

export { Button }
