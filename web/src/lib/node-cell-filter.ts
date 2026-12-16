/**
 * Right-click cell menu model: maps a table cell to the query-language token
 * (or client-side unlock filter) that reproduces that value.
 *
 * Only columns with a first-class query namespace are filterable/excludable.
 * Everything else still offers a copy action, so the menu is useful without
 * inventing filters the backend cannot serve.
 */

import type { ProxyNode } from "@/lib/api"
import {
  groupNodeQuery,
  NODE_COLUMN_BY_KEY,
  NODE_PROTOCOLS,
  NODE_SOURCE_CATEGORIES,
  NODE_TIERS,
  NODE_TRUSTS,
  type NodeColumnKey,
} from "@/lib/node-columns"
import {
  countryLabel,
  formatLatency,
  formatSpeed,
  ipTypeLabel,
  nodeLastCheckedAt,
  nodeSourceCategory,
  sourceCategoryLabel,
  sourceKindLabel,
  tagEntries,
  unlockStatusKey,
} from "@/lib/node-format"

export interface NodeCellMenuEntry {
  key: string
  /** Value shown in the menu; translated by the menu through t(). */
  display: string
  /** Exact clipboard text. */
  copy: string
  /** Query token appended to q, e.g. proto:vless. */
  token?: string
  /** Loaded-row unlock filter value; set instead of token for the unlock cell. */
  unlockStatus?: string
  /** False for copy-only columns (endpoint, latency, ASN, time, ...). */
  mappable: boolean
  filterable: boolean
  excludable: boolean
  copyable: boolean
}

export interface NodeCellMenuModel {
  column: NodeColumnKey
  /** English source label; the menu translates it. */
  label: string
  entries: NodeCellMenuEntry[]
}

// Tag namespaces that cannot be created or set by users. The query language
// reserves most of them for first-class filters, so a tag that looks like
// `enabled:false` or `score:high` must never be sent as a raw token: it would
// filter by the reserved meaning instead of the tag. country/asn/iptype/speed
// are materialized by probes. This is the single shared list for the cell menu,
// tag rules and manual tag validation; comparisons are case-insensitive.
export const RESERVED_TAG_NAMESPACES = new Set([
  "proto",
  "protocol",
  "vis",
  "visibility",
  "trust",
  "tier",
  "src",
  "source",
  "probe",
  "reachability",
  "enabled",
  "srccat",
  "sourcecategory",
  "country",
  "asn",
  "iptype",
  "speed",
  // P2-C comparison namespaces: `score:high` in q is a numeric comparison,
  // never a tag lookup, so these tags can only be copied from the cell menu.
  "latency",
  "throughput",
  "score",
  "unlock_count",
  "last_seen",
  "last_checked",
])

const TAG_NAMESPACE = /^[A-Za-z0-9_.@/-]+$/
const TAG_VALUE = /^[A-Za-z0-9_.:@/-]+$/

/**
 * Returns the q token for a tag, or null when the tag cannot be expressed
 * safely. The query lexer splits on whitespace/parentheses and reserves some
 * namespaces, so unsafe values (e.g. `a:b(c)`) only get a copy action.
 */
export function safeTagToken(tag: string): string | null {
  const separator = tag.indexOf(":")
  if (separator <= 0 || separator >= tag.length - 1) return null
  const namespace = tag.slice(0, separator)
  const value = tag.slice(separator + 1)
  if (!TAG_NAMESPACE.test(namespace) || !TAG_VALUE.test(value)) return null
  if (RESERVED_TAG_NAMESPACES.has(namespace.toLowerCase())) return null
  return tag
}

function scalar(
  key: string,
  display: string,
  copy: string,
  options: {
    token?: string
    mappable?: boolean
    filterable?: boolean
    excludable?: boolean
    copyable?: boolean
  } = {},
): NodeCellMenuEntry {
  const hasCopy = copy !== "" && copy !== "—"
  return {
    key,
    display,
    copy,
    token: options.token,
    mappable: options.mappable ?? false,
    filterable: options.filterable ?? false,
    excludable: options.excludable ?? false,
    copyable: options.copyable ?? hasCopy,
  }
}

