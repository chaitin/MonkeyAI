import { useEffect, useRef, useState } from "react"
import { useTranslation } from "react-i18next"
import { Button } from "@/components/ui/button"
import {
  Field,
  FieldDescription,
  FieldGroup,
  FieldLabel,
} from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { api } from "@/lib/api"
import { asrConnection, asrModels, type ASRFields } from "@/lib/asr-models"

const regions = ["cn-beijing", "ap-southeast-1"]
const resources = ["volc.seedasr.sauc.duration", "volc.seedasr.sauc.concurrent"]

type ProbeResult = { expected: string; text: string; matched: boolean }

export function ASRProbe({
  id,
  resourceId,
  original,
  disabled,
}: {
  id: string
  resourceId?: string
  original?: ASRFields
  disabled: boolean
}) {
  const button = useRef<HTMLButtonElement>(null)
  const request = useRef<AbortController | null>(null)
  const [pending, setPending] = useState(false)
  const [result, setResult] = useState<ProbeResult>()
  const [error, setError] = useState("")

  useEffect(() => {
    const form = button.current?.form
    const reset = () => {
      request.current?.abort()
      request.current = null
      setPending(false)
      setError("")
      setResult(undefined)
    }
    form?.addEventListener("input", reset)
    form?.addEventListener("change", reset)
    return () => {
      request.current?.abort()
      form?.removeEventListener("input", reset)
      form?.removeEventListener("change", reset)
    }
  }, [])

  async function test() {
    const form = button.current?.form
    if (!form || request.current) return
    const controller = new AbortController()
    request.current = controller
    setPending(true)
    setResult(undefined)
    setError("")
    try {
      const config = asrConnection(id, new FormData(form), original)
      const data = await api<ProbeResult>("/api/admin/v1/models/asr/probe", {
        method: "POST",
        signal: controller.signal,
        body: JSON.stringify({ ...config, model_resource_id: resourceId }),
      })
      if (!controller.signal.aborted) setResult(data)
    } catch (err) {
      if (!controller.signal.aborted) setError((err as Error).message)
    } finally {
      if (request.current === controller) {
        request.current = null
        setPending(false)
      }
    }
  }

  return (
    <div className="space-y-2 border-t pt-3 text-sm">
      <div className="flex items-center gap-3">
        <Button ref={button} type="button" variant="outline" loading={pending}
          disabled={disabled || pending} onClick={test}>
          {pending ? "识别中…" : "测试识别"}
        </Button>
        <p className="text-xs text-muted-foreground">
          将约 6 秒的中文样本发送给所选服务，供应商可能收费。测试不会保存配置。
        </p>
      </div>
      {error && <p role="alert" className="break-words text-destructive">{error}</p>}
      {result && (
        <div role="status" className="max-h-28 space-y-1 overflow-auto rounded-md bg-muted p-2 text-xs break-words">
          <p className="font-medium">{result.matched ? "识别结果与样本一致" : "识别结果与样本不一致"}</p>
          <p>原文：{result.expected}</p>
          <p>识别：{result.text}</p>
        </div>
      )}
    </div>
  )
}

export function ASRSelect({
  id,
  items,
  ...props
}: {
  id: string
  items: { value: string; label: string }[]
  name?: string
  value?: string
  defaultValue?: string
  onValueChange?: (value: string | null) => void
}) {
  return (
    <Select items={items} {...props}>
      <SelectTrigger id={id} className="w-full min-w-0">
        <SelectValue className="min-w-0 truncate" />
      </SelectTrigger>
      <SelectContent className="w-max min-w-[var(--anchor-width)] max-w-[calc(100vw-2rem)]">
        <SelectGroup>
          {items.map(({ value, label }) => (
            <SelectItem key={value} value={value} label={label}>
              {label}
            </SelectItem>
          ))}
        </SelectGroup>
      </SelectContent>
    </Select>
  )
}

export function ASRForm({
  id,
  original,
  draft,
  onHostChange,
}: {
  id: string
  original?: ASRFields
  draft: Record<string, string>
  onHostChange: (field: "workspace" | "region", value: string) => void
}) {
  const { i18n } = useTranslation()
  const model = asrModels.find((m) => m.id === id)
  if (!model) return null
  const opts = original?.provider_options,
    config = original?.asr_config
  const languageNames = new Intl.DisplayNames(i18n.resolvedLanguage ?? i18n.language, {
    type: "language",
  })
  const languages =
    id === "deepseek-asr" || id === "bigmodel"
      ? ["auto"]
      : [
          "auto",
          config?.language === "zh" ? "zh" : "zh-CN",
          config?.language === "en" ? "en" : "en-US",
        ]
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
                onChange={(event) => onHostChange("workspace", event.target.value)}
              />
            </Field>
            <Field>
              <FieldLabel htmlFor="asr-region">地域</FieldLabel>
              <ASRSelect
                id="asr-region"
                name="region"
                items={regions.map((value) => ({ value, label: value }))}
                value={draft.region || opts?.region || regions[0]}
                onValueChange={(value) => {
                  if (value) onHostChange("region", value)
                }}
              />
            </Field>
          </>
        )}
        {id === "bigmodel" && (
          <Field className="sm:col-span-2">
            <FieldLabel htmlFor="asr-resource">资源 ID</FieldLabel>
            <ASRSelect
              id="asr-resource"
              name="resource"
              items={resources.map((value) => ({ value, label: value }))}
              defaultValue={draft.resource || opts?.resource_id || resources[0]}
            />
          </Field>
        )}
        <Field>
          <FieldLabel htmlFor="asr-language">默认语言</FieldLabel>
          <ASRSelect
            id="asr-language"
            name="language"
            defaultValue={draft.language || config?.language || "auto"}
            items={languages.map((value) => ({
              value,
              label: value === "auto" ? "自动识别" : (languageNames.of(value.split("-")[0]) ?? value),
            }))}
          />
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
