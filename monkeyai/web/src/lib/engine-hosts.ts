import { api, ApiError } from "./api.ts"

export type HostResourceStep = {
  id: string
  state: "pending" | "running" | "done" | "cached" | "failed"
  resource?: string
  detail?: string
  duration_ms?: number
  bytes?: number
  total?: number
  error?: string
}

export type HostResources = {
  state: "legacy" | "missing" | "preparing" | "ready" | "failed"
  mode?: "online" | "offline"
  package?: string
  downloads?: {
    component: "engine" | "runtime"
    arch?: "amd64" | "arm64"
    version: string
    name: string
    size?: number
    sha256: string
    url: string
  }[]
  missing?: string[]
  steps?: HostResourceStep[]
  step?: string
  bytes?: number
  total?: number
  error?: string
}

const resourcePath = "/api/admin/v1/host-resources"

export async function loadHostResources(
  signal?: AbortSignal
): Promise<HostResources> {
  try {
    return await api<HostResources>(resourcePath, { signal })
  } catch (err) {
    if (err instanceof ApiError && err.status === 404)
      return { state: "legacy" }
    throw err
  }
}

export function prepareHostResources(signal?: AbortSignal) {
  return api<HostResources>(resourcePath + "/prepare", {
    method: "POST",
    signal,
  })
}

export function hostImportCommand(resources: HostResources) {
  const command = "sudo ./install.sh --action prepare-host-resources"
  if (resources.mode !== "offline") return ""
  return resources.package ? command : command + " --resource-package ."
}

export async function loadEngineHosts<T>(path: string, init?: RequestInit) {
  const items: T[] = []
  for (let page = 1; ; page++) {
    const query = new URLSearchParams({ page: String(page), page_size: "100" })
    const result = await api<{ items: T[]; total: number }>(
      path + "?" + query,
      init
    )
    items.push(...result.items)
    if (items.length >= result.total || result.items.length === 0) {
      return { items, total: items.length }
    }
  }
}