/** Builds the menu model for one cell, or null for non-data cells. */export function nodeCellMenuModel(
  column: NodeColumnKey,
  node: ProxyNode,
): NodeCellMenuModel | null {
  const label = NODE_COLUMN_BY_KEY[column].label
  switch (column) {
    case "protocol": {
      const token = `proto:${node.protocol}`
      const known = NODE_PROTOCOLS.includes(node.protocol)
      return {
        column,
        label,
        entries: [
          scalar("protocol", node.protocol, node.protocol, {
            token,
            mappable: true,
            filterable: known,
            excludable: known,
          }),
        ],
      }
    }
    case "tier": {
      const known = NODE_TIERS.includes(node.tier)
      return {
        column,
        label,
        entries: [
          scalar("tier", node.tier, node.tier, {
            token: `tier:${node.tier}`,
            mappable: true,
            filterable: known,
            excludable: known,
          }),
        ],
      }
    }
    case "trust": {
      const known = NODE_TRUSTS.includes(node.trustClass)
      return {
        column,
        label,
        entries: [
          scalar("trust", node.trustClass, node.trustClass, {
            token: `trust:${node.trustClass}`,
            mappable: true,
            filterable: known,
            excludable: known,
          }),
        ],
      }
    }
    case "visibility": {
      const known = node.visibility === "private" || node.visibility === "public"
      return {
        column,
        label,
        entries: [
          scalar("visibility", node.visibility, node.visibility, {
            token: `vis:${node.visibility}`,
            mappable: true,
            filterable: known,
            excludable: known,
          }),
        ],
      }
    }
    case "sourceCategory": {
      const category = nodeSourceCategory(node)
      const known =
        category != null && NODE_SOURCE_CATEGORIES.includes(category)
      return {
        column,
        label,
        entries: [
          scalar(
            "sourceCategory",
            category ? sourceCategoryLabel(category) : "—",
            category ?? "",
            {
              token: category ? `srccat:${category}` : undefined,
              mappable: true,
              filterable: known,
              excludable: known,
            },
          ),
        ],
      }
    }
    case "country": {
      const code = (node.country ?? "").trim().toUpperCase()
      return {
        column,
        label,
        entries: [
          scalar("country", countryLabel(code) || "—", code, {
            token: code ? `country:${code.toLowerCase()}` : undefined,
            mappable: true,
            filterable: code !== "",
            excludable: code !== "",
          }),
        ],
      }
    }
    case "enabled": {
      return {
        column,
        label,
        entries: [
          scalar(
            "enabled",
            node.enabled ? "Enabled" : "Disabled",
            node.enabled ? "true" : "false",
            {
              token: `enabled:${node.enabled ? "true" : "false"}`,
              mappable: true,
              filterable: true,
              excludable: true,
            },
          ),
        ],
      }
    }
    case "unlockSummary": {
      const status = unlockStatusKey(
        node.inspectionUnlockStatus ?? node.unlockStatus,
      )
      // The maintained projection may carry granted/status without a
      // denominator (unknown total); the row still has a real unlock value.
      const known = node.inspectionGranted != null || node.inspectionTotal != null
      return {
        column,
        label,
        entries: [
          {
            key: "unlock",
            display: status,
            copy: status,
            unlockStatus: status,
            mappable: true,
            filterable: known,
            excludable: false,
            copyable: known,
          },
        ],
      }
    }
    case "tags": {
      const entries = tagEntries(node).map((entry) => {
        const tag = entry.key
        const token = safeTagToken(tag)
        return scalar(`tag-${tag}`, tag, tag, {
          token: token ?? undefined,
          mappable: token != null,
          filterable: token != null,
          excludable: token != null,
        })
      })
      return { column, label, entries }
    }
    case "node":
      return {
        column,
        label,
        entries: [
          scalar(
            "node",
            `${node.server}:${node.port}`,
            `${node.server}:${node.port}`,
            { copyable: Boolean(node.server) },
          ),
        ],
      }
    case "latency":
      return {
        column,
        label,
        entries: [
          scalar("latency", formatLatency(node.latencyMs), String(node.latencyMs ?? "")),
        ],
      }
    case "speed":
      return {
        column,
        label,
        entries: [
          scalar(
            "speed",
            formatSpeed(node.throughputBps),
            String(node.throughputBps ?? ""),
          ),
        ],
      }
    case "score":
      return {
        column,
        label,
        entries: [
          scalar("score", node.score.toFixed(1), node.score.toFixed(1)),
        ],
      }
    case "sourceKind":
      return {
        column,
        label,
        entries: [
          scalar(
            "sourceKind",
            node.primarySource ? sourceKindLabel(node.primarySource.kind) : "—",
            node.primarySource?.kind ?? "",
          ),
        ],
      }
    case "ipType":
      return {
        column,
        label,
        entries: [
          scalar("ipType", ipTypeLabel(node.ipType), node.ipType ?? ""),
        ],
      }
    case "asn":
      return {
        column,
        label,
        entries: [
          scalar(
            "asn",
            node.asn == null ? "—" : `AS${node.asn}`,
            node.asn == null ? "" : String(node.asn),
          ),
        ],
      }
    case "location": {
      const value = [node.city, node.region].filter(Boolean).join(" · ")
      return {
        column,
        label,
        entries: [scalar("location", value || "—", value)],
      }
    }
    case "exitIp":
      return {
        column,
        label,
        entries: [
          scalar("exitIp", node.exitIp || "—", node.exitIp ?? ""),
        ],
      }
    case "reachable": {
      const value =
        node.lastProbeOk === true
          ? "Reachable"
          : node.lastProbeOk === false
            ? "Unreachable"
            : "Not probed"
      const token =
        node.lastProbeOk === true
          ? "probe:ok"
          : node.lastProbeOk === false
            ? "probe:failed"
            : "probe:unknown"
      return {
        column,
        label,
        entries: [
          scalar("reachable", value, node.lastProbeOk == null ? "" : value, {
            token,
            mappable: true,
            filterable: true,
            excludable: true,
          }),
        ],
      }
    }
    case "lastChecked": {
      const value = nodeLastCheckedAt(node) ?? ""
      return {
        column,
        label,
        entries: [scalar("lastChecked", value || "—", value)],
      }
    }
    case "failures":
      return {
        column,
        label,
        entries: [
          scalar(
            "failures",
            node.consecutiveFailures == null ? "—" : String(node.consecutiveFailures),
            node.consecutiveFailures == null ? "" : String(node.consecutiveFailures),
          ),
        ],
      }
    case "probeLevel":
      return {
        column,
        label,
        entries: [
          scalar(
            "probeLevel",
            node.probeLevel == null ? "—" : `L${node.probeLevel}`,
            node.probeLevel == null ? "" : String(node.probeLevel),
          ),
        ],
      }
    case "nextProbe":
      return {
        column,
        label,
        entries: [
          scalar("nextProbe", node.nextProbeAt || "—", node.nextProbeAt ?? ""),
        ],
      }
    case "inspectionStatus":
      return {
        column,
        label,
        entries: [
          scalar(
            "inspectionStatus",
            node.lastInspectionStatus || "—",
            node.lastInspectionStatus ?? "",
          ),
        ],
      }
    case "lastSeen":
      return {
        column,
        label,
        entries: [
          scalar("lastSeen", node.lastSeenAt || "—", node.lastSeenAt ?? ""),
        ],
      }
    case "select":
    case "actions":
      return null
  }
}

/** Appends a token to a q expression with AND / AND NOT (<token>). */
export function appendNodeQueryToken(
  query: string,
  token: string,
  exclude: boolean,
): string {
  const term = exclude ? `NOT (${token})` : token
  // Group first: `q` may contain a top-level OR, and AND binds tighter, so
  // without parentheses the token would only apply to the last OR branch.
  const base = groupNodeQuery(query)
  return base ? `${base} AND ${term}` : term
}
