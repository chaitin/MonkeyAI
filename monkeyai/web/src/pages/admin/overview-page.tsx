import { StatisticsTrendCard } from "@/components/statistics-trend-card"
import { statsColor } from "@/components/statistics-palette"
import { StatisticsMetricCard } from "@/components/statistics-metric-card"
import {
  Activity,
  ListChecks,
  MessageSquare,
  UserRoundCheck,
  UsersRound,
} from "lucide-react"
import { useState } from "react"
import { useTranslation } from "react-i18next"
import { StatisticsTimeRange } from "@/components/statistics-time-range"
import { MetricComparison } from "@/components/metric-comparison"
import { TableLoadError } from "@/components/table-load-error"
import { useStatistics } from "@/hooks/use-statistics"
import { CONSOLE_ROUTES } from "@/lib/routes"
import type {
  MemberOverview,
  SessionOverview,
  ModelOverview,
} from "@/lib/statistics"

type Point = { date: string; [key: string]: string | number }
function tokenAxes(rows: Point[]) {
  let inputPeak = 0
  let outputPeak = 0
  for (const row of rows) {
    const input = Number(row.input_tokens),
      output = Number(row.output_tokens)
    inputPeak = Math.max(inputPeak, input)
    outputPeak = Math.max(outputPeak, output)
  }
  // Keep smaller output trends readable without stretching both peaks to full height.
  const limit = outputPeak > 0 ? inputPeak / outputPeak / 3 : 1
  const factor = [50, 20, 10, 5, 2].find((n) => n <= limit) ?? 1
  if (factor === 1) return undefined
  const step = Math.max(1, Math.max(inputPeak / factor, outputPeak) / 4)
  const base = 10 ** Math.floor(Math.log10(step))
  const rightStep = Math.ceil(step / base) * base
  return { key: "output_tokens", factor, max: 4 * rightStep * factor }
}

export function OverviewPage() {
  const { t } = useTranslation()
  const [days, setDays] = useState(30)
  return (
    <section className="usage-overview flex w-full min-w-0 flex-col gap-4 p-4 pt-px lg:grid lg:grow lg:grid-cols-1 lg:grid-rows-[auto_auto_1fr_1fr] lg:[&_[data-slot=card-content]]:grow lg:[&_[data-slot=chart]]:grow">
      <StatisticsTimeRange
        title={t("pages.overview.title")}
        days={days}
        onChange={setDays}
      />
      <OverviewData days={days} />
    </section>
  )
}

function OverviewData({ days }: { days: number }) {
  const { t } = useTranslation()
  const { data, error, reload } = useStatistics<{
    models: Pick<ModelOverview, "days" | "hours" | "previous_usage">
    members: Pick<
      MemberOverview,
      "days" | "selected_active" | "previous_activity" | "total_members"
    >
    sessions: Pick<
      SessionOverview,
      | "days"
      | "hours"
      | "previous_activity"
      | "active_sessions_24h"
      | "active_by_range"
    >
  }>("/api/admin/v1/statistics/overview?days=" + days)
  if (error) return <TableLoadError error={error} onRetry={reload} />
  const m = days === 1 ? data?.models.hours : data?.models.days.slice(-days)
  const u = days === 1 ? data?.members.days : data?.members.days.slice(-days)
  const s = days === 1 ? data?.sessions.hours : data?.sessions.days.slice(-days)
  const sum = (rows: Point[] | undefined, key: string) =>
    rows?.reduce((n, r) => n + Number(r[key]), 0)
  const prior = data?.models.previous_usage?.[days]
  const priorSession = data?.sessions.previous_activity?.[days]
  const calls = sum(m, "model_calls")
  const activeSessions =
    days === 1
      ? data?.sessions.active_sessions_24h
      : data?.sessions.active_by_range?.[days]
  const periodLabel =
    days === 1
      ? t("analytics.lastDay")
      : t("pages.sessionReporting.taskAnalysis.period", { count: days })
  const trendProps = {
    role: "region",
    periodLabel,
    loading: !data,
  } as const
  return (
    <>
      <div className="overview-metrics">
        {(
          [
            [
              "activeUsers",
              UserRoundCheck,
              data?.members.selected_active,
              data?.members.previous_activity?.active_members,
            ],
            [
              "activeTasks",
              ListChecks,
              activeSessions,
              priorSession?.active_sessions,
            ],
            [
              "conversations",
              MessageSquare,
              sum(s, "messages"),
              priorSession?.messages,
            ],
            ["modelCalls", Activity, calls, prior?.model_calls],
          ] as const
        ).map(([label, icon, value, previous]) => (
          <StatisticsMetricCard
            key={label}
            icon={icon}
            label={t("pages.realtimeStatus.metrics." + label)}
            loading={!data}
            value={value ?? "—"}
            comparison={
              typeof value === "number" && (
                <MetricComparison value={value} prior={previous} />
              )
            }
          />
        ))}
        <StatisticsMetricCard
          icon={UsersRound}
          label={t("pages.sessionReporting.memberAnalysis.totalMembers")}
          loading={!data}
          value={data?.members.total_members ?? "—"}
        />
      </div>
      <StatisticsTrendCard
        {...trendProps}
        title={t("analytics.usage")}
        to={CONSOLE_ROUTES.realtimeStatus}
        points={m}
        rightAxis={m && tokenAxes(m)}
        series={[
          {
            key: "input_tokens",
            label: t("pages.realtimeStatus.metrics.inputTokens"),
            color: statsColor.input,
            value: sum(m, "input_tokens"),
          },
          {
            key: "output_tokens",
            label: t("pages.realtimeStatus.metrics.outputTokens"),
            color: statsColor.output,
            value: sum(m, "output_tokens"),
          },
        ]}
      />
      <div className="grid min-w-0 items-stretch gap-4 lg:grid-cols-2">
        <StatisticsTrendCard
          {...trendProps}
          title={t("analytics.sessions")}
          to={CONSOLE_ROUTES.taskAnalysis}
          points={s}
          series={[
            {
              key: "active_sessions",
              label: t("pages.realtimeStatus.metrics.activeTasks"),
              color: statsColor.active,
              value: activeSessions,
            },
            {
              key: "new_sessions",
              label: t("pages.realtimeStatus.metrics.newTasks"),
              color: statsColor.new,
              value: sum(s, "new_sessions"),
            },
          ]}
        />
        <StatisticsTrendCard
          {...trendProps}
          title={t("analytics.members")}
          to={CONSOLE_ROUTES.memberAnalysis}
          points={u}
          series={[
            {
              key: "active_members",
              label: t("pages.realtimeStatus.metrics.activeUsers"),
              color: statsColor.active,
              value: data?.members.selected_active,
            },
            {
              key: "new_members",
              label: t("pages.realtimeStatus.metrics.newUsers"),
              color: statsColor.new,
              value: sum(u, "new_members"),
            },
          ]}
        />
      </div>
    </>
  )
}
