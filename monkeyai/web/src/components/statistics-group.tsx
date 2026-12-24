import { useContext, useEffect, useState } from "react"
import { StatisticsGroup } from "@/hooks/use-statistics-group"
import { ContentSkeleton } from "@/components/content-skeleton"
import { Skeleton } from "@/components/ui/skeleton"
import { api } from "@/lib/api"
import { useTranslation } from "react-i18next"
import { useBranding } from "@/hooks/use-branding"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"

export function StatisticsGroupSelect() {
  const { t } = useTranslation()
  const { branding } = useBranding()
  const filter = useContext(StatisticsGroup)
  const enabled = filter !== null
  const [groups, setGroups] = useState<{ id: string; name: string }[]>()
  const [error, setError] = useState(false)
  const [retry, setRetry] = useState(0)
  useEffect(() => {
    if (!enabled) return
    const c = new AbortController()
    api<{ items: { id: string; name: string }[] }>(
      "/api/admin/v1/statistics/groups",
      { signal: c.signal, cache: "no-store" }
    )
      .then((r) => {
        if (!c.signal.aborted) setGroups(r.items)
      })
      .catch(() => {
        if (!c.signal.aborted) setError(true)
      })
    return () => c.abort()
  }, [retry, enabled])
  if (!filter) return null
  const { value, onChange } = filter
  const items = [
    { value: "all", label: branding.workspace_name },
    ...(groups ?? []).map((g) => ({ value: g.id, label: g.name })),
  ]
  return (
    <div className="flex min-w-0 items-center gap-2">
      {error && (
        <button
          type="button"
          className="text-xs text-muted-foreground"
          onClick={() => {
            setError(false)
            setRetry((n) => n + 1)
          }}
        >
          {t("statistics.retry")}
        </button>
      )}
      <Select
        items={items}
        value={value || "all"}
        onValueChange={(v) => {
          if (v) onChange(v === "all" ? "" : v)
        }}
      >
        <SelectTrigger
          aria-label={t("analytics.group")}
          size="sm"
          className="max-w-40"
        >
          <SelectValue>
            {items.find((i) => i.value === (value || "all"))?.label ??
              (groups || error ? (
                t("analytics.groupUnavailable")
              ) : (
                <Skeleton
                  role="status"
                  aria-label={t("analytics.loadingGroups")}
                  className="h-3 w-20 motion-reduce:animate-none"
                />
              ))}
          </SelectValue>
        </SelectTrigger>
        <SelectContent align="start" alignItemWithTrigger={false}>
          {items.map((i) => (
            <SelectItem key={i.value} value={i.value}>
              {i.label}
            </SelectItem>
          ))}
          {!groups && !error ? (
            <ContentSkeleton
              layout="text"
              count={1}
              label={t("analytics.loadingGroups")}
              className="px-2 py-1.5"
            />
          ) : !groups?.length && (
            <div
              role="status"
              className="px-2 py-1.5 text-xs text-muted-foreground"
            >
              {t(error ? "analytics.groupsFailed" : "analytics.noGroups")}
            </div>
          )}
        </SelectContent>
      </Select>
    </div>
  )
}
