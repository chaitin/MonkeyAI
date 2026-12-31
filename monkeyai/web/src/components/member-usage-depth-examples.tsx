import { StatisticsTrendCard } from "@/components/statistics-trend-card"
import { StatSkeleton } from "@/components/statistics-skeleton"
import { statsColor } from "@/components/statistics-palette"
import type { MouseEvent } from "react"
import { cn } from "@/lib/utils"
import { useSearchParams } from "react-router-dom"
import { useTranslation } from "react-i18next"
import type { MemberMessageDepth, MemberOverview } from "@/lib/statistics"
import { CONSOLE_ROUTES } from "@/lib/routes"
import { UserAvatar } from "@/components/user-avatar"
import { StatisticsRanking } from "@/components/statistics-ranking"

import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"

type DepthProps = {
  data?: MemberMessageDepth
  loading: boolean
  period: string
}
export function MemberActivityChart({
  rows,
  period,
  loading,
}: {
  rows: MemberOverview["days"]
  period: string
  loading: boolean
}) {
  const { t } = useTranslation()
  return (
    <StatisticsTrendCard
      title={t("analytics.memberTrend")}
      periodLabel={period}
      loading={loading}
      points={rows}
      series={[
        {
          key: "new_members",
          label: t("pages.realtimeStatus.metrics.newUsers"),
          color: statsColor.new,
        },
        {
          key: "active_members",
          label: t("pages.realtimeStatus.metrics.activeUsers"),
          color: statsColor.active,
        },
      ]}
    />
  )
}
export function MemberUsageDepthChart({ data, loading, period }: DepthProps) {
  const { t, i18n } = useTranslation()
  const number = new Intl.NumberFormat(i18n.language)
  const messages = (count: number) =>
    t("analytics.messages", { amount: number.format(count) })
  const values = data?.percentiles ?? []
  const rows = [25, 50, 75, 90, 99]
    .filter((rank) => rank < values.length)
    .map((rank) => ({ rank: "P" + rank, count: values[rank] }))
  const maxCount = Math.max(0, ...rows.map((row) => row.count))
  const markers = [
    { rank: 50, label: t("analytics.median") },
    { rank: 90, label: t("analytics.p90") },
  ] as const
  return (
    <Card
      size="default"
      role="figure"
      aria-label={t("analytics.depth")}
      className="min-w-0 [--card-spacing:1rem]"
    >
      <CardHeader className="flex items-center justify-between gap-2">
        <CardTitle title={t("analytics.depthHint")}>
          {t("analytics.depth")}
        </CardTitle>
        <span className="text-xs text-muted-foreground">{period}</span>
      </CardHeader>
      <CardContent className="min-w-0 flex-1 gap-4" aria-busy={loading}>
        {loading ? (
          <StatSkeleton shape="chart" />
        ) : !rows.length ? (
          <p
            role="status"
            className="grid h-44 place-items-center text-sm text-muted-foreground"
          >
            {t("statistics.empty")}
          </p>
        ) : (
          <>
            <dl className="grid grid-cols-2 gap-3">
              {markers.map(({ rank, label }) => (
                <div key={rank}>
                  <dt className="text-xs text-muted-foreground">
                    {label}（P{rank}）
                  </dt>
                  <dd className="stat-value mt-1 tabular-nums [overflow-wrap:anywhere]">
                    {messages(values[rank])}
                  </dd>
                </div>
              ))}
            </dl>
            <ul
              aria-label={t("analytics.percentiles")}
              className="grid auto-rows-[minmax(1.5rem,auto)] grid-cols-[4ch_minmax(0,1fr)_minmax(8ch,max-content)] items-center gap-x-3 gap-y-1 text-xs tabular-nums"
            >
              {rows.map(({ rank, count }) => {
                const emphasized = rank === "P50" || rank === "P90"
                const label = messages(count)
                return (
                  <li
                    key={rank}
                    title={rank + " · " + label}
                    className="contents"
                  >
                    <span
                      className={
                        emphasized ? "font-semibold" : "text-muted-foreground"
                      }
                    >
                      {rank}
                    </span>
                    <span
                      aria-hidden="true"
                      className="h-2 overflow-hidden rounded-full bg-muted"
                    >
                      <span
                        className={cn(
                          "block h-full rounded-full bg-[var(--chart-2)]",
                          !emphasized && "opacity-50"
                        )}
                        style={{
                          width:
                            (maxCount ? (100 * count) / maxCount : 0) + "%",
                        }}
                      />
                    </span>
                    <span
                      className={cn("text-end", emphasized && "font-semibold")}
                    >
                      {label}
                    </span>
                  </li>
                )
              })}
            </ul>
          </>
        )}
      </CardContent>
    </Card>
  )
}

const rankingLimit = 15

export function MemberMessageRanking({
  data,
  period,
  loading,
  error,
}: DepthProps & { error?: string }) {
  const [params] = useSearchParams()
  const { t, i18n } = useTranslation()
  const members = data?.top_members ?? []
  const number = new Intl.NumberFormat(i18n.language)
  const link = (id: string) => {
    const search = new URLSearchParams(params)
    search.set("user_id", id)
    return {
      pathname: CONSOLE_ROUTES.memberAnalysis,
      search: search.toString(),
      hash: "#member-details",
    }
  }
  const scroll = (event: MouseEvent<HTMLAnchorElement>) => {
    if (!event.metaKey && !event.ctrlKey && !event.shiftKey && !event.altKey)
      document
        .getElementById("member-details")
        ?.scrollIntoView({ block: "start" })
  }
  return (
    <StatisticsRanking
      title={t("analytics.memberRanking")}
      subtitle={period + " · TOP " + rankingLimit}
      limit={rankingLimit}
      emptyLabel={t("analytics.noMessages")}
      status={
        loading ? (
          <StatSkeleton shape="rows" />
        ) : error ? (
          <p
            role="alert"
            className="py-10 text-center text-sm text-muted-foreground"
          >
            {t("pages.sessionReporting.memberAnalysis.loadFailed")}
          </p>
        ) : null
      }
      items={members.map((m) => {
        const value = t("analytics.messages", {
          amount: number.format(m.messages),
        })
        return {
          id: m.id,
          avatar: <UserAvatar src={m.avatar_url} />,
          name: m.name || m.email,
          value,
          fullValue: value,
          to: link(m.id),
          onClick: scroll,
        }
      })}
    />
  )
}
