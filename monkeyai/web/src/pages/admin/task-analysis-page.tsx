import { StatisticsTrendCard } from "@/components/statistics-trend-card"
import { SkeletonCard } from "@/components/statistics-skeleton"
import { StatisticsMetricCard } from "@/components/statistics-metric-card"
import { statsColor } from "@/components/statistics-palette"
import { MetricComparison } from "@/components/metric-comparison"
import { useState, type ReactNode } from "react"
import { StatisticsBlock } from "@/components/statistics-block"
import { StatisticsTimeRange } from "@/components/statistics-time-range"
import { useTranslation } from "react-i18next"
import {
  ListChecks,
  ListPlus,
  MessageSquare,
  MessageSquarePlus,
  MessagesSquare,
} from "lucide-react"

import { TaskOverviewCards } from "@/components/task-overview-cards"
import { StatisticsDistributionCard } from "@/components/statistics-distribution-card"
import {
  modelDistribution,
  outcomeDistribution,
} from "@/components/message-distribution"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { Button } from "@/components/ui/button"
import { useStatistics } from "@/hooks/use-statistics"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import type { SessionOverview } from "@/lib/statistics"
import { cn } from "@/lib/utils"

const key = "pages.sessionReporting.taskAnalysis"

function AnalysisCard({
  title,
  children,
}: {
  title: string
  children: ReactNode
}) {
  return (
    <Card
      size="default"
      className="min-w-0 [--card-spacing:1rem]"
      role="region"
      aria-label={title}
    >
      <CardHeader>
        <CardTitle>{title}</CardTitle>
      </CardHeader>
      <CardContent className="min-w-0 flex-1">{children}</CardContent>
    </Card>
  )
}

export function TaskAnalysisPage({
  overviewOnly = false,
}: {
  overviewOnly?: boolean
}) {
  return overviewOnly ? <SessionOverviewCards /> : <SessionBlocks />
}
const sessionPath =
  "/api/admin/v1/statistics/session-reporting/sessions/overview"
function SessionBlocks() {
  const { t } = useTranslation()
  const [days, setDays] = useState(30)
  return (
    <section className="usage-overview flex w-full min-w-0 flex-1 flex-col gap-4 p-4 pt-px">
      <StatisticsTimeRange
        title={t(key + ".title")}
        days={days}
        onChange={setDays}
      />
      <StatisticsBlock<SessionOverview>
        path={sessionPath}
        label={t("analytics.sessions")}
        skeleton={
          <>
            <div className="overview-metrics">
              {[
                t("analytics.allSessions"),
                t("analytics.allMessages"),
                t("pages.realtimeStatus.metrics.newTasks"),
                t("pages.realtimeStatus.metrics.activeTasks"),
                t(key + ".newMessages"),
              ].map((label) => (
                <SkeletonCard key={label} label={label} shape="metric" />
              ))}
            </div>
            <div className="grid gap-4 lg:grid-cols-2">
              <SkeletonCard label={t("analytics.newMessages")} shape="chart" />
              <SkeletonCard label={t("analytics.sessionTrend")} shape="chart" />
            </div>
            <div className="grid gap-4 lg:grid-cols-2">
              {[
                t("analytics.duration"),
                t("analytics.perSession"),
                t(key + ".modelMessageDistribution"),
                t(key + ".conversationResults"),
              ].map((label, i) => (
                <SkeletonCard
                  key={label}
                  label={label}
                  shape={i < 2 ? "metric" : "distribution"}
                />
              ))}
            </div>
          </>
        }
      >
        {(data) => (
          <>
            <TaskAnalysisContent days={days} overview={data} />
            <MessageAnalysis overview={data} />
          </>
        )}
      </StatisticsBlock>
    </section>
  )
}
function SessionOverviewCards() {
  const { t } = useTranslation()
  const request = useStatistics<SessionOverview>(sessionPath, 0, {
    retryAction: false,
  })
  if (request.loading || request.data)
    return (
      <section className="flex min-w-0 flex-col gap-4">
        <TaskOverviewCards
          overview={request.data}
          loading={request.loading}
          modelUsage={null}
          overviewOnly
        />
      </section>
    )
  if (!request.data)
    return (
      <section
        className={cn(
          "flex flex-col items-center justify-center gap-3 text-center",
          "min-h-20"
        )}
        role="alert"
      >
        <p className="text-sm text-muted-foreground">
          {t(`${key}.loadFailed`)}
        </p>
        <Button variant="outline" onClick={request.reload}>
          {t("statistics.retry")}
        </Button>
      </section>
    )
  return null
}

