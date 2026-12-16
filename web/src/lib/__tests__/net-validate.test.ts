import assert from "node:assert/strict"
import { describe, it } from "node:test"
import {
  isIpv4,
  isIpv6,
  isValidCidr,
  isValidHostname,
  isValidHostPattern,
  isValidIp,
} from "../net-validate.ts"

describe("net-validate", () => {
  describe("isIpv4", () => {
    it("accepts valid IPv4 addresses", () => {
      assert.equal(isIpv4("0.0.0.0"), true)
      assert.equal(isIpv4("255.255.255.255"), true)
      assert.equal(isIpv4("192.168.1.1"), true)
    })

    it("rejects invalid IPv4 addresses", () => {
      assert.equal(isIpv4("256.0.0.1"), false)
      assert.equal(isIpv4("1.2.3"), false)
      assert.equal(isIpv4("1.2.3.4.5"), false)
      assert.equal(isIpv4(""), false)
      assert.equal(isIpv4("1.2.3.a"), false)
    })
  })

  describe("isIpv6", () => {
    it("accepts valid IPv6 addresses", () => {
      assert.equal(isIpv6("::1"), true)
      assert.equal(isIpv6("2001:db8::1"), true)
      assert.equal(isIpv6("fe80::1"), true)
    })

    it("rejects invalid IPv6 addresses", () => {
      assert.equal(isIpv6("127.0.0.1"), false)
      assert.equal(isIpv6("2001:db8:::1"), false)
      assert.equal(isIpv6("2001:db8::zz"), false)
    })
  })

  describe("isValidIp", () => {
    it("combines IPv4 and IPv6 validation", () => {
      assert.equal(isValidIp("127.0.0.1"), true)
      assert.equal(isValidIp("::1"), true)
      assert.equal(isValidIp("not-an-ip"), false)
    })
  })

  describe("isValidHostname", () => {
    it("accepts valid hostnames", () => {
      assert.equal(isValidHostname("example.com"), true)
      assert.equal(isValidHostname("sub_1.a-b.co"), true)
    })

    it("rejects invalid hostnames", () => {
      assert.equal(isValidHostname(""), false)
      assert.equal(isValidHostname("a".repeat(254)), false)
      assert.equal(isValidHostname("-example.com"), false)
      assert.equal(isValidHostname("example-.com"), false)
      assert.equal(isValidHostname("exa mple.com"), false)
    })
  })

  describe("isValidHostPattern", () => {
    it("accepts wildcard DoH domain prefixes", () => {
      assert.equal(isValidHostPattern("+.linux.do"), true)
      assert.equal(isValidHostPattern("*.linux.do"), true)
      assert.equal(isValidHostPattern("linux.do"), true)
      assert.equal(isValidHostPattern("*.do"), false)
      assert.equal(isValidHostPattern("+."), false)
    })
  })

  describe("isValidCidr", () => {
    it("accepts valid IPv4 and IPv6 CIDR ranges", () => {
      assert.equal(isValidCidr("10.0.0.0/8"), true)
      assert.equal(isValidCidr("192.168.1.0/32"), true)
      assert.equal(isValidCidr("2001:db8::/32"), true)
      assert.equal(isValidCidr("2001:db8::/128"), true)
    })

    it("rejects invalid CIDR ranges", () => {
      assert.equal(isValidCidr("10.0.0.0/33"), false)
      assert.equal(isValidCidr("2001:db8::/129"), false)
      assert.equal(isValidCidr("10.0.0.0"), false)
      assert.equal(isValidCidr("10.0.0.0//8"), false)
    })
  })
})
