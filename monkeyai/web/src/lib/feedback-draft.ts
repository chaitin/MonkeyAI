import type { NotificationContent } from "./notification-content"

const prefix = "feedback-notification:"

export function readFeedbackDraft(key: string): NotificationContent | null {
  try {
    const raw = sessionStorage.getItem(prefix + key)
    if (!raw) return null
    const draft = JSON.parse(raw)
    if (typeof draft?.title === "string" && typeof draft.body === "string")
      return { title: draft.title, body: draft.body }
  } catch {
    // 存储不可用或内容损坏时使用默认文案。
  }
  return null
}

export function saveFeedbackDraft(
  key: string,
  draft: NotificationContent | null
) {
  try {
    if (draft) sessionStorage.setItem(prefix + key, JSON.stringify(draft))
    else sessionStorage.removeItem(prefix + key)
  } catch {
    // 浏览器禁用存储或配额不足时仍保留弹窗内的编辑内容。
  }
}

export function clearFeedbackDrafts() {
  try {
    for (const key of Object.keys(sessionStorage)) {
      if (key.startsWith(prefix)) sessionStorage.removeItem(key)
    }
  } catch {
    // 浏览器可能禁用会话存储。
  }
}
