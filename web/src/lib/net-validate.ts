const HOSTNAME_LABEL = /^[A-Za-z0-9_](?:[A-Za-z0-9_-]{0,61}[A-Za-z0-9_])?$/

export function isIpv4(value: string): boolean {
  const parts = value.split(".")
  if (parts.length !== 4) return false
  return parts.every(
    (part) => /^\d{1,3}$/.test(part) && Number(part) >= 0 && Number(part) <= 255,
  )
}

export function isIpv6(value: string): boolean {
  if (!value.includes(":")) return false
  try {
    // The URL parser rejects malformed IPv6 literals but accepts compressed forms.
    new URL(`http://[${value}]/`)
    return true
  } catch {
    return false
  }
}

export function isValidIp(value: string): boolean {
  return isIpv4(value) || isIpv6(value)
}

export function isValidHostname(value: string): boolean {
  if (!value || value.length > 253) return false
  return value.split(".").every((label) => HOSTNAME_LABEL.test(label))
}

export function isValidHostPattern(value: string): boolean {
  if (value.startsWith("+.") || value.startsWith("*.")) {
    const suffix = value.slice(2)
    return suffix.includes(".") && isValidHostname(suffix)
  }
  return isValidHostname(value)
}

export function isValidCidr(value: string): boolean {
  const slash = value.indexOf("/")
  if (slash <= 0 || slash !== value.lastIndexOf("/")) return false
  const address = value.slice(0, slash)
  const prefixText = value.slice(slash + 1)
  if (!/^\d{1,3}$/.test(prefixText)) return false
  const prefix = Number(prefixText)
  if (isIpv4(address)) return prefix >= 0 && prefix <= 32
  if (isIpv6(address)) return prefix >= 0 && prefix <= 128
  return false
}
