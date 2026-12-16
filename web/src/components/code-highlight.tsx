import { Fragment, useMemo, type ReactNode } from "react"

import { cn } from "@/lib/utils"

export type CodeHighlightLanguage = "clash" | "singbox" | "surge" | "v2ray" | "base64" | "links" | "text"

interface CodeHighlightBlockProps {
  code: string
  language: CodeHighlightLanguage
  emptyText?: string
  className?: string
}

const CLASH_RULE_KEYWORDS = new Set([
  "DOMAIN",
  "DOMAIN-SUFFIX",
  "DOMAIN-KEYWORD",
  "DOMAIN-WILDCARD",
  "GEOSITE",
  "GEOIP",
  "IP-CIDR",
  "IP-CIDR6",
  "IP-ASN",
  "SRC-IP-CIDR",
  "DST-PORT",
  "SRC-PORT",
  "PROCESS-NAME",
  "MATCH",
  "FINAL",
  "RULE-SET",
  "AND",
  "OR",
  "NOT",
])

const SPECIAL_POLICIES = new Set(["DIRECT", "REJECT", "REJECT-DROP", "PASS"])

function highlightValue(val: string): ReactNode {
  const trimmed = val.trim()
  if (!trimmed) return val

  const leading = val.slice(0, val.length - val.trimStart().length)
  const trailing = val.slice(val.trimEnd().length)

  if (trimmed === "true" || trimmed === "false" || trimmed === "null") {
    return (
      <>
        {leading}
        <span className="font-medium text-violet-600 dark:text-violet-400">{trimmed}</span>
        {trailing}
      </>
    )
  }

  if (/^-?\d+(\.\d+)?$/.test(trimmed)) {
    return (
      <>
        {leading}
        <span className="text-amber-600 dark:text-amber-400">{trimmed}</span>
        {trailing}
      </>
    )
  }

  if (
    (trimmed.startsWith("'") && trimmed.endsWith("'")) ||
    (trimmed.startsWith('"') && trimmed.endsWith('"'))
  ) {
    return (
      <>
        {leading}
        <span className="text-emerald-600 dark:text-emerald-400">{trimmed}</span>
        {trailing}
      </>
    )
  }

  if (trimmed.startsWith("http://") || trimmed.startsWith("https://")) {
    return (
      <>
        {leading}
        <span className="text-emerald-600 underline decoration-emerald-500/30 underline-offset-2 dark:text-emerald-400">
          {trimmed}
        </span>
        {trailing}
      </>
    )
  }

  // Clash routing rule syntax: "- DOMAIN-SUFFIX,openai.com,ChatGPT / OpenAI"
  const parts = trimmed.split(",")
  if (parts.length >= 2 && CLASH_RULE_KEYWORDS.has(parts[0].trim())) {
    return (
      <>
        {leading}
        {parts.map((part, idx) => {
          const clean = part.trim()
          let cls = "text-foreground"
          if (idx === 0) {
            cls = "font-medium text-amber-600 dark:text-amber-400"
          } else if (SPECIAL_POLICIES.has(clean)) {
            cls =
              clean === "DIRECT"
                ? "font-medium text-emerald-600 dark:text-emerald-400"
                : "font-medium text-rose-600 dark:text-rose-400"
          } else if (idx === parts.length - 1 || (parts.length >= 4 && idx === parts.length - 2)) {
            cls = "text-sky-600 dark:text-sky-400"
          } else if (idx === 1) {
            cls = "text-emerald-600 dark:text-emerald-400"
          } else {
            cls = "text-muted-foreground"
          }
          return (
            <Fragment key={idx}>
              {idx > 0 ? <span className="text-muted-foreground/70">,</span> : null}
              <span className={cls}>{part}</span>
            </Fragment>
          )
        })}
        {trailing}
      </>
    )
  }

  if (SPECIAL_POLICIES.has(trimmed)) {
    return (
      <>
        {leading}
        <span
          className={
            trimmed === "DIRECT"
              ? "font-medium text-emerald-600 dark:text-emerald-400"
              : "font-medium text-rose-600 dark:text-rose-400"
          }
        >
          {trimmed}
        </span>
        {trailing}
      </>
    )
  }

  return <span className="text-foreground/90">{val}</span>
}

