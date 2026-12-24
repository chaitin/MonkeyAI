import { useEffect, useState } from "react"
import { useAppToast } from "@/components/animated-toast-provider"
import {
  Field,
  FieldDescription,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import { api } from "@/lib/api"
import { asrModels, type ASRFields } from "@/lib/asr-models"

const selectClass =
  "h-9 w-full rounded-md border border-input bg-background px-2 text-sm"

export function ASRForm({
  id,
  original,
  draft,
}: {
  id: string
  original?: ASRFields
  draft: Record<string, string>
}) {
  const model = asrModels.find((m) => m.id === id)
  if (!model) return null
  const opts = original?.provider_options,
    config = original?.asr_config
  const languages =
    id === "deepseek-asr" || id === "bigmodel"
      ? ["auto"]
      : ["auto", "zh-CN", "en-US"]
  if (id === "paraformer-realtime-v2")
    languages.push("ja", "ko", "yue", "de", "fr", "ru")
  if (config?.language && !languages.includes(config.language))
    languages.push(config.language)
  return (
    <>
      <FieldDescription>
        开通对应服务后，创建并填写 API Key。
        <a
          className="underline"
          href={model.guide}
          target="_blank"
          rel="noopener noreferrer"
        >
          查看接入指引
        </a>
        {id === "fun-asr" &&
          "。需在服务端配置私有存储，确保百炼可通过签名地址读取音频。"}
        {original?.app_key_configured && "。已配置旧版凭据，留空保留原值。"}
      </FieldDescription>
      <FieldGroup className="grid gap-4 sm:grid-cols-2">
        {model.provider === "aliyun_dashscope" && (
          <>
            <Field>
              <FieldLabel htmlFor="asr-workspace">业务空间 ID</FieldLabel>
              <Input
                id="asr-workspace"
                name="workspace"
                required
                defaultValue={draft.workspace ?? opts?.workspace_id}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="asr-region">地域</FieldLabel>
              <select
                className={selectClass}
                id="asr-region"
                name="region"
                defaultValue={draft.region ?? opts?.region}
              >
                <option>cn-beijing</option>
                <option>ap-southeast-1</option>
              </select>
            </Field>
          </>
        )}
        {id === "bigmodel" && (
          <>
            <Field className="sm:col-span-2">
              <FieldLabel htmlFor="asr-resource">资源 ID</FieldLabel>
              <select
                id="asr-resource"
                className={selectClass}
                name="resource"
                defaultValue={draft.resource ?? opts?.resource_id}
              >
                <option>volc.seedasr.sauc.duration</option>
                <option>volc.seedasr.sauc.concurrent</option>
              </select>
            </Field>
            <Field>
              <FieldLabel htmlFor="asr-app-key">旧版 App Key</FieldLabel>
              <Input
                id="asr-app-key"
                name="appKey"
                autoComplete="new-password"
                type="password"
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="asr-access-key">旧版 Access Key</FieldLabel>
              <Input
                id="asr-access-key"
                name="accessKey"
                autoComplete="new-password"
                type="password"
              />
            </Field>
          </>
        )}
        <Field>
          <FieldLabel htmlFor="asr-language">默认语言</FieldLabel>
          <select
            id="asr-language"
            className={selectClass}
            name="language"
            defaultValue={draft.language ?? config?.language}
          >
            {languages.map((lang) => (
              <option value={lang} key={lang}>
                {lang === "auto" ? "自动识别" : lang}
              </option>
            ))}
          </select>
        </Field>
        <Field>
          <FieldLabel htmlFor="asr-seconds">录音上限（秒）</FieldLabel>
          <Input
            id="asr-seconds"
            name="seconds"
            type="number"
            min={1}
            max={120}
            required
            defaultValue={draft.seconds ?? config?.max_duration_seconds ?? 60}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="asr-price">每分钟积分</FieldLabel>
          <Input
            id="asr-price"
            name="perMinute"
            type="number"
            min={0}
            step="0.000001"
            required
            defaultValue={
              draft.perMinute ?? original?.asr_pricing?.audio_credits_per_minute
            }
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="asr-timeout">提交后等待（秒）</FieldLabel>
          <Input
            id="asr-timeout"
            name="timeout"
            type="number"
            min={1}
            max={120}
            required
            defaultValue={
              draft.timeout ??
              config?.timeout_seconds ??
              (model.batch ? 60 : 15)
            }
          />
        </Field>
      </FieldGroup>
    </>
  )
}

type Setting = { value: { default_model_id: string | null } }
const settingsPath = "/api/admin/v1/settings/asr"
export function DefaultASR({
  models,
}: {
  models: { id: string; displayName: string; enabled: boolean }[]
}) {
  const [current, setCurrent] = useState<string>()
  const [pending, setPending] = useState(false)
  const { showToast } = useAppToast()
  useEffect(() => {
    const controller = new AbortController()
    api<Setting>(settingsPath, { signal: controller.signal, cache: "no-store" })
      .then((s) => {
        if (!controller.signal.aborted)
          setCurrent(s.value.default_model_id ?? "")
      })
      .catch((err: Error) => {
        if (!controller.signal.aborted)
          showToast({ status: "error", title: err.message })
      })
    return () => controller.abort()
  }, [showToast])
  async function change(id: string) {
    setPending(true)
    try {
      const s = await api<Setting>(settingsPath, {
        method: "PUT",
        body: JSON.stringify({
          schema_version: 1,
          value: { default_model_id: id || null },
        }),
      })
      setCurrent(s.value.default_model_id ?? "")
    } catch (err) {
      showToast({ status: "error", title: (err as Error).message })
    } finally {
      setPending(false)
    }
  }
  const enabled = models.filter((m) => m.enabled)
  return (
    <label className="mb-4 flex items-center gap-3 text-sm">
      默认语音模型
      <select
        className={selectClass + " max-w-xs"}
        disabled={current === undefined || pending}
        value={current ?? ""}
        onChange={(e) => void change(e.target.value)}
      >
        <option value="">不设置</option>
        {current && !enabled.some((m) => m.id === current) && (
          <option value={current} disabled>
            当前默认项不在本页
          </option>
        )}
        {enabled.map((m) => (
          <option key={m.id} value={m.id}>
            {m.displayName}
          </option>
        ))}
      </select>
    </label>
  )
}
