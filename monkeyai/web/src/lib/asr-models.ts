export const asrModels = [
  {
    id: "speech-to-text",
    provider: "baizhiyun",
    label: "百智云智能语音",
    baseUrl: "wss://asrmodel.app.baizhi.cloud/openapi/v1/realtime",
    guide: "https://asrmodel.app.baizhi.cloud/developer-access",
    batch: false,
  },
  {
    id: "paraformer-realtime-v2",
    provider: "aliyun_dashscope",
    label: "百炼 Paraformer-Realtime-V2",
    baseUrl:
      "wss://{workspace_id}.{region}.maas.aliyuncs.com/api-ws/v1/inference",
    guide: "https://help.aliyun.com/zh/model-studio/paraformer-client-events",
    batch: false,
  },
  {
    id: "bigmodel",
    provider: "volcengine",
    label: "火山豆包",
    baseUrl: "wss://openspeech.bytedance.com/api/v3/sauc/bigmodel_async",
    guide: "https://www.volcengine.com/docs/6561/1354869",
    batch: false,
  },
  {
    id: "fun-asr",
    provider: "aliyun_dashscope",
    label: "百炼 Fun-ASR",
    baseUrl:
      "https://{workspace_id}.{region}.maas.aliyuncs.com/api/v1/services/audio/asr/transcription",
    guide:
      "https://help.aliyun.com/zh/model-studio/fun-asr-recorded-speech-recognition-http-api",
    batch: true,
  },
  {
    id: "deepseek-asr",
    provider: "deepseek",
    label: "DeepSeek ASR",
    baseUrl: "https://api.deepseek.com/v1/tools/asr",
    guide: "https://api-docs.deepseek.com/zh-cn/guides/asr/",
    batch: true,
  },
] as const

export function asrBaseUrl(id: string, workspace = "", region = "cn-beijing") {
  const model = asrModels.find((m) => m.id === id)
  if (!model) return ""
  if (model.provider !== "aliyun_dashscope") return model.baseUrl
  const template = model.baseUrl.replace("{region}", region)
  return workspace.trim() ? template.replace("{workspace_id}", workspace.trim()) : ""
}

export type ASRFields = {
  asr_config?: {
    language: string
    max_duration_seconds: number
    timeout_seconds: number
    itn_enabled?: boolean
    punctuation_enabled?: boolean
  }
  asr_pricing?: { audio_credits_per_minute: string }
  provider_options?: {
    workspace_id?: string
    region?: string
    resource_id?: string
    storage_profile_id?: string
  }
  app_key_configured?: boolean
}

export function asrConnection(id: string, form: FormData, original?: ASRFields) {
  const entry = asrModels.find((item) => item.id === id)
  if (!entry) throw new Error("请选择语音模型")
  const value = (name: string) => String(form.get(name) ?? "").trim()
  const legacy = value("appKey") || value("accessKey")
  if (legacy && (!value("appKey") || !value("accessKey") || value("apiKey")))
    throw new Error("请填写完整的一套火山凭据")
  const provider_options =
    entry.provider === "aliyun_dashscope"
      ? {
          workspace_id: value("workspace"),
          region: value("region"),
          storage_profile_id: entry.batch ? "default" : undefined,
        }
      : entry.provider === "volcengine"
        ? {
            resource_id: value("resource"),
            app_key: value("appKey") || undefined,
            access_key: value("accessKey") || undefined,
          }
        : {}
  return {
    model_id: id,
    base_url: value("baseUrl"),
    proxy_id: value("proxyId").replace(/^__direct__$/, ""),
    provider: entry.provider,
    protocol: entry.batch ? "asr_batch_http" : "asr_realtime_ws",
    provider_options,
    api_key: value("apiKey") || undefined,
    asr_config: {
      ...original?.asr_config,
      language: value("language"),
      max_duration_seconds: Number(value("seconds")),
      timeout_seconds: Number(value("timeout")),
    },
  }
}

export function asrPayload(id: string, form: FormData, original?: ASRFields) {
  return {
    ...asrConnection(id, form, original),
    kind: "asr",
    asr_pricing: {
      audio_credits_per_minute: String(form.get("perMinute") ?? "").trim(),
    },
    credit_multiplier: Number(form.get("multiplier")) || 1,
  }
}