function TaskAnalysisContent({
  overview,
  days,
}: {
  overview: Omit<SessionOverview, "last_24h">
  days: number
}) {
  const { t } = useTranslation()
  const hourly = days === 1
  const periodLabel = hourly
    ? t("analytics.lastDay")
    : t(key + ".period", { count: days })
  const prior = overview.previous_activity?.[days]
  const points = hourly ? overview.hours : overview.days.slice(-days)
  const trends = [
    {
      field: "messages",
      icon: MessageSquarePlus,
      total: points.reduce((n, r) => n + r.messages, 0),
      label: t(key + ".newMessages"),
      color: statsColor.volume,
    },
    {
      field: "new_sessions",
      icon: ListPlus,
      total: points.reduce((n, r) => n + r.new_sessions, 0),
      label: t("pages.realtimeStatus.metrics.newTasks"),
      color: statsColor.new,
    },
    {
      field: "active_sessions",
      icon: ListChecks,
      total: hourly
        ? overview.active_sessions_24h
        : overview.active_by_range[days],
      label: t("pages.realtimeStatus.metrics.activeTasks"),
      color: statsColor.active,
    },
  ] as const
  const charts = [
    {
      title: t("analytics.newMessages"),
      series: [trends[0]],
    },
    {
      title: t("analytics.sessionTrend"),
      series: trends.slice(1),
    },
  ]
  return (
    <>
      <div
        className="overview-metrics"
        role="region"
        aria-label={t("analytics.sessionMetrics", { period: periodLabel })}
      >
        <StatisticsMetricCard
          icon={MessagesSquare}
          label={t("analytics.allSessions")}
          value={overview.total_sessions}
        />
        <StatisticsMetricCard
          icon={MessageSquare}
          label={t("analytics.allMessages")}
          value={overview.total_messages}
        />
        {[trends[1], trends[2], trends[0]].map(
          ({ field, icon, label, total }) => (
            <StatisticsMetricCard
              key={field}
              icon={icon}
              label={label}
              value={total}
              comparison={
                <MetricComparison value={total} prior={prior?.[field]} />
              }
            />
          )
        )}
      </div>
      <div className="grid min-w-0 gap-4 lg:grid-cols-2">
        {charts.map(({ title, series }) => (
          <StatisticsTrendCard
            key={title}
            role="region"
            title={title}
            periodLabel={periodLabel}
            points={points}
            series={series.map(({ field, label, color }) => ({
              key: field,
              label,
              color,
            }))}
          />
        ))}
      </div>
    </>
  )
}
function MessageAnalysis({
  overview,
}: {
  overview: Pick<SessionOverview, "last_24h">
}) {
  const { t, i18n } = useTranslation()
  const locale = i18n.resolvedLanguage ?? i18n.language
  const last24hMessageCounts = overview.last_24h.messages_per_session
  const last24hSummary = overview.last_24h.duration_seconds
  const number = new Intl.NumberFormat(locale)
  const messageCount = new Intl.NumberFormat(locale, {
    maximumFractionDigits: 1,
  })
  const duration = (seconds: number) => {
    const rounded = Math.round(seconds)
    const minutes = Math.floor(rounded / 60)
    const rest = rounded % 60
    return minutes
      ? rest
        ? t(`${key}.minutesSeconds`, { minutes, seconds: rest })
        : t(`${key}.minutes`, { count: minutes })
      : t(`${key}.seconds`, { count: rest })
  }
  const metrics = [
    {
      name: "average",
      value:
        last24hSummary.average == null ? "—" : duration(last24hSummary.average),
    },
    {
      name: "p10",
      value: last24hSummary.p10 == null ? "—" : duration(last24hSummary.p10),
    },
    {
      name: "p90",
      value: last24hSummary.p90 == null ? "—" : duration(last24hSummary.p90),
    },
  ]

  const messageMetrics = [
    {
      name: "averageMessages",
      value:
        last24hMessageCounts.average == null
          ? "—"
          : messageCount.format(last24hMessageCounts.average),
    },
    {
      name: "p10Messages",
      value:
        last24hMessageCounts.p10 == null
          ? "—"
          : number.format(last24hMessageCounts.p10),
    },
    {
      name: "p90Messages",
      value:
        last24hMessageCounts.p90 == null
          ? "—"
          : number.format(last24hMessageCounts.p90),
    },
  ]

  return (
    <>
      <header className="flex items-baseline gap-2">
        <h2 className="text-base font-semibold">
          {t("analytics.messageStats")}
        </h2>
        <span className="text-xs text-muted-foreground">
          {t("analytics.lastDay")}
        </span>
      </header>
      <div className="grid min-w-0 gap-4 lg:grid-cols-2">
        {[metrics, messageMetrics].map((group, index) => (
          <AnalysisCard
            key={index}
            title={
              index === 0 ? t("analytics.duration") : t("analytics.perSession")
            }
          >
            <dl className="grid grid-cols-3 gap-2">
              {group.map((m) => (
                <div key={m.name} className="min-w-0">
                  <dt className="text-xs text-muted-foreground">
                    {t(key + "." + m.name)}
                  </dt>
                  <dd className="mt-2">
                    <Tooltip>
                      <TooltipTrigger
                        render={
                          <span
                            tabIndex={0}
                            className="rounded text-base font-medium tabular-nums"
                          />
                        }
                      >
                        {m.value}
                      </TooltipTrigger>
                      <TooltipContent className="max-w-[min(20rem,calc(100vw-2rem))]">
                        {t(key + ".hints." + m.name)}
                      </TooltipContent>
                    </Tooltip>
                  </dd>
                </div>
              ))}
            </dl>
          </AnalysisCard>
        ))}
      </div>
      <div className="grid min-w-0 gap-4 lg:grid-cols-2">
        <StatisticsDistributionCard
          {...modelDistribution(t, locale, 1, {
            from: overview.last_24h.from,
            until: overview.last_24h.until,
            total_messages: overview.last_24h.messages,
            models: overview.last_24h.models,
          })}
        />
        <StatisticsDistributionCard
          {...outcomeDistribution(t, locale, overview.last_24h)}
        />
      </div>
    </>
  )
}
