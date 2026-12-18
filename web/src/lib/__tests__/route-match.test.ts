import assert from "node:assert/strict"
import { describe, it } from "node:test"

import {
  applyStatusClass,
  isValidPortValue,
  matchTypeLabel,
  matchValueValid,
  normalizeMatchValue,
  targetClassNames,
  targetStrategyShortLabel,
} from "../route-match.ts"

describe("isValidPortValue", () => {
  it("accepts 1..65535", () => {
    assert.equal(isValidPortValue("443"), true)
    assert.equal(isValidPortValue("65535"), true)
  })

  it("rejects zero, out-of-range and non-numeric input", () => {
    assert.equal(isValidPortValue("0"), false)
    assert.equal(isValidPortValue("65536"), false)
    assert.equal(isValidPortValue("44a"), false)
  })
})

describe("matchValueValid", () => {
  it("validates hostnames for domain types", () => {
    assert.equal(matchValueValid("domain", "api.example.com"), true)
    assert.equal(matchValueValid("domain_suffix", "example.com"), true)
    assert.equal(matchValueValid("domain", "not a host"), false)
  })

  it("validates CIDR for ip and source types", () => {
    assert.equal(matchValueValid("ip_cidr", "192.0.2.0/24"), true)
    assert.equal(matchValueValid("source", "192.0.2.0/24"), true)
    assert.equal(matchValueValid("ip_cidr", "300.0.0.1/24"), false)
  })

  it("validates ports, country codes and geosite categories", () => {
    assert.equal(matchValueValid("port", "443"), true)
    assert.equal(matchValueValid("geoip", "CN"), true)
    assert.equal(matchValueValid("geoip", "CHN"), false)
    assert.equal(matchValueValid("geosite", "category-ads"), true)
    assert.equal(matchValueValid("geosite", "bad category!"), false)
  })

  it("rejects an empty value for every type", () => {
    assert.equal(matchValueValid("domain", ""), false)
  })
})

describe("normalizeMatchValue", () => {
  it("lowercases domain-ish values and trims", () => {
    assert.equal(normalizeMatchValue("domain", "  API.Example.COM "), "api.example.com")
    assert.equal(normalizeMatchValue("geosite", "Category-Ads"), "category-ads")
  })

  it("uppercases country codes", () => {
    assert.equal(normalizeMatchValue("geoip", " cn "), "CN")
  })

  it("leaves numeric values untouched", () => {
    assert.equal(normalizeMatchValue("port", " 443 "), "443")
  })
})

describe("matchTypeLabel", () => {
  it("maps known types to short labels", () => {
    assert.equal(matchTypeLabel("domain_suffix"), "suffix")
    assert.equal(matchTypeLabel("ip_cidr"), "CIDR")
  })
})

describe("targetStrategyShortLabel", () => {
  it("maps known strategies and falls back to the raw value", () => {
    assert.equal(targetStrategyShortLabel("url-test"), "URL test")
    assert.equal(targetStrategyShortLabel("custom"), "custom")
  })
})

describe("targetClassNames", () => {
  it("maps target types to badges", () => {
    assert.equal(targetClassNames("group"), "badge-success")
    assert.equal(targetClassNames("pool"), "badge-accent")
    assert.equal(targetClassNames("tag"), "badge-warning")
    assert.equal(targetClassNames("reject"), "badge-danger")
    assert.equal(targetClassNames("unknown"), "badge-info")
  })
})

describe("applyStatusClass", () => {
  it("maps runtime states to badges", () => {
    assert.equal(applyStatusClass("active"), "badge-success")
    assert.equal(applyStatusClass("pending"), "badge-warning")
    assert.equal(applyStatusClass("stopping"), "badge-warning")
    assert.equal(applyStatusClass("error"), "badge-danger")
    assert.equal(applyStatusClass("anything"), "border-border text-muted-foreground")
  })
})
