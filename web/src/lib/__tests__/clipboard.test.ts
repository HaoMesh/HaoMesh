import assert from "node:assert/strict"
import { afterEach, describe, it } from "node:test"
import { copyWithSelection } from "../clipboard.ts"

const originalDocument = globalThis.document

afterEach(() => {
  Object.defineProperty(globalThis, "document", { value: originalDocument, configurable: true })
})

describe("copyWithSelection", () => {
  it("uses the synchronous selection path inside the click gesture", () => {
    const calls: string[] = []
    const area = {
      value: "",
      style: {} as Record<string, string>,
      setAttribute: () => {},
      focus: () => calls.push("focus"),
      select: () => calls.push("select"),
      setSelectionRange: () => calls.push("range"),
    }
    Object.defineProperty(globalThis, "document", {
      configurable: true,
      value: {
        activeElement: null,
        body: { appendChild: () => calls.push("append"), removeChild: () => calls.push("remove") },
        createElement: () => area,
        execCommand: () => { calls.push("exec"); return true },
      },
    })
    assert.equal(copyWithSelection("hello"), true)
    assert.equal(area.value, "hello")
    assert.deepEqual(calls, ["append", "focus", "select", "range", "exec", "remove"])
  })
})
