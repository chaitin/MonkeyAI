import { lazy, Suspense, useEffect, useId, useRef } from "react"
import { useTranslation } from "react-i18next"
import { useAppToast } from "@/components/animated-toast-provider"
import { LocalizedMessage } from "@/components/localized-message"
import {
  Field,
  FieldGroup,
  FieldLabel,
  FieldTitle,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { useNotificationImageOrigin } from "@/hooks/use-notification-image-origin"
import { api } from "@/lib/api"
import {
  trustedImageURL,
  type NotificationContent,
} from "@/lib/notification-content"
import { LocalizedError, uiError } from "@/lib/ui-message"

const MarkdownEditor = lazy(async () => ({
  default: (await import("@/components/markdown-editor")).MarkdownEditor,
}))

export function NotificationFields({
  value,
  onChange,
  onSave,
  imageOrigin,
  disabled = false,
  onUploadingChange,
}: {
  value: NotificationContent
  onChange: (next: NotificationContent) => void
  onSave: () => void
  imageOrigin: string
  disabled?: boolean
  onUploadingChange: (uploading: boolean) => void
}) {
  const { t } = useTranslation()
  const id = useId()
  const { showToast } = useAppToast()
  const uploads = useRef(0)
  useEffect(() => () => onUploadingChange(false), [onUploadingChange])
  async function uploadImage(file: File, signal: AbortSignal): Promise<string> {
    uploads.current++
    onUploadingChange(true)
    try {
      if (!imageOrigin)
        throw new LocalizedError(
          "pages.notificationContent.imageUnavailable",
          t("pages.notificationContent.imageUnavailable")
        )
      if (
        !file.size ||
        file.size > 10 * 1024 * 1024 ||
        !["image/png", "image/jpeg", "image/webp"].includes(file.type)
      )
        throw new LocalizedError(
          "pages.notificationContent.uploadHint",
          t("pages.notificationContent.uploadHint")
        )
      const form = new FormData()
      form.append("file", file)
      const result = await api<{ url: string }>(
        "/api/admin/v1/notifications/images/upload",
        {
          method: "POST",
          body: form,
          signal,
        }
      )
      if (!trustedImageURL(result.url, imageOrigin))
        throw new LocalizedError(
          "pages.notificationContent.invalidImage",
          t("pages.notificationContent.invalidImage")
        )
      return result.url
    } catch (reason) {
      if (!signal.aborted)
        showToast({
          status: "error",
          title: (
            <LocalizedMessage
              message={uiError(reason, "webUi.requestFailed")}
            />
          ),
        })
      throw reason
    } finally {
      uploads.current--
      if (!signal.aborted) onUploadingChange(uploads.current > 0)
    }
  }
  return (
    <FieldGroup className="min-w-0 gap-4">
      <Field data-disabled={disabled}>
        <FieldLabel htmlFor={id}>
          {t("pages.notificationContent.title")}
        </FieldLabel>
        <Input
          id={id}
          value={value.title}
          disabled={disabled}
          onChange={(event) =>
            onChange({ ...value, title: event.target.value })
          }
        />
      </Field>
      <Suspense fallback={<p role="status">{t("resources.loading")}</p>}>
        <Field data-disabled={disabled} aria-labelledby={id + "-body"}>
          <FieldTitle id={id + "-body"}>
            {t("pages.notificationContent.body")}
          </FieldTitle>
          <p className="text-sm text-muted-foreground">
            {t("pages.notificationContent.uploadHint")}
          </p>
          <div className="h-[36vh] min-h-56 min-w-0" inert={disabled}>
            <MarkdownEditor
              key={imageOrigin}
              imageOrigin={imageOrigin}
              value={value.body}
              readOnly={disabled}
              onChange={(body) => onChange({ ...value, body })}
              onSave={() => {
                if (!uploads.current) onSave()
              }}
              onImageUpload={uploadImage}
              notificationPreview
            />
          </div>
        </Field>
      </Suspense>
    </FieldGroup>
  )
}

export function NotificationPreview({ body }: { body: string }) {
  const { t } = useTranslation()
  const imageOrigin = useNotificationImageOrigin()
  return (
    <div className="max-h-[45vh] min-w-0 overflow-y-auto">
      <Suspense fallback={<p role="status">{t("resources.loading")}</p>}>
        <MarkdownEditor
          key={imageOrigin + body}
          imageOrigin={imageOrigin}
          value={body}
          readOnly
        />
      </Suspense>
    </div>
  )
}
