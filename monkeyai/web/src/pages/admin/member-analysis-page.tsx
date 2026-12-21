import { StatSkeleton } from "@/components/statistics-skeleton"
import { statsColor } from "@/components/statistics-palette"
import { StatisticsMetricCard } from "@/components/statistics-metric-card"
import { useEffect, useId, useMemo, useState, type ReactNode } from "react"
import { MetricComparison } from "@/components/metric-comparison"
import { Link, useSearchParams } from "react-router-dom"
import { useTranslation } from "react-i18next"
import {
  Coins,
  ListChecks,
  MessageSquare,
  UserRoundCheck,
  UserRoundPlus,
  UsersRound,
  type LucideIcon,
} from "lucide-react"

import { MemberActivityHeatmap } from "@/components/member-activity-heatmap"
import { StatisticsTimeRange } from "@/components/statistics-time-range"
import {
  MemberActivityChart,
  MemberUsageDepthChart,
  MemberMessageRanking,
} from "@/components/member-usage-depth-examples"
import {
  StatisticsTrendCard,
  TokenTrendCards,
} from "@/components/statistics-trend-card"
import { StatisticsPeriodComparison } from "@/components/statistics-period-comparison"
import { UserSearch } from "@/components/user-search"
import { UserAvatar } from "@/components/user-avatar"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { BlockStatus } from "@/components/statistics-block"
import { useStatistics } from "@/hooks/use-statistics"
import type { MemberAnalysis, MemberOverview } from "@/lib/statistics"
import { CONSOLE_ROUTES } from "@/lib/routes"
import { formatLastActivity, TABLE_DATE_TIME_OPTIONS } from "@/lib/date-time"
import { credits } from "@/lib/billing"
import { cn } from "@/lib/utils"

const key = "pages.sessionReporting.memberAnalysis"
const detailMetrics = [
  ["tasks", ListChecks, CONSOLE_ROUTES.taskHistory],
  ["conversations", MessageSquare, CONSOLE_ROUTES.conversationHistory],
  ["credits", Coins, CONSOLE_ROUTES.billingDetails],
] as const

function MemberPicker({
  userID,
  id,
  onSelect,
}: {
  userID: string | null
  id: string
  onSelect: (id: string | null) => void
}) {
  const { t } = useTranslation()
  const [query, setQuery] = useState("")
  return (
    <UserSearch
      id={id}
      managed
      userID={userID ?? ""}
      query={query}
      placeholder={t(`${key}.selectMember`)}
      searchPlaceholder={t(`${key}.searchMembers`)}
      searchInPopup
      selectionOnly
      onChange={({ userID, query }) => {
        setQuery(query)
        onSelect(userID || null)
      }}
    />
  )
}

function OverviewMetric({
  icon,
  title,
  value,
  note,
  comparison,
  qualifier,
  loading,
  textClassName,
  to,
}: {
  icon: LucideIcon
  title: string
  value: string
  note: string
  comparison?: ReactNode
  qualifier?: string
  loading: boolean
  textClassName?: string
  to?: string
}) {
  return (
    <StatisticsMetricCard
      icon={icon}
      label={title}
      accessibleLabel={qualifier ? title + " · " + qualifier : title}
      value={value}
      period={qualifier}
      hint={value + " · " + note}
      valueClassName={textClassName}
      to={to}
      loading={loading}
      comparison={comparison}
    />
  )
}

