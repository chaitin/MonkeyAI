import { StatisticsRanking } from "@/components/statistics-ranking"
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar"
import { base as resourceBase } from "@/lib/resources"
import { getCreatorInitial } from "@/lib/utils"
import { useTranslation } from "react-i18next"
import { StatisticsBarChart } from "@/components/statistics-bar-chart"
import { formatChartCount } from "@/lib/statistics"
import { StatSkeleton, MetricSkeletons } from "@/components/statistics-skeleton"
import { useStatistics } from "@/hooks/use-statistics"
import { BlockStatus } from "@/components/statistics-block"
import { StatisticsMetricCard } from "@/components/statistics-metric-card"
import { useContext, useState, type ReactNode } from "react"
import { StatisticsGroup } from "@/hooks/use-statistics-group"
import { Layers, ListChecks, Users, Zap } from "lucide-react"
import { statsColor } from "@/components/statistics-palette"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import {
  Select,
  SelectValue,
  SelectTrigger,
  SelectContent,
  SelectGroup,
  SelectItem,
} from "@/components/ui/select"
import { Tabs, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { Button } from "@/components/ui/button"
import { Badge } from "@/components/ui/badge"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { MetricComparison } from "@/components/metric-comparison"
import { TablePagination } from "@/components/table-pagination"
import { StatisticsTimeRange } from "@/components/statistics-time-range"
import { reportPaths } from "@/lib/session-reporting"

const kinds = [
  "skill",
  "expert",
  "connector",
  "knowledge_base",
  "rule",
] as const
type Kind = (typeof kinds)[number]
type Counts = { users: number; tasks: number; uses: number }
type Summary = Counts & { resources: number }
type Item = (
  | ({ observed: true } & Counts)
  | { observed: false; users: null; tasks: null; uses: null }
) & {
  key: string
  name: string | null
  source: string | null
  failed: number | null
  known: number | null
  p95: number | null
}
type RankingItem = Pick<Item, "key" | "name" | "source"> & { uses: number }
type Data = {
  summary: { [K in keyof Summary]: number | null }
  summary_observed: boolean
  previous_summary: Summary | null
  coverage_from: string | null
  usage_from: string | null
  trend: (Counts & { day: string })[]
  tools: { tool: string; calls: number; failed: number }[]
}
const rate = (n: number | null, total: number | null) =>
  n === null || !total
    ? "—"
    : ((100 * n) / total).toLocaleString(undefined, {
        maximumFractionDigits: 1,
      }) + "%"

const format = (n: number | null) => (n === null ? "—" : n.toLocaleString())
const specialKeys = ["unknown", "unattributed"]
const rankingLimit = 10

function trendTimeline(trend: Data["trend"], days: number) {
  // 接口按上海时间返回有记录的日期或整点。缺失时段只占位置，不生成用量。
  const hour = 3_600_000
  const step = days === 1 ? hour : 24 * hour
  const now = Date.now() + 8 * hour
  const first = days === 1 ? now - 24 * hour : now - (days - 1) * step
  const points = new Map(trend.map((point) => [point.day, point]))
  const timeline: ({ day: string } & Partial<Counts>)[] = []
  for (let time = Math.floor(first / step) * step; time < now; time += step) {
    const iso = new Date(time).toISOString()
    const day =
      days === 1 ? iso.slice(0, 16).replace("T", " ") : iso.slice(0, 10)
    timeline.push(points.get(day) ?? { day })
    points.delete(day)
  }
  // 设备时钟与服务端不一致时，优先保留接口返回的所有记录。
  return points.size ? trend : timeline
}

function resourceAvatar(kind: Kind, { key, source }: RankingItem) {
  if (!source || source === "builtin") return
  const id = encodeURIComponent(key)
  if (kind === "expert") return `${resourceBase}/experts/${id}/avatar`
  if (kind === "connector") return `${resourceBase}/connectors/${id}/icon`
  if (kind === "knowledge_base") return `${resourceBase}/kb/${id}/avatar`
}

function Panel({
  title,
  action,
  children,
  compact = false,
}: {
  title: string
  action?: ReactNode
  children: ReactNode
  compact?: boolean
}) {
  return (
    <Card size="default" className="min-w-0 [--card-spacing:1rem]">
      <CardHeader className="flex min-h-6 items-center gap-2">
        <CardTitle
          role="heading"
          aria-level={2}
          className="min-w-0 flex-1 truncate"
          title={title}
        >
          {title}
        </CardTitle>
        {action}
      </CardHeader>
      <CardContent className={compact ? "min-w-0 px-0" : "min-w-0"}>
        {children}
      </CardContent>
    </Card>
  )
}
function Empty({ children }: { children: ReactNode }) {
  return (
    <p className="grid min-h-24 place-content-center text-center text-sm text-muted-foreground">
      {children}
    </p>
  )
}
function Picker({
  name,
  className,
  value,
  options,
  change,
}: {
  name: string
  className: string
  value: string
  options: Record<string, string>
  change: (value: string) => void
}) {
  const items = Object.entries(options).map(([value, label]) => ({
    value,
    label,
  }))
  return (
    <Select items={items} value={value} onValueChange={(v) => v && change(v)}>
      <SelectTrigger aria-label={name} size="sm" className={className}>
        <SelectValue />
      </SelectTrigger>
      <SelectContent align="end" className="min-w-0">
        <SelectGroup>
          {items.map((i) => (
            <SelectItem key={i.value} value={i.value} className="pe-6">
              <span className="whitespace-normal">{i.label}</span>
            </SelectItem>
          ))}
        </SelectGroup>
      </SelectContent>
    </Select>
  )
}

export function ResourcePanel() {
  const { t, i18n } = useTranslation()
  const names = {
    skill: t("pages.sessionReporting.memberAnalysis.resourceKinds.skills"),
    expert: t("pages.sessionReporting.memberAnalysis.resourceKinds.experts"),
    connector: t(
      "pages.sessionReporting.memberAnalysis.resourceKinds.connectors"
    ),
    knowledge_base: t(
      "pages.sessionReporting.memberAnalysis.resourceKinds.knowledgeBases"
    ),
    rule: t("pages.sessionReporting.memberAnalysis.resourceKinds.rules"),
  }
  const units = {
    skill: t("analytics.triggers"),
    expert: t("analytics.rounds"),
    connector: t("pages.sessionReporting.fields.calls"),
    knowledge_base: t("analytics.searches"),
    rule: t("analytics.applications"),
  }
  const sourceNames: Record<string, string> = {
    builtin: t("analytics.builtin"),
    local: t("analytics.local"),
    package: t("pages.resourceImports.title"),
    system: t("analytics.system"),
    user: t("analytics.personal"),
  }
  const label = (r: Pick<Item, "key" | "name">) =>
    r.name ||
    ({
      general: t("analytics.general"),
      unknown: t("analytics.legacy"),
      unattributed: t("analytics.unassigned"),
    }[r.key] ??
      r.key)
  const [kind, setKind] = useState<Kind>("skill"),
    [days, setDays] = useState(30),
    [selected, setSelected] = useState(""),
    [metric, setMetric] = useState<keyof Counts>("tasks"),
    [failure, setFailure] = useState(false)
  const [page, setPage] = useState(1),
    [pageSize, setPageSize] = useState(10)
  const group = useContext(StatisticsGroup)?.value
  const [previousGroup, setPreviousGroup] = useState(group)
  if (previousGroup !== group) {
    setPreviousGroup(group)
    setSelected("")
    setPage(1)
  }
  const base = reportPaths.resources
  const query = new URLSearchParams({ kind, days: String(days) })
  const activity = useStatistics<Data>(
    `${base}/panel?${query}&block=activity&resource=${encodeURIComponent(selected)}`
  )
  const ranking = useStatistics<{ items: RankingItem[] }>(
    `${base}/ranking?${query}`
  )
  const items = useStatistics<{ items: Item[] }>(`${base}/items?${query}`)
  const data = activity.data
  const unknown = data?.summary_observed === false
  const top = ranking.data?.items ?? []
  const details = items.data?.items ?? []
  const rows = failure
    ? [...details].sort((a, b) => (b.failed ?? 0) - (a.failed ?? 0))
    : details
  const trend = data?.trend ?? [],
    timeline = trend.length ? trendTimeline(trend, days) : [],
    selectedName =
      rows.find((r) => r.key === selected) ??
      top.find((r) => r.key === selected),
    identified = rows.filter((r) => !specialKeys.includes(r.key)),
    currentPage = Math.min(
      page,
      Math.max(1, Math.ceil(identified.length / pageSize))
    ),
    visibleRows = identified.slice(
      (currentPage - 1) * pageSize,
      currentPage * pageSize
    ),
    hasFailures = kind === "skill" || kind === "connector"
  const trendOptions = {
    tasks: t("analytics.taskCount"),
    users: t("analytics.userCount"),
    uses: units[kind],
  }
  const columns = [
    t("pages.sessionReporting.resourceAnalysis.title"),
    t("analytics.source"),
    t("analytics.users"),
    t("analytics.tasks"),
    units[kind],
    ...(kind === "connector" ? [t("analytics.latency")] : []),
    ...(hasFailures ? [t("analytics.failed"), t("analytics.failureRate")] : []),
  ]
  const metrics = [
    {
      key: "resources",
      icon: Layers,
      title: t("analytics.activeResources", { kind: names[kind] }),
    },
    { key: "users", icon: Users, title: t("analytics.resourceUsers") },
    { key: "tasks", icon: ListChecks, title: t("analytics.resourceTasks") },
    {
      key: "uses",
      icon: Zap,
      title: t("analytics.totalUses", { unit: units[kind] }),
    },
  ] as const
  return (
    <section className="flex w-full min-w-0 flex-1 flex-col gap-4 p-4 pt-px text-foreground">
      <h1 className="sr-only">
        {t("pages.sessionReporting.resourceAnalysis.title")}
      </h1>
      <div className="flex flex-wrap items-center justify-between gap-4">
        <Tabs
          value={kind}
          onValueChange={(value) => {
            setKind(value as Kind)
            setSelected("")
            setFailure(false)
            setPage(1)
          }}
        >
          <TabsList aria-label={t("analytics.kind")}>
            {kinds.map((k) => (
              <TabsTrigger key={k} value={k}>
                {names[k]}
              </TabsTrigger>
            ))}
          </TabsList>
        </Tabs>
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <StatisticsTimeRange
            days={days}
            onChange={(v) => {
              setDays(v)
              setSelected("")
              setPage(1)
            }}
          />
        </div>
      </div>
      {data ? (
        <div className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(min(100%,15rem),1fr))] gap-4">
          {metrics.map(({ key, title, icon }) => (
            <StatisticsMetricCard
              key={key}
              icon={icon}
              label={title}
              value={
                unknown ? t("analytics.unobserved") : format(data.summary[key])
              }
              valueClassName={unknown ? "text-muted-foreground" : undefined}
              comparison={
                <MetricComparison
                  value={data.summary[key] ?? 0}
                  prior={data.previous_summary?.[key]}
                  observed={data.summary_observed && data.summary[key] != null}
                />
              }
            />
          ))}
        </div>
      ) : (
        <BlockStatus
          skeleton={
            <MetricSkeletons
              columns="grid-cols-[repeat(auto-fit,minmax(min(100%,15rem),1fr))]"
              labels={metrics.map((m) => m.title)}
            />
          }
          label={t("analytics.resourceMetrics")}
          {...activity}
        />
      )}
      <div className="grid min-w-0 gap-4 lg:grid-cols-[minmax(0,3fr)_minmax(0,2fr)]">
        <Panel
          title={
            (days === 1
              ? t("analytics.hourlyTrend")
              : t("analytics.dailyTrend")) +
            (selectedName ? " · " + label(selectedName) : "")
          }
          action={
            <Picker
              name={t("analytics.metric")}
              className="min-w-28"
              value={metric}
              options={trendOptions}
              change={(v) => setMetric(v as keyof Counts)}
            />
          }
        >
          {selected && (
            <Button
              variant="link"
              size="xs"
              className="self-start px-0"
              onClick={() => setSelected("")}
            >
              {t("analytics.showAll")}
            </Button>
          )}
          {trend.length > 0 && (
            <div className="flex flex-wrap items-baseline gap-x-3 gap-y-1">
              <strong className="stat-value tabular-nums">
                {trend[trend.length - 1][metric].toLocaleString(i18n.language)}
              </strong>
              <span className="text-xs text-muted-foreground">
                {trend[trend.length - 1].day} · {trendOptions[metric]}
              </span>
            </div>
          )}
          {!data ? (
            <BlockStatus
              skeleton={<StatSkeleton shape="chart" />}
              label={t("pages.sessionReporting.memberAnalysis.trend")}
              {...activity}
            />
          ) : trend.length ? (
            <StatisticsBarChart
              data={timeline}
              dateKey="day"
              ticks={
                trend.length === 1
                  ? [
                      ...new Set([
                        timeline[0].day,
                        trend[0].day,
                        timeline[timeline.length - 1].day,
                      ]),
                    ]
                  : undefined
              }
              formatTick={(day) => (days === 1 ? day.slice(11) : day.slice(5))}
              series={[
                {
                  key: metric,
                  label: trendOptions[metric],
                  color:
                    metric === "uses" ? statsColor.volume : statsColor.active,
                },
              ]}
              className="h-48 sm:h-56 xl:h-64"
            />
          ) : (
            <Empty>
              {(selectedName ? selectedName.uses === null : unknown)
                ? t("analytics.unobserved")
                : t("analytics.noUsage")}
            </Empty>
          )}
        </Panel>
        <StatisticsRanking
          title={names[kind] + " TOP " + rankingLimit}
          subtitle={
            !ranking.data || top.length
              ? t("analytics.rankBy", { unit: units[kind] })
              : unknown
                ? t("analytics.unobserved")
                : t("analytics.noIdentified")
          }
          limit={rankingLimit}
          status={
            !ranking.data ? (
              <BlockStatus
                skeleton={<StatSkeleton shape="rows" />}
                label={t("analytics.ranking")}
                {...ranking}
              />
            ) : null
          }
          items={top.map((r) => {
            const name = label(r)
            const src = resourceAvatar(kind, r)
            return {
              id: r.key,
              avatar: (
                <Avatar size="sm" aria-hidden="true">
                  {src && (
                    <AvatarImage src={src} alt="" className="object-contain" />
                  )}
                  <AvatarFallback>{getCreatorInitial(name)}</AvatarFallback>
                </Avatar>
              ),
              name,
              value: formatChartCount(r.uses),
              fullValue: r.uses.toLocaleString(i18n.language),
              selected: selected === r.key,
              onClick: () => setSelected(r.key),
            }
          })}
        />
      </div>
      {items.data ? (
        <Panel
          title={t("analytics.resourceDetails")}
          compact
          action={
            hasFailures && (
              <Picker
                name={t("analytics.sortDetails")}
                className="min-w-32"
                value={failure ? "failed" : "tasks"}
                options={{
                  tasks: t("analytics.byTasks"),
                  failed: t("analytics.byFailures"),
                }}
                change={(v) => {
                  setFailure(v === "failed")
                  setPage(1)
                }}
              />
            )
          }
        >
          <Table
            aria-label={t("analytics.resourceDetails")}
            className="text-start [&_tr>:first-child]:ps-4 [&_tr>:last-child]:pe-4"
          >
            <TableHeader>
              <TableRow>
                {columns.map((h) => (
                  <TableHead key={h} className="text-start">
                    {h}
                  </TableHead>
                ))}
              </TableRow>
            </TableHeader>
            <TableBody>
              {visibleRows.map((r) => (
                <TableRow
                  key={r.key}
                  data-state={selected === r.key ? "selected" : undefined}
                >
                  <TableCell>
                    <Button
                      variant="link"
                      size="sm"
                      className="detail-link max-w-56 justify-start px-0"
                      onClick={() => setSelected(r.key)}
                    >
                      <span className="truncate" title={label(r)}>
                        {label(r)}
                      </span>
                    </Button>
                  </TableCell>
                  <TableCell>
                    {r.source ? (
                      <Badge variant="secondary">
                        {sourceNames[r.source] ?? r.source}
                      </Badge>
                    ) : (
                      "—"
                    )}
                  </TableCell>
                  {[
                    format(r.users),
                    format(r.tasks),
                    r.observed ? format(r.uses) : t("analytics.unobserved"),
                    ...(kind === "connector"
                      ? [format(r.p95 === null ? null : Math.round(r.p95))]
                      : []),
                    ...(hasFailures
                      ? [format(r.failed), rate(r.failed, r.known)]
                      : []),
                  ].map((cell, i) => (
                    <TableCell
                      key={i}
                      className="text-start font-mono tabular-nums"
                    >
                      {cell}
                    </TableCell>
                  ))}
                </TableRow>
              ))}
              {!identified.length && (
                <TableRow>
                  <TableCell colSpan={columns.length}>
                    <Empty>
                      {unknown
                        ? t("analytics.unobserved")
                        : t("analytics.noUsage")}
                    </Empty>
                  </TableCell>
                </TableRow>
              )}
            </TableBody>
          </Table>
          {identified.length > 0 && (
            <TablePagination
              page={currentPage}
              pageSize={pageSize}
              pageSizeOptions={["10", "20", "50", "100", "200", "500"]}
              itemCount={visibleRows.length}
              total={identified.length}
              loading={false}
              onPageSizeChange={(n) => {
                setPageSize(n)
                setPage(1)
              }}
              onPrevious={() => setPage(currentPage - 1)}
              onNext={() => setPage(currentPage + 1)}
            />
          )}
          {rows
            .filter((r) => specialKeys.includes(r.key))
            .map((r) => (
              <div
                key={r.key}
                className="flex flex-wrap items-center gap-x-3 border-t px-4 pt-2 text-xs text-muted-foreground"
              >
                <Button
                  variant="link"
                  size="xs"
                  className="detail-link"
                  onClick={() => setSelected(r.key)}
                >
                  {label(r)}
                </Button>
                <span>
                  {t("analytics.resourceTotals", {
                    people: format(r.users),
                    tasks: format(r.tasks),
                    uses: format(r.uses),
                  })}
                  {r.failed !== null &&
                    " · " + t("analytics.failed") + ": " + format(r.failed)}
                </span>
              </div>
            ))}
        </Panel>
      ) : (
        <BlockStatus label={t("analytics.resourceDetails")} {...items} />
      )}
      {data && data.tools.length > 0 && (
        <Panel title={t("analytics.connectorTools")} compact>
          <Table className="[&_tr>:first-child]:ps-4 [&_tr>:last-child]:pe-4">
            <TableHeader>
              <TableRow>
                <TableHead>{t("pages.tools.viewTools")}</TableHead>
                <TableHead className="text-end">
                  {t("pages.sessionReporting.fields.calls")}
                </TableHead>
                <TableHead className="text-end">
                  {t("pages.sessionReporting.fields.failed")}
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {data.tools.map((t) => (
                <TableRow key={t.tool}>
                  <TableCell>{t.tool}</TableCell>
                  <TableCell className="text-end tabular-nums">
                    {format(t.calls)}
                  </TableCell>
                  <TableCell className="text-end tabular-nums">
                    {format(t.failed)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </Panel>
      )}
    </section>
  )
}
