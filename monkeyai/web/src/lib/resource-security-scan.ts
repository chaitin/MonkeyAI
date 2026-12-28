import { BanIcon, KeyRoundIcon, ShieldCheckIcon, TriangleAlertIcon } from "lucide-react"
import { api, ApiError } from "@/lib/api"
import { LocalizedError } from "@/lib/ui-message"
import { base, type ResourceRow } from "@/lib/resources"
import {
  parseAuditResult,
  type AuditResult,
  type AuditVerdict,
} from "@/lib/scan-verdict"

export type ScanResourceType = "skill" | "rule" | "expert"
export type ResourceDetail = Pick<
  ResourceRow,
  | "name"
  | "description"
  | "name_i18n"
  | "description_i18n"
  | "user"
  | "origin"
  | "ownership_type"
  | "revision"
  | "audit_verdict"
  | "audit_safe"
  | "audit_reason"
> & { file_count?: number }
export type ScanInput = {
  resourceType: ScanResourceType
  resourceId: string
  modelId: string
  prompt: string
}

export async function loadScanDetail(
  type: ScanResourceType,
  id: string,
  signal: AbortSignal
) {
  const options = { signal, cache: "no-store" } as const
  const path = base + "/" + type + "s/" + encodeURIComponent(id)
  if (type !== "skill") {
    const resource = await api<ResourceDetail & Pick<ResourceRow, "content" | "prompt">>(
      path,
      options
    )
    return { resource, prompt: type === "expert" ? resource.prompt : resource.content }
  }
  const [resource, manifest] = await Promise.all([
    api<ResourceDetail>(path, options),
    api<{ content: string; revision: number }>(path + "/manifest", options),
  ])
  return resource.revision === manifest.revision
    ? { resource, prompt: manifest.content }
    : null
}

export type ScanOutcome = AuditVerdict | "failed"
export type ScanState = "idle" | "scanning" | ScanOutcome

export const resultViews = {
  safe: {
    icon: ShieldCheckIcon,
    color: "text-success",
    title: "safe",
    badge: "successOutline",
  },
  suspicious: {
    icon: TriangleAlertIcon,
    color: "text-warning",
    title: "suspicious",
    badge: "warningOutline",
  },
  malicious: {
    icon: BanIcon,
    color: "text-destructive",
    title: "malicious",
    badge: "destructive",
  },
  failed: {
    icon: KeyRoundIcon,
    color: "text-muted-foreground",
    title: "failed",
  },
} as const

export async function auditPrompt(
  input: ScanInput,
  signal: AbortSignal,
  language: string
): Promise<AuditResult> {
  const response = await api<{
    verdict?: string
    safe?: boolean
    reason: string | null
  }>(base + "/prompt-audits", {
    method: "POST",
    signal,
    headers: { "Accept-Language": language },
    body: JSON.stringify({
      model_id: input.modelId,
      prompt: input.prompt,
      [input.resourceType + "_id"]: input.resourceId,
    }),
  })
  const result = parseAuditResult(response)
  if (result) return result
  throw new LocalizedError("webUi.requestFailed", "请求失败，请重试")
}

export function auditErrorMessage(error: unknown, fallback: string) {
  return error instanceof ApiError && !error.translation && error.message
    ? error.message
    : fallback
}
