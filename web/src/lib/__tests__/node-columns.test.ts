import assert from "node:assert/strict"
import { describe, it } from "node:test"
import {
  NODE_COLUMN_BY_KEY,
  defaultColumnPreferences,
  normalizeNodeColumnOrder,
  parseColumnParam,
  parseNodeColumnPreferences,
  serializeColumnParam,
  serializeNodeColumnPreferences,
} from "../node-columns.ts"

describe("node column persistence", () => {
  it("round-trips visibility, forced overrides and order", () => {
    const prefs = defaultColumnPreferences()
    prefs.visible.delete("country")
    prefs.visible.add("tags")
    prefs.forced.add("tags")
    const custom = {
      ...prefs,
      order: normalizeNodeColumnOrder([
        "tags",
        ...prefs.order.filter((key) => key !== "tags"),
      ]),
    }
    const restored = parseNodeColumnPreferences(
      serializeNodeColumnPreferences(custom),
    )
    assert.ok(restored)
    assert.equal(restored.visible.has("country"), false)
    assert.equal(restored.visible.has("tags"), true)
    assert.equal(restored.forced.has("tags"), true)
    assert.deepEqual(restored.order, custom.order)
    assert.equal(restored.order[0], "tags")
    assert.equal(restored.visible.has("actions"), true)
  })

  it("always keeps required columns and drops unknown/pinned entries", () => {
    const restored = parseNodeColumnPreferences(
      JSON.stringify({
        visible: ["unknown", "node", "country"],
        forced: ["node", "unknown", "country"],
        order: ["unknown", "tags", "node", "country", "tags"],
      }),
    )
    assert.ok(restored)
    assert.equal(restored.visible.has("actions"), true)
    assert.equal(restored.visible.has("country"), true)
    assert.equal(restored.visible.has("unknown"), false)
    assert.equal(restored.forced.has("country"), true)
    assert.equal(restored.forced.has("node"), false)
    assert.equal(restored.order.includes("node"), false)
    assert.equal(restored.order.includes("unknown"), false)
    assert.equal(new Set(restored.order).size, restored.order.length)
  })

  it("returns null for corrupt or legacy-shaped values", () => {
    assert.equal(parseNodeColumnPreferences(null), null)
    assert.equal(parseNodeColumnPreferences("{"), null)
    assert.equal(parseNodeColumnPreferences("[]"), null)
    assert.equal(parseNodeColumnPreferences('{"order":["tags"]}'), null)
  })

  it("keeps URL cols round-trip compatible with saved preferences", () => {
    const prefs = parseColumnParam("-country,+tags")
    assert.equal(prefs.visible.has("country"), false)
    assert.equal(prefs.visible.has("tags"), true)
    assert.equal(prefs.forced.has("tags"), true)
    const restored = parseNodeColumnPreferences(
      serializeNodeColumnPreferences(prefs),
    )
    assert.ok(restored)
    assert.equal(restored.visible.has("country"), false)
    assert.equal(restored.forced.has("tags"), true)
    assert.equal(NODE_COLUMN_BY_KEY.actions.required, true)
    const param = serializeColumnParam(prefs)
    assert.ok(param?.includes("tags"))
    assert.ok(param?.includes("-country"))
    assert.deepEqual(parseColumnParam(param ?? ""), prefs)
  })
})
