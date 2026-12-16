import { useState } from "react"

import { cn } from "@/lib/utils"

interface SiteLogoMarkProps {
  siteIcon?: string
  className?: string
}

function DefaultHaoMeshGlyph() {
  return (
    <svg
      viewBox="0 0 128 128"
      className="size-full"
      fill="none"
      aria-hidden="true"
    >
      <defs>
        <radialGradient
          id="hm-nav-bg"
          cx="64"
          cy="40"
          r="96"
          gradientUnits="userSpaceOnUse"
        >
          <stop offset="0%" stopColor="#151E32" />
          <stop offset="55%" stopColor="#0B0F1A" />
          <stop offset="100%" stopColor="#05070B" />
        </radialGradient>
        <linearGradient
          id="hm-nav-metal"
          x1="30"
          y1="28"
          x2="46"
          y2="100"
          gradientUnits="userSpaceOnUse"
        >
          <stop offset="0%" stopColor="#FFFFFF" />
          <stop offset="65%" stopColor="#CBD5E1" />
          <stop offset="100%" stopColor="#94A3B8" />
        </linearGradient>
        <linearGradient
          id="hm-nav-cyber"
          x1="56"
          y1="28"
          x2="100"
          y2="100"
          gradientUnits="userSpaceOnUse"
        >
          <stop offset="0%" stopColor="#38BDF8" />
          <stop offset="52%" stopColor="#6366F1" />
          <stop offset="100%" stopColor="#22D3EE" />
        </linearGradient>
        <linearGradient
          id="hm-nav-bridge"
          x1="38"
          y1="64"
          x2="92"
          y2="64"
          gradientUnits="userSpaceOnUse"
        >
          <stop offset="0%" stopColor="#E2E8F0" />
          <stop offset="48%" stopColor="#38BDF8" />
          <stop offset="100%" stopColor="#818CF8" />
        </linearGradient>
      </defs>
      <rect width="128" height="128" rx="30" fill="url(#hm-nav-bg)" />
      <circle
        cx="64"
        cy="64"
        r="47"
        stroke="#38BDF8"
        strokeOpacity="0.22"
        strokeWidth="1.5"
        strokeDasharray="3 6"
      />
      <path
        d="M37 33L64 64L91 95M91 33L64 64L37 95"
        stroke="#38BDF8"
        strokeOpacity="0.24"
        strokeWidth="1.8"
        strokeLinecap="round"
      />
      <path d="M30 37L37 30H43V98H30V37Z" fill="url(#hm-nav-metal)" />
      <path d="M85 30H98V91L91 98H85V30Z" fill="url(#hm-nav-cyber)" />
      <path
        d="M40 59.5H56L60 64L56 68.5H40V59.5Z"
        fill="url(#hm-nav-metal)"
        opacity="0.95"
      />
      <path d="M72 59.5H88V68.5H72L68 64L72 59.5Z" fill="url(#hm-nav-bridge)" />
      <path
        d="M64 51L77 64L64 77L51 64L64 51Z"
        fill="#090D16"
        stroke="#38BDF8"
        strokeWidth="2.4"
      />
      <path d="M64 57.5L70.5 64L64 70.5L57.5 64L64 57.5Z" fill="#22D3EE" />
    </svg>
  )
}

export function SiteLogoMark({ siteIcon, className }: SiteLogoMarkProps) {
  const [imgFailed, setImgFailed] = useState(false)
  const trimmed = (siteIcon ?? "").trim()
  const isImage =
    trimmed.startsWith("data:image/") ||
    trimmed.startsWith("http://") ||
    trimmed.startsWith("https://")

  return (
    <span
      className={cn(
        "grid size-6 shrink-0 place-items-center overflow-hidden rounded-md border border-hairline bg-surface text-fg",
        className,
      )}
    >
      {trimmed && isImage && !imgFailed ? (
        <img
          src={trimmed}
          alt=""
          className="size-full object-cover"
          onError={() => setImgFailed(true)}
        />
      ) : trimmed && !isImage ? (
        <span className="text-[13px] leading-none" aria-hidden="true">
          {trimmed}
        </span>
      ) : (
        <DefaultHaoMeshGlyph />
      )}
    </span>
  )
}
