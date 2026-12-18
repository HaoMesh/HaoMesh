import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"
import { t } from "@/lib/i18n"
import type { Chain, RouteRule } from "@/lib/api"
import { ChevronDown, ChevronUp, Loader2, Pencil, Trash2 } from "lucide-react"

import { IconTooltip } from "@/components/ui/icon-tooltip"
import {
  encodeRuleTargetValue,
  matchTypeLabel,
  targetClassNames,
  targetLabel,
  targetStrategyShortLabel,
} from "@/pages/routing/routing-format"

export interface RoutingRuleRowProps {
  rule: RouteRule
  highlighted: boolean
  deleting: boolean
  toggling: boolean
  movingDirection: -1 | 1 | null
  busy: boolean
  canMoveUp: boolean
  canMoveDown: boolean
  targetGroupChoices: ReadonlyArray<string>
  poolNames: Record<string, string | undefined>
  liveChains: ReadonlyArray<Chain>
  handleQuickTargetChange: (rule: RouteRule, value: string) => Promise<void> | void
  handleMove: (rule: RouteRule, direction: -1 | 1) => Promise<void> | void
  handleToggleEnabled: (rule: RouteRule) => Promise<void> | void
  handleDelete: (rule: RouteRule) => void
  setEditor: (value: { rule: RouteRule }) => void
}

