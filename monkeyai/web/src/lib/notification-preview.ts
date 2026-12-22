import Image from "@tiptap/extension-image"
import { TableKit } from "@tiptap/extension-table"
import { Markdown } from "@tiptap/markdown"
import StarterKit from "@tiptap/starter-kit"
import { Marked, type marked } from "marked"

import { trustedImageURL } from "./notification-content.ts"

export function notificationPreviewExtensions(
  origin: string,
  imageFallback: string
) {
  // EditorMarkdown sends each keystroke directly to Tiptap. Disable both
  // HTML tokenizers there, before it can parse any raw fragment into a DOM.
  const parser = new Marked({
    tokenizer: { html: () => undefined, tag: () => undefined },
  })
  return [
    StarterKit.configure({ trailingNode: false, undoRedo: false }),
    TableKit,
    Markdown.configure({ marked: parser as unknown as typeof marked }),
    Image.extend({
      renderHTML({ node }) {
        const { src, alt } = node.attrs
        const label = alt || imageFallback
        if (!trustedImageURL(src, origin)) return ["span", {}, label]
        const url = new URL(src)
        const localAsset =
          /^\/api\/notifications\/images\/[0-9a-f-]+\.(png|jpeg|webp)$/.test(
            url.pathname
          )
        return [
          "img",
          {
            src: localAsset ? url.pathname : src,
            alt: label,
            referrerpolicy: "no-referrer",
          },
        ]
      },
    }).configure({ inline: true }),
  ]
}