function highlightYamlLine(line: string): ReactNode {
  if (!line.trim()) return line
  const trimmed = line.trimStart()
  const indent = line.slice(0, line.length - trimmed.length)

  if (trimmed.startsWith("#")) {
    return (
      <>
        {indent}
        <span className="italic text-muted-foreground/70">{trimmed}</span>
      </>
    )
  }

  // List item prefix "- "
  if (trimmed.startsWith("- ") || trimmed === "-") {
    const rest = trimmed.slice(trimmed === "-" ? 1 : 2)
    const dash = trimmed === "-" ? "-" : "- "
    // Inline key inside list item: "- name: PROXY"
    const keyMatch = rest.match(/^([A-Za-z0-9_.-]+)(\s*:\s*)(.*)$/)
    if (keyMatch) {
      return (
        <>
          {indent}
          <span className="text-muted-foreground">{dash}</span>
          <span className="font-medium text-sky-600 dark:text-sky-400">{keyMatch[1]}</span>
          <span className="text-muted-foreground/80">{keyMatch[2]}</span>
          {highlightValue(keyMatch[3])}
        </>
      )
    }
    return (
      <>
        {indent}
        <span className="text-muted-foreground">{dash}</span>
        {highlightValue(rest)}
      </>
    )
  }

  // Key: value (supporting quotes inside key too)
  const kvMatch = trimmed.match(/^([A-Za-z0-9_."'/*-]+)(\s*:\s*)(.*)$/)
  if (kvMatch) {
    return (
      <>
        {indent}
        <span className="font-medium text-sky-600 dark:text-sky-400">{kvMatch[1]}</span>
        <span className="text-muted-foreground/80">{kvMatch[2]}</span>
        {kvMatch[3] ? highlightValue(kvMatch[3]) : null}
      </>
    )
  }

  return highlightValue(line)
}

function highlightJsonLine(line: string): ReactNode {
  if (!line.trim()) return line
  const parts: ReactNode[] = []
  const regex = /("(?:\\.|[^"\\])*")(\s*:)?|\b(true|false|null)\b|(-?\d+(?:\.\d+)?)/g
  let lastIndex = 0
  let match: RegExpExecArray | null
  let keyCounter = 0

  while ((match = regex.exec(line)) !== null) {
    if (match.index > lastIndex) {
      parts.push(
        <span key={`p-${keyCounter++}`} className="text-muted-foreground/80">
          {line.slice(lastIndex, match.index)}
        </span>,
      )
    }

    const strToken = match[1]
    const colon = match[2]
    const boolToken = match[3]
    const numToken = match[4]

    if (strToken !== undefined) {
      if (colon) {
        parts.push(
          <span key={`k-${keyCounter++}`} className="font-medium text-sky-600 dark:text-sky-400">
            {strToken}
          </span>,
        )
        parts.push(
          <span key={`c-${keyCounter++}`} className="text-muted-foreground/80">
            {colon}
          </span>,
        )
      } else {
        parts.push(
          <span key={`s-${keyCounter++}`} className="text-emerald-600 dark:text-emerald-400">
            {strToken}
          </span>,
        )
      }
    } else if (boolToken !== undefined) {
      parts.push(
        <span key={`b-${keyCounter++}`} className="font-medium text-violet-600 dark:text-violet-400">
          {boolToken}
        </span>,
      )
    } else if (numToken !== undefined) {
      parts.push(
        <span key={`n-${keyCounter++}`} className="text-amber-600 dark:text-amber-400">
          {numToken}
        </span>,
      )
    }
    lastIndex = regex.lastIndex
  }

  if (lastIndex < line.length) {
    parts.push(
      <span key={`e-${keyCounter++}`} className="text-muted-foreground/80">
        {line.slice(lastIndex)}
      </span>,
    )
  }
  return parts
}

function highlightSurgeLine(line: string): ReactNode {
  const trimmed = line.trim()
  if (!trimmed) return line
  if (trimmed.startsWith("#") || trimmed.startsWith(";")) {
    return <span className="italic text-muted-foreground/70">{line}</span>
  }
  if (/^\[[^\]]+\]$/.test(trimmed)) {
    return <span className="font-semibold text-violet-600 dark:text-violet-400">{line}</span>
  }
  const eqIndex = line.indexOf("=")
  if (eqIndex > 0) {
    const key = line.slice(0, eqIndex)
    const val = line.slice(eqIndex + 1)
    return (
      <>
        <span className="font-medium text-sky-600 dark:text-sky-400">{key}</span>
        <span className="text-muted-foreground/80">=</span>
        {highlightValue(val)}
      </>
    )
  }
  return highlightValue(line)
}

function highlightLinkLine(line: string): ReactNode {
  const schemeMatch = line.match(/^([a-zA-Z0-9+.-]+:\/\/)(.*)$/)
  if (schemeMatch) {
    const hashIdx = schemeMatch[2].indexOf("#")
    if (hashIdx >= 0) {
      return (
        <>
          <span className="font-medium text-sky-600 dark:text-sky-400">{schemeMatch[1]}</span>
          <span className="text-foreground/85">{schemeMatch[2].slice(0, hashIdx)}</span>
          <span className="font-medium text-emerald-600 dark:text-emerald-400">
            {schemeMatch[2].slice(hashIdx)}
          </span>
        </>
      )
    }
    return (
      <>
        <span className="font-medium text-sky-600 dark:text-sky-400">{schemeMatch[1]}</span>
        <span className="text-foreground/85">{schemeMatch[2]}</span>
      </>
    )
  }
  return <span className="break-all text-emerald-600 dark:text-emerald-400">{line}</span>
}

function highlightLine(line: string, language: CodeHighlightLanguage): ReactNode {
  switch (language) {
    case "clash":
      return highlightYamlLine(line)
    case "singbox":
      return highlightJsonLine(line)
    case "surge":
      return highlightSurgeLine(line)
    case "v2ray":
    case "base64":
    case "links":
      return highlightLinkLine(line)
    default:
      return line
  }
}

export function CodeHighlightBlock({
  code,
  language,
  emptyText = "",
  className,
}: CodeHighlightBlockProps) {
  const lines = useMemo(() => {
    if (!code) return []
    return code.replace(/\r\n/g, "\n").split("\n")
  }, [code])

  if (!code) {
    return (
      <div
        className={cn(
          "flex h-[460px] items-center justify-center rounded-lg border border-border bg-muted/30 p-4 font-mono text-xs text-muted-foreground",
          className,
        )}
      >
        {emptyText}
      </div>
    )
  }

  return (
    <div
      className={cn(
        "h-[460px] overflow-auto rounded-lg border border-border bg-muted/35 font-mono text-xs leading-[1.6] text-foreground",
        className,
      )}
    >
      <table className="w-full border-collapse">
        <tbody>
          {lines.map((line, idx) => (
            <tr key={idx} className="hover:bg-muted/45">
              <td
                aria-hidden="true"
                className="w-11 select-none border-r border-border/50 bg-muted/20 px-2.5 py-[1px] text-right align-top tabular-nums text-[11px] text-muted-foreground/55"
              >
                {idx + 1}
              </td>
              <td className="whitespace-pre px-3 py-[1px] align-top">
                {line ? highlightLine(line, language) : "\u00a0"}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}
