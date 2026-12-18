import { t } from "@/lib/i18n"
import type { PoolLBStrategy, PoolStrategy } from "@/lib/api"

import {
  CONNECTION_LIMIT_OPTIONS,
  DEFAULT_RULE_SET,
  LB_STRATEGY_OPTIONS,
  MANUAL_QUERY,
  POOL_STATUS_FILTERS,
  STRATEGY_OPTIONS,
  TRUST_OPTIONS,
  clientConnectHost,
  errorMessage,
  formatListen,
  formatQuota as formatQuotaText,
  formatRate as formatRateText,
  ruleSetLabel,
  runtimeBadge,
  usagePercent,
  type PoolStatusFilter,
  type RuntimeBadge,
} from "@/lib/pool-format"

export {
  CONNECTION_LIMIT_OPTIONS,
  DEFAULT_RULE_SET,
  LB_STRATEGY_OPTIONS,
  MANUAL_QUERY,
  POOL_STATUS_FILTERS,
  STRATEGY_OPTIONS,
  TRUST_OPTIONS,
  clientConnectHost,
  errorMessage,
  formatListen,
  ruleSetLabel,
  runtimeBadge,
  usagePercent,
  type PoolStatusFilter,
  type RuntimeBadge,
}

export function lbStrategyLabel(lb?: PoolLBStrategy | string) {
  if (!lb) return ""
  return t(LB_STRATEGY_OPTIONS.find((option) => option.value === lb)?.label ?? lb)
}

export function strategyLabel(strategy: PoolStrategy | string) {
  return t(
    STRATEGY_OPTIONS.find((option) => option.value === strategy)?.label ??
      strategy,
  )
}

export function formatQuota(bytes: number) {
  return formatQuotaText(bytes, t("unlimited"))
}

export function formatRate(bps: number) {
  return formatRateText(bps, t("unlimited"))
}
