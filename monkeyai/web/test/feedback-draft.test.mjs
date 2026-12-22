import assert from "node:assert/strict"
import test from "node:test"
import {
  clearFeedbackDrafts,
  readFeedbackDraft,
  saveFeedbackDraft,
} from "../src/lib/feedback-draft.ts"

test("feedback drafts are scoped to each admin and feedback, and cleared on logout", (t) => {
  const previous = Object.getOwnPropertyDescriptor(globalThis, "sessionStorage")
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, "sessionStorage", previous)
    else delete globalThis.sessionStorage
  })
  const storage = Object.create({
    getItem(key) {
      return this[key] ?? null
    },
    setItem(key, value) {
      this[key] = value
    },
    removeItem(key) {
      delete this[key]
    },
  })
  Object.defineProperty(globalThis, "sessionStorage", {
    configurable: true,
    value: storage,
  })
  storage.setItem("other", "keep")
  const draft = { title: "", body: "回复 ![](https://example.org/demo.png)" }
  saveFeedbackDraft("a:1", draft)
  assert.deepEqual(readFeedbackDraft("a:1"), draft)
  assert.equal(readFeedbackDraft("b:1"), null)
  assert.equal(readFeedbackDraft("a:2"), null)
  saveFeedbackDraft("a:2", draft)
  saveFeedbackDraft("a:1", null)
  assert.equal(readFeedbackDraft("a:1"), null)
  assert.deepEqual(readFeedbackDraft("a:2"), draft)
  clearFeedbackDrafts()
  assert.equal(readFeedbackDraft("a:2"), null)
  assert.equal(storage.getItem("other"), "keep")
})