/** One rule row of the routing table: priority, match, target picker, actions. */
export function RoutingRuleRow({
  rule,
  highlighted,
  deleting,
  toggling,
  movingDirection,
  busy,
  canMoveUp,
  canMoveDown,
  targetGroupChoices,
  poolNames,
  liveChains,
  handleQuickTargetChange,
  handleMove,
  handleToggleEnabled,
  handleDelete,
  setEditor,
}: RoutingRuleRowProps) {
  return (

                    <tr
                      key={rule.id}
                      id={`rule-${rule.id}`}
                      className={cn(
                        "nh-table-row scroll-mt-24 t-color",
                        highlighted && "bg-primary/10!",
                      )}
                    >
                      <td className="py-2.5 pr-2 align-middle">
                        <Badge
                          variant="outline"
                          className="badge-accent font-mono text-[10px] text-status-accent"
                          title={`Priority ${rule.priority}`}
                        >
                          P{rule.priority}
                        </Badge>
                      </td>
                      <td className="px-2.5 py-2.5 align-middle">
                        <span className="block truncate font-medium text-foreground" title={rule.name}>
                          {rule.name}
                        </span>
                        <span className="font-mono text-[10px] text-muted-foreground">
                          v{rule.version} · {rule.minTrustClass}
                        </span>
                      </td>
                      <td className="px-2.5 py-2.5 align-middle">
                        <div className="flex items-center gap-1.5">
                          <Badge
                            variant="outline"
                            className="shrink-0 badge-info font-mono text-[10px] text-status-info"
                          >
                            {matchTypeLabel(rule.match.type)}
                          </Badge>
                          <code
                            className="max-w-[180px] truncate font-mono text-xs text-foreground"
                            title={rule.match.value}
                          >
                            {rule.match.value}
                          </code>
                        </div>
                      </td>
                      <td className="px-2.5 py-2.5 align-middle">
                        <div className="relative">
                          <select
                            value={encodeRuleTargetValue(rule)}
                            disabled={toggling}
                            onChange={(e) => void handleQuickTargetChange(rule, e.target.value)}
                            aria-label={t("Select routing target for {name}", { name: rule.name })}
                            className={cn(
                              "h-7 w-full min-w-[118px] cursor-pointer appearance-none rounded-md border border-hairline bg-surface px-2 pr-6 text-[11px] font-medium text-fg t-color outline-none hover:border-line-strong hover:bg-hover/40 focus-visible:border-focus focus-visible:ring-2 focus-visible:ring-focus/25 disabled:cursor-not-allowed disabled:opacity-50",
                              targetClassNames(rule.targetType),
                            )}
                          >
                            <option value="proxy">{t("Default proxy (PROXY)")}</option>
                            <option value="direct">{t("Direct (DIRECT)")}</option>
                            <option value="reject">{t("Reject (REJECT)")}</option>
                            {targetGroupChoices.map((g) => (
                              <option key={g} value={`group:${g}`}>
                                {t("Target group")} · {g}
                              </option>
                            ))}
                            {rule.targetType === "pool" && rule.targetId ? (
                              <option value={`pool:${rule.targetId}`}>
                                {t("Pool")} · {poolNames[rule.targetId] ?? rule.targetId.slice(0, 8)}
                              </option>
                            ) : null}
                            {rule.targetType === "chain" && rule.targetId ? (
                              <option value={`chain:${rule.targetId}`}>
                                {t("Chain")} · {liveChains.find((c) => c.id === rule.targetId)?.name ?? rule.targetId.slice(0, 8)}
                              </option>
                            ) : null}
                            {rule.targetType === "nodes" ? (
                              <option value="nodes">{targetLabel(rule)}</option>
                            ) : null}
                            {rule.targetType === "tag" ? (
                              <option value={`tag:${rule.targetTag ?? ""}`}>
                                {targetLabel(rule)}
                              </option>
                            ) : null}
                            <option value="__pick_nodes">{t("Select custom nodes…")}</option>
                            <option value="__pick_tag">{t("Route by node tag…")}</option>
                          </select>
                          <ChevronDown
                            className="pointer-events-none absolute right-2 top-1/2 size-3 -translate-y-1/2 text-fg-tertiary"
                            aria-hidden="true"
                          />
                        </div>
                        {(rule.targetType === "tag" || rule.targetType === "nodes") &&
                        rule.targetStrategy ? (
                          <Badge
                            variant="outline"
                            className="mt-1 h-4 px-1.5 font-mono text-[10px] text-primary"
                          >
                            {t(targetStrategyShortLabel(rule.targetStrategy))}
                          </Badge>
                        ) : null}
                      </td>
                      <td className="px-2.5 py-2.5 align-middle">
                        <button
                          type="button"
                          onClick={() => void handleToggleEnabled(rule)}
                          disabled={busy || toggling || deleting}
                          aria-busy={toggling}
                          className={cn(
                            "inline-flex items-center whitespace-nowrap rounded-full border px-2 py-0.5 text-[11px] font-medium transition-colors",
                            rule.enabled
                              ? "badge-success"
                              : "border-border text-muted-foreground",
                          )}
                        >
                          {rule.enabled ? t("enabled") : t("disabled")}
                        </button>
                      </td>
                      <td className="py-2.5 pl-2.5 text-right align-middle">
                        <div className="inline-flex items-center justify-end gap-0.5">
                          <IconTooltip label={t("Move earlier (lower priority)")}>
                            <span className="inline-flex">
                              <Button
                                variant="ghost"
                                size="icon-xs"
                                onClick={() => void handleMove(rule, -1)}
                                disabled={busy || !canMoveUp}
                                aria-busy={movingDirection === -1}
                                aria-label={`Move route rule ${rule.name} earlier`}
                              >
                                {movingDirection === -1 ? (
                                  <Loader2 className="size-3.5 animate-spin" />
                                ) : (
                                  <ChevronUp className="size-3.5" />
                                )}
                              </Button>
                            </span>
                          </IconTooltip>
                          <IconTooltip label={t("Move later (higher priority)")}>
                            <span className="inline-flex">
                              <Button
                                variant="ghost"
                                size="icon-xs"
                                onClick={() => void handleMove(rule, 1)}
                                disabled={busy || !canMoveDown}
                                aria-busy={movingDirection === 1}
                                aria-label={`Move route rule ${rule.name} later`}
                              >
                                {movingDirection === 1 ? (
                                  <Loader2 className="size-3.5 animate-spin" />
                                ) : (
                                  <ChevronDown className="size-3.5" />
                                )}
                              </Button>
                            </span>
                          </IconTooltip>
                          <IconTooltip label={t("Edit")}>
                            <Button
                              variant="ghost"
                              size="icon-xs"
                              onClick={() => setEditor({ rule })}
                              disabled={busy}
                              aria-label={`Edit route rule ${rule.name}`}
                            >
                              <Pencil className="size-3.5" />
                            </Button>
                          </IconTooltip>
                          <IconTooltip label={t("Delete")}>
                            <Button
                              variant="ghost"
                              size="icon-xs"
                              onClick={() => void handleDelete(rule)}
                              disabled={deleting || busy}
                              aria-busy={deleting}
                              aria-label={`Delete route rule ${rule.name}`}
                            >
                              {deleting ? (
                                <Loader2 className="size-3.5 animate-spin" />
                              ) : (
                                <Trash2 className="size-3.5 text-destructive" />
                              )}
                            </Button>
                          </IconTooltip>
                        </div>
                      </td>
                    </tr>
  )
}
