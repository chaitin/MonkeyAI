import { api } from "./api.ts"
const base = "/api/admin/v1/system-images"
export type SystemImage = {
  id: string
  display_name: string
  added_at: string
  status: "pending" | "importing" | "ready" | "failed"
  upstream: string | null
  reference: string | null
  architectures: string[]
  schema_version?: number
  compatibility?: Record<string, { gvisor: string; firecracker: string }>
  is_default: boolean
  progress: {
    stage: string
    completed_bytes: number
    total_bytes: number | null
  }
  error: { code: string; message: string } | null
}
export type ImageHost = {
  architecture: string
  status: string
  online: boolean
  enabled: boolean
  report: { prerequisites_met?: boolean; driver?: string; supported_schema_versions?: number[]; init_digest?: string }
}

export function imageHostIssue(image: SystemImage, hosts?: ImageHost[]) {
  if (!image.reference || !image.architectures?.length) return "unresolved"
  if (!hosts) return "hostsUnknown"
  const active = hosts.filter((h) => h.status === "active")
  if (!active.length) return "noHosts"
  const matching = active.filter((h) => image.architectures.includes(h.architecture))
  if (!matching.length) return "noMatchingArch"
  const online = matching.filter((h) => h.online)
  if (!online.length) return "hostsOffline"
  const enabled = online.filter((h) => h.enabled)
  if (!enabled.length) return "schedulingOff"
  const ready = enabled.filter((h) => h.report?.prerequisites_met)
  if (ready.length) {
    const version = image.schema_version ?? 1
    const capable = ready.filter((h) => (h.report.supported_schema_versions ?? [1]).includes(version))
    if (!capable.length) return "upgradeEngine"
    if (version === 1) return null
    if (version !== 2) return "notVerified"
    const available = capable.filter((h) => h.report.driver === "firecracker" || /^[a-f0-9]{64}$/.test(h.report.init_digest ?? ""))
    if (!available.length) return "checksFailed"
    const checks = available.map((h) => image.compatibility?.[h.architecture]?.[
      h.report.driver === "firecracker" ? "firecracker" : "gvisor"
    ])
    if (checks.includes("supported")) return null
    if (checks.some((c) => !c || c === "unknown")) return "notVerified"
    return checks.every((c) => c === checks[0]) ? checks[0] : "incompatible"
  }
  return enabled.every((h) => h.report?.prerequisites_met === false)
    ? "checksFailed"
    : "hostsUnknown"
}

export const systemImages = {
  async list(signal?: AbortSignal) {
    return (await api<{ items: SystemImage[] }>(base, { signal })).items
  },
  pull(display_name: string, upstream: string, key: string) {
    return api<SystemImage>(base + "/pull", {
      method: "POST",
      headers: { "Idempotency-Key": key },
      body: JSON.stringify({ display_name, upstream }),
    })
  },
  rename(id: string, display_name: string) {
    return api<SystemImage>(base + "/" + id, {
      method: "PATCH",
      body: JSON.stringify({ display_name }),
    })
  },
  remove(id: string) {
    return api<void>(base + "/" + id, { method: "DELETE" })
  },
  upload(
    displayName: string,
    file: File,
    key: string,
    progress: (value: number | null) => void
  ) {
    return new Promise<SystemImage>((resolve, reject) => {
      const xhr = new XMLHttpRequest()
      xhr.open("POST", base + "/upload")
      xhr.withCredentials = true
      xhr.setRequestHeader("Idempotency-Key", key)
      xhr.responseType = "json"
      xhr.upload.onprogress = (e) =>
        progress(
          e.lengthComputable && e.total > 0
            ? Math.floor((100 * e.loaded) / e.total)
            : null
        )
      xhr.onerror = () => reject(new Error("Network error"))
      xhr.onload = () => {
        if (xhr.status === 202 && xhr.response?.id) resolve(xhr.response)
        else
          reject(new Error(xhr.response?.error?.message || String(xhr.status)))
      }
      const form = new FormData()
      form.append("display_name", displayName)
      form.append("file", file)
      xhr.send(form)
    })
  },
}
