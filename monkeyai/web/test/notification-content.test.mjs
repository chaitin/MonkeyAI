import assert from "node:assert/strict"
import test from "node:test"
import { MarkdownManager } from "@tiptap/markdown"

import {
  httpsOrigin,
  imageMarkdown,
  notificationContentError,
  trustedImageURL,
} from "../src/lib/notification-content.ts"
import { notificationPreviewExtensions } from "../src/lib/notification-preview.ts"

const origin = "https://admin.example.com"
const validate = (body, title = "标题") =>
  notificationContentError({ title, body }, origin)

test("notification limits count trimmed Unicode code points and Markdown syntax", () => {
  const title = "🍎".repeat(100)
  const body = "**" + "汉".repeat(4996) + "**"
  assert.equal(validate(" " + body + "\n", title + " "), "")
  assert.match(validate("内容", " "), /titleLength/)
  assert.match(validate(body, title + "x"), /titleLength/)
  assert.match(validate("\n"), /bodyLength/)
  assert.match(validate(body + "x"), /bodyLength/)
})

test("notification images require the public HTTPS origin and no credentials", () => {
  assert.equal(httpsOrigin("https://ADMIN.example.com:443/path/"), origin)
  assert.equal(httpsOrigin("http://admin.example.com"), "")
  assert.equal(trustedImageURL(origin + "/image", ""), false)
  for (const url of [
    "http://admin.example.com/image",
    "https://admin.example.com:444/image",
    "https://admin.example.com.invalid/image",
    "https://user:pass@admin.example.com/image",
    "//admin.example.com/image",
    "data:image/png;base64,AAAA",
  ]) {
    assert.match(validate(`> ![x](${url})`), /invalidImage/)
    assert.match(validate(`![x][ref]\n\n[ref]: ${url}`), /invalidImage/)
  }
  assert.match(validate("<img src='https://admin.example.com/image'>"), /html/)
  assert.equal(validate("`<img src='local'>`\n\n`![x](local)`"), "")
})

test("notification previews suppress raw HTML and never create untrusted image elements", () => {
  const extensions = notificationPreviewExtensions(origin, "无法加载")
  const parser = new MarkdownManager({
    extensions,
    marked: extensions.find((item) => item.name === "markdown").options.marked,
  })
  const image = extensions.find((item) => item.name === "image")
  const render = (input) => {
    const [node] = parser.parse(input).content
    return image.config.renderHTML({ node })
  }
  const html = '<img src="bad">'
  assert.equal(parser.parse(html).content[0].content[0].text, html)
  assert.deepEqual(render("![替代文字](https://other.example.com/bad)"), [
    "span",
    {},
    "替代文字",
  ])
  assert.deepEqual(render("![](data:image/png;base64,AAAA)"), [
    "span",
    {},
    "无法加载",
  ])
  const alt = "说明 ](other) ![文字"
  const source = imageMarkdown(origin + "/a(1).jpg", alt)
  assert.equal(validate(source), "")
  const [tag, attrs] = render(source)
  assert.equal(tag, "img")
  assert.equal(attrs.src, origin + "/a%281%29.jpg")
  assert.equal(attrs.alt, alt)
})


test("notification asset previews use the authenticated local proxy only for trusted assets", () => {
  const image = notificationPreviewExtensions(origin, "missing").find((item) => item.name === "image")
  const path = "/api/notifications/images/2e7f689d-957d-40ed-9139-009801834f2f.png"
  const render = (src) => image.config.renderHTML({ node: { attrs: { src, alt: "image" } } })
  assert.equal(render(origin + path)[1].src, path)
  assert.equal(render("https://other.example" + path)[0], "span")
  assert.equal(render(origin + "/other.png")[1].src, origin + "/other.png")
})
