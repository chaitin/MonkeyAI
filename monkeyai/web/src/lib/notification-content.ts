import { Marked } from "marked"

export type NotificationContent = { title: string; body: string }

// Use an isolated parser: the knowledge-base editor registers additional
// tokenizers on the shared Marked instance, including embedded media.
const markdown = new Marked()

export function httpsOrigin(value: string): string {
  if (
    !/^https:\/\/[^/?#]+/i.test(value) ||
    /[\s\\]|^https:\/\/[^/?#]*@/i.test(value)
  )
    return ""
  try {
    return new URL(value).origin
  } catch {
    return ""
  }
}

export function trustedImageURL(value: string, imageOrigin: string) {
  return Boolean(imageOrigin) && httpsOrigin(value) === imageOrigin
}

export function imageMarkdown(url: string, alt: string) {
  const label = alt.trim().replace(/[\\[\]<>]/g, "\\$&")
  const src = url.trim().replaceAll("(", "%28").replaceAll(")", "%29")
  return `![${label}](${src})`
}

export function notificationContentError(
  { title, body }: NotificationContent,
  imageOrigin: string
) {
  title = title.trim()
  body = body.trim()
  if (!title || [...title].length > 100 || title.includes("\0"))
    return "pages.notificationContent.titleLength"
  if (!body || [...body].length > 5000 || body.includes("\0"))
    return "pages.notificationContent.bodyLength"
  let error = ""
  markdown.walkTokens(markdown.lexer(body), (token) => {
    if (token.type === "html") error = "pages.notificationContent.html"
    if (token.type === "image" && !trustedImageURL(token.href, imageOrigin)) {
      error = imageOrigin
        ? "pages.notificationContent.invalidImage"
        : "pages.notificationContent.imageUnavailable"
    }
  })
  return error
}
