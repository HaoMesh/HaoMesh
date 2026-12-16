import { Ban, Bot, Globe, Home, PlayCircle, Sparkles } from "lucide-react"
import type { LucideIcon } from "lucide-react"

import type { RouteMatchType, RouteTargetType } from "@/lib/api"
import { useI18n } from "@/lib/i18n"
import { cn } from "@/lib/utils"

export interface RoutingPresetDraft {
  name: string
  matchType: RouteMatchType
  matchValue: string
  targetType: RouteTargetType
  targetGroup?: string
  priority: number
}

interface PresetItem {
  id: string
  label: string
  subtitle: string
  icon: LucideIcon
  toneClass: string
  draft: RoutingPresetDraft
}

const SCENARIO_PRESETS: PresetItem[] = [
  {
    id: "ai-openai",
    label: "AI Services (OpenAI)",
    subtitle: "openai.com → ChatGPT / OpenAI",
    icon: Bot,
    toneClass: "text-primary",
    draft: {
      name: "AI · OpenAI",
      matchType: "domain_suffix",
      matchValue: "openai.com",
      targetType: "group",
      targetGroup: "ChatGPT / OpenAI",
      priority: 30,
    },
  },
  {
    id: "streaming-netflix",
    label: "Streaming (Netflix)",
    subtitle: "geosite:netflix → 流媒体",
    icon: PlayCircle,
    toneClass: "text-primary",
    draft: {
      name: "Streaming · Netflix",
      matchType: "geosite",
      matchValue: "netflix",
      targetType: "group",
      targetGroup: "流媒体",
      priority: 51,
    },
  },
  {
    id: "cn-direct",
    label: "China Direct",
    subtitle: "geoip:CN → DIRECT",
    icon: Globe,
    toneClass: "text-status-success",
    draft: {
      name: "China Direct (GeoIP)",
      matchType: "geoip",
      matchValue: "CN",
      targetType: "direct",
      priority: 91,
    },
  },
  {
    id: "ad-block",
    label: "Ad Blocking",
    subtitle: "geosite:category-ads-all → 广告拦截",
    icon: Ban,
    toneClass: "text-status-danger",
    draft: {
      name: "Block Ads",
      matchType: "geosite",
      matchValue: "category-ads-all",
      targetType: "group",
      targetGroup: "广告拦截",
      priority: 20,
    },
  },
  {
    id: "lan-direct",
    label: "Private LAN Direct",
    subtitle: "192.168.0.0/16 → DIRECT",
    icon: Home,
    toneClass: "text-status-success",
    draft: {
      name: "Private LAN Direct",
      matchType: "ip_cidr",
      matchValue: "192.168.0.0/16",
      targetType: "direct",
      priority: 12,
    },
  },
]

export function RoutingPresetsBar({
  onSelectPreset,
}: {
  onSelectPreset: (draft: RoutingPresetDraft) => void
}) {
  const { t } = useI18n()

  return (
    <details className="rounded-lg border border-hairline bg-sunken/35 px-3 py-2">
      <summary className="flex cursor-pointer flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground select-none">
        <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
          <Sparkles className="size-3.5 text-primary" aria-hidden="true" />
          <span>{t("Scenario rule templates")}</span>
          <span className="font-mono text-[11px] text-muted-foreground">
            ({SCENARIO_PRESETS.length})
          </span>
        </span>
        <span className="text-[11px] text-muted-foreground">
          {t("Click a template to prefill a production routing rule")}
        </span>
      </summary>
      <div className="mt-2.5 flex flex-wrap gap-1.5">
        {SCENARIO_PRESETS.map((item) => {
          const Icon = item.icon
          return (
            <button
              key={item.id}
              type="button"
              onClick={() => onSelectPreset(item.draft)}
              title={item.subtitle}
              className="group inline-flex items-center gap-1.5 rounded-md border border-hairline bg-surface px-2.5 py-1.5 text-left text-xs t-color hover:border-line-strong hover:bg-hover"
            >
              <Icon
                className={cn("size-3.5 shrink-0", item.toneClass)}
                aria-hidden="true"
              />
              <span className="font-medium text-fg">{t(item.label)}</span>
              <span className="font-mono text-[10px] text-fg-tertiary">
                {item.subtitle}
              </span>
            </button>
          )
        })}
      </div>
    </details>
  )
}