function MemberUsageDetails({
  userID,
  days,
}: {
  userID: string
  days: number
}) {
  const { t, i18n } = useTranslation()
  const [now, setNow] = useState(() => Date.now())
  const locale = i18n.resolvedLanguage ?? i18n.language
  const relativeFormatter = useMemo(
    () => new Intl.RelativeTimeFormat(locale, { numeric: "auto" }),
    [locale]
  )
  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 60_000)
    return () => window.clearInterval(timer)
  }, [])
  const request = useStatistics<MemberAnalysis>(
    `/api/admin/v1/statistics/session-reporting/members/${encodeURIComponent(userID)}?token_days=${days}`
  )
  const number = new Intl.NumberFormat(i18n.language)
  const dateTime = new Intl.DateTimeFormat(i18n.language, {
    ...TABLE_DATE_TIME_OPTIONS,
    timeZone: "Asia/Shanghai",
  })
  if (request.loading)
    return <StatSkeleton shape="rows" label={t("statistics.loading")} />
  if (!request.data)
    return (
      <div className="flex min-h-96 flex-col items-center justify-center gap-3">
        <p role="alert" className="text-sm text-muted-foreground">
          {request.error ?? t(`${key}.loadFailed`)}
        </p>
        <Button type="button" variant="outline" onClick={request.reload}>
          {t("statistics.retry")}
        </Button>
      </div>
    )
  const {
    member,
    summary,
    created_resources: createdResources,
    token_usage: tokenUsage,
    recent_tasks: recent,
    activity,
    token_trend: tokenTrend = days === 1 ? [] : tokenUsage?.days.slice(-days) ?? [],
  } = request.data
  return (
    <div className="flex min-w-0 flex-col gap-4">
      <div className="flex min-w-0 items-center gap-3 rounded-lg border p-4">
        <UserAvatar
          src={member.avatar_url}
          className="size-10 data-[size=sm]:size-10"
        />
        <div className="min-w-0">
          <p className="truncate text-base font-medium">{member.name}</p>
          <p className="truncate text-sm text-muted-foreground">
            {member.email}
          </p>
        </div>
        {member.groups.length > 0 && (
          <div className="ms-auto flex min-w-0 flex-wrap justify-end gap-1">
            {member.groups.map((group) => (
              <Badge
                key={group.id}
                variant="outline"
                className="max-w-40 truncate"
                title={group.name}
              >
                {group.name}
              </Badge>
            ))}
          </div>
        )}
      </div>
      <div className="grid gap-4 sm:grid-cols-3">
        {detailMetrics.map(([metric, icon, route]) => (
          <OverviewMetric
            key={metric}
            icon={icon}
            title={t(`${key}.metrics.${metric}`)}
            qualifier={t(`${key}.summaryPeriod`)}
            note={t(`${key}.metrics.${metric}`)}
            value={
              metric === "credits"
                ? credits(summary.credits, i18n.language, 0, "floor")
                : number.format(summary[metric])
            }
            to={`${route}?${new URLSearchParams({ user_id: member.id })}`}
            textClassName={metric === "credits" ? "text-foreground" : undefined}
            loading={false}
          />
        ))}
      </div>
      <Card
        size="default"
        className="min-w-0 [--card-spacing:1rem]"
        role="region"
        aria-label={t(`${key}.createdResources`)}
      >
        <CardHeader>
          <CardTitle>{t(`${key}.createdResources`)}</CardTitle>
        </CardHeader>
        <CardContent className="min-w-0 overflow-x-auto px-0">
          <div className="grid min-w-[480px] grid-cols-6 divide-x divide-border/60 rtl:divide-x-reverse">
            {(
              [
                "models",
                "knowledge_bases",
                "skills",
                "experts",
                "connectors",
                "rules",
              ] as const
            ).map((resource) => (
              <div
                key={resource}
                role="group"
                aria-label={t(
                  `${key}.resourceKinds.${resource === "knowledge_bases" ? "knowledgeBases" : resource}`
                )}
                className="min-w-0 space-y-2 px-4 text-start"
              >
                <p className="text-xs text-muted-foreground">
                  {t(
                    `${key}.resourceKinds.${resource === "knowledge_bases" ? "knowledgeBases" : resource}`
                  )}
                </p>
                <p
                  className="stat-value break-words tabular-nums"
                  title={number.format(createdResources[resource])}
                >
                  {number.format(createdResources[resource])}
                </p>
              </div>
            ))}
          </div>
        </CardContent>
      </Card>
      <div className="grid min-w-0 gap-4 lg:grid-cols-2">
        <TokenTrendCards
          days={tokenTrend}
          periodLabel={
            days === 1
              ? t("analytics.lastDay")
              : t("pages.sessionReporting.taskAnalysis.period", { count: days })
          }
          showTotal
        />
      </div>
      <MemberActivityHeatmap
        userID={member.id}
        days={activity.days}
        until={new Date(`${activity.until}T12:00:00`)}
      />
      {summary.tasks === 0 &&
        summary.conversations === 0 &&
        Number(summary.credits) === 0 &&
        !(tokenUsage?.days.slice(-30) ?? tokenTrend).some(
          (day) => day.input_tokens || day.output_tokens
        ) && (
          <div className="flex min-h-60 flex-col items-center justify-center gap-2 text-center">
            <p className="font-medium">{t(`${key}.noUsage`)}</p>
            <p className="text-sm text-muted-foreground">
              {t(`${key}.noUsageHint`)}
            </p>
          </div>
        )}
      <section
        className="min-w-0 overflow-hidden rounded-lg border"
        aria-label={t(`${key}.recentTasks`)}
      >
        <div className="flex items-center justify-between gap-3 px-4 py-3">
          <h3 className="text-base font-medium">{t(`${key}.recentTasks`)}</h3>
          <Button
            variant="ghost"
            size="xs"
            render={
              <Link
                to={`${CONSOLE_ROUTES.taskHistory}?${new URLSearchParams({ user_id: member.id })}`}
              />
            }
          >
            {t(`${key}.showMore`)}
          </Button>
        </div>
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="ps-4">{t(`${key}.taskName`)}</TableHead>
              <TableHead>
                {t("pages.taskHistory.columns.conversationCount")}
              </TableHead>
              <TableHead>{t(`${key}.createdAt`)}</TableHead>
              <TableHead className="pe-4">{t(`${key}.lastActiveAt`)}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {recent.length ? (
              recent.map((task) => (
                <TableRow key={task.id}>
                  <TableCell className="ps-4 font-medium">
                    <Link
                      to={`${CONSOLE_ROUTES.conversationHistory}?${new URLSearchParams({ user_id: member.id, task_id: task.id })}`}
                      className="block max-w-96 truncate rounded-sm underline-offset-2 hover:underline focus-visible:outline-2 focus-visible:outline-ring"
                      title={task.title}
                    >
                      {task.title}
                    </Link>
                  </TableCell>
                  <TableCell className="tabular-nums">
                    {task.turn_count == null
                      ? "—"
                      : number.format(task.turn_count)}
                  </TableCell>
                  <TableCell
                    className="text-muted-foreground"
                    title={dateTime.format(new Date(task.started_at))}
                  >
                    {dateTime.format(new Date(task.started_at))}
                  </TableCell>
                  <TableCell
                    className="pe-4 text-muted-foreground"
                    title={dateTime.format(new Date(task.last_active_at))}
                  >
                    {formatLastActivity(
                      task.last_active_at,
                      now,
                      locale,
                      relativeFormatter
                    )}
                  </TableCell>
                </TableRow>
              ))
            ) : (
              <TableRow>
                <TableCell
                  colSpan={4}
                  className="h-24 text-center text-muted-foreground"
                >
                  {t("pages.taskHistory.empty")}
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </section>
    </div>
  )
}

export function MemberAnalysisPage({
  overviewOnly = false,
}: {
  overviewOnly?: boolean
}) {
  const { t, i18n } = useTranslation()
  const [days, setDays] = useState(30)
  const period =
    days === 1
      ? t("analytics.lastDay")
      : t("pages.sessionReporting.taskAnalysis.period", { count: days })
  const {
    data: overview,
    loading,
    error,
    reload,
  } = useStatistics<MemberOverview>(
    "/api/admin/v1/statistics/session-reporting/members/overview" +
      (overviewOnly ? "" : "?block=activity&days=" + days)
  )
  const depth = useStatistics<Pick<MemberOverview, "message_depth">>(
    "/api/admin/v1/statistics/session-reporting/members/overview?block=depth&days=" +
      days,
    0,
    { enabled: !overviewOnly, retryAction: false }
  )
  const overviewTrends = useMemo(
    () => ({
      newUsers: overview?.days.map((day) => ({
        date: day.date,
        count: day.new_members,
      })),
      activeUsers: overview?.days.map((day) => ({
        date: day.date,
        count: day.active_members,
      })),
    }),
    [overview]
  )
  const [params, setParams] = useSearchParams()
  const selectedID = params.get("user_id")
  const selectMember = (id: string | null) => {
    if (id === selectedID) return
    setParams(
      (current) => {
        const next = new URLSearchParams(current)
        if (id) next.set("user_id", id)
        else next.delete("user_id")
        return next
      },
      { preventScrollReset: true }
    )
  }
  const pickerID = useId()
  const active7Days = overview?.last_7d.active_members
  const previous7Days = overview?.previous_7d.active_members
  const active24Hours = overview?.last_24h.active_members
  const previous24Hours = overview?.previous_24h.active_members
  const newMembers = overview?.days.reduce((sum, p) => sum + p.new_members, 0)
  const number = new Intl.NumberFormat(i18n.language, {
    maximumFractionDigits: 1,
  })
  const formatCount = (value?: number) =>
    value === undefined ? "—" : number.format(value)
  return (
    <section
      className={cn(
        "flex min-w-0 flex-col gap-4",
        !overviewOnly && "w-full flex-1 p-4 pt-px"
      )}
      aria-label={t(`${key}.title`)}
    >
      {!overviewOnly && (
        <StatisticsTimeRange
          title={t(`${key}.title`)}
          days={days}
          onChange={setDays}
        />
      )}
      {error && (
        <BlockStatus
          label={t(key + ".overview")}
          error={error}
          reload={reload}
        />
      )}
      <div
        className="grid gap-4 md:grid-cols-2 lg:grid-cols-3"
        aria-label={t(`${key}.overview`)}
      >
        <OverviewMetric
          icon={UsersRound}
          title={t(`${key}.totalMembers`)}
          value={formatCount(overview?.total_members)}
          loading={loading}
          note={t(`${key}.totalMembersNote`)}
        />
        <OverviewMetric
          icon={UserRoundCheck}
          title={t(`${key}.activeMembers`)}
          qualifier={
            overviewOnly ? t("pages.realtimeStatus.ranges.7d") : period
          }
          value={formatCount(
            overviewOnly ? active7Days : overview?.selected_active
          )}
          loading={loading}
          note={
            overviewOnly
              ? t(`${key}.activeMembers7DaysNote`)
              : t("analytics.activeHint")
          }
          comparison={
            overviewOnly ? (
              <StatisticsPeriodComparison
                current={active7Days}
                previous={previous7Days}
                periodLabel={t(`${key}.previous7Days`)}
                translationKey={key + ".comparison"}
              />
            ) : (
              overview && (
                <MetricComparison
                  value={overview.selected_active}
                  prior={overview.previous_activity?.active_members}
                />
              )
            )
          }
        />
        {!overviewOnly ? (
          <OverviewMetric
            icon={UserRoundPlus}
            title={t("analytics.joined")}
            qualifier={period}
            value={formatCount(newMembers)}
            comparison={
              newMembers !== undefined && (
                <MetricComparison
                  value={newMembers}
                  prior={overview?.previous_activity?.new_members}
                />
              )
            }
            note={t("analytics.joinedHint")}
            loading={loading}
          />
        ) : (
          <OverviewMetric
            icon={UserRoundCheck}
            title={t(`${key}.activeMembers`)}
            qualifier={t("pages.realtimeStatus.period24h")}
            value={formatCount(active24Hours)}
            loading={loading}
            note={t(`${key}.activeMembers24HoursNote`)}
            comparison={
              <StatisticsPeriodComparison
                current={active24Hours}
                previous={previous24Hours}
                periodLabel={t(`${key}.previous24Hours`)}
                translationKey={key + ".comparison"}
              />
            }
          />
        )}
      </div>
      <div
        className={cn(
          "grid gap-4",
          overviewOnly
            ? "lg:grid-cols-2"
            : "items-start lg:grid-cols-[minmax(0,1fr)_clamp(20rem,40%,36rem)] lg:items-stretch"
        )}
      >
        <div className={overviewOnly ? "contents" : "grid min-w-0 gap-4"}>
          {overviewOnly ? (
            <>
              <StatisticsTrendCard
                title={t("pages.realtimeStatus.newUsersTrend")}
                periodLabel={t("pages.realtimeStatus.period90d")}
                points={overviewTrends.newUsers}
                loading={loading}
                color={statsColor.new}
              />
              <StatisticsTrendCard
                title={t("pages.realtimeStatus.activeUsersTrend")}
                periodLabel={t("pages.realtimeStatus.period90d")}
                points={overviewTrends.activeUsers}
                loading={loading}
                color={statsColor.active}
              />
            </>
          ) : (
            <MemberActivityChart
              period={period}
              rows={overview?.days ?? []}
              loading={loading}
            />
          )}
          {!overviewOnly &&
            (depth.error ? (
              <BlockStatus label={t("analytics.depth")} {...depth} />
            ) : (
              <MemberUsageDepthChart
                period={period}
                data={depth.data?.message_depth}
                loading={depth.loading}
              />
            ))}
        </div>
        {!overviewOnly && (
          <MemberMessageRanking
            period={period}
            data={depth.data?.message_depth}
            loading={depth.loading}
            error={depth.error}
          />
        )}
      </div>
      {!overviewOnly && (
        <Card
          id="member-details"
          size="default"
          className="min-w-0 flex-1 [--card-spacing:1rem]"
        >
          <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-4">
            <CardTitle className="min-w-0" role="heading" aria-level={2}>
              {t(`${key}.memberDetails`)}
            </CardTitle>
            <MemberPicker
              id={pickerID}
              userID={selectedID}
              onSelect={selectMember}
            />
          </CardHeader>
          <CardContent className="min-w-0 flex-1">
            {selectedID ? (
              <MemberUsageDetails
                key={selectedID}
                userID={selectedID}
                days={days}
              />
            ) : (
              <div className="flex min-h-40 flex-1 flex-col items-center justify-center gap-3 px-4 text-center">
                <p className="font-medium">{t(`${key}.emptyTitle`)}</p>
                <Button
                  type="button"
                  variant="outline"
                  className="mt-1"
                  onClick={() => {
                    const picker = document.getElementById(pickerID)
                    picker?.focus()
                    picker?.click()
                  }}
                >
                  {t(`${key}.selectMember`)}
                </Button>
              </div>
            )}
          </CardContent>
        </Card>
      )}
    </section>
  )
}
