import type { ReactNode } from "react"
import { Link } from "react-router-dom"
import { ArrowUpRight } from "lucide-react"
import { RollingCount } from "@/components/rolling-count"
import {
  createTokenFormatter,
  isTokenMetric,
  type TokenUsageDay,
} from "@/lib/statistics"
import { statsColor } from "@/components/statistics-palette"
import {
  StatisticsBarChart,
  type StatisticsBarChartProps,
} from "@/components/statistics-bar-chart"
import { StatSkeleton } from "@/components/statistics-skeleton"
import { useTranslation } from "react-i18next"
import { buttonVariants } from "@/components/ui/button"
import {
  Card,
  CardAction,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import { Separator } from "@/components/ui/separator"

type Series = StatisticsBarChartProps["series"][number] & {
  value?: number | string
}

type Props = {
  title: string
  periodLabel: string
  points?: StatisticsBarChartProps["data"]
  loading?: boolean
  role?: "figure" | "region"
  to?: string
  hint?: ReactNode
} & Pick<StatisticsBarChartProps, "formatValue" | "rightAxis"> &
  ({ color: string } | { series: Series[] })

export function TokenTrendCards({
  days,
  loading,
  periodLabel,
  showTotal = false,
}: {
  days?: TokenUsageDay[]
  loading?: boolean
  periodLabel?: string
  showTotal?: boolean
}) {
  const { t, i18n } = useTranslation()
  const formatValue = createTokenFormatter(
    i18n.resolvedLanguage ?? i18n.language
  )
  return (
    [
      ["input_tokens", "inputTokens", statsColor.input],
      ["output_tokens", "outputTokens", statsColor.output],
    ] as const
  ).map(([field, key, color]) => {
    const label = t("pages.realtimeStatus.metrics." + key)
    return (
      <StatisticsTrendCard
        key={field}
        title={label}
        periodLabel={periodLabel ?? t("pages.realtimeStatus.period90d")}
        points={days}
        loading={loading}
        formatValue={formatValue}
        series={[
          {
            key: field,
            label,
            color,
            value:
              showTotal && days?.length
                ? days.reduce((sum, point) => sum + point[field], 0)
                : undefined,
          },
        ]}
      />
    )
  })
}

export function StatisticsTrendCard(props: Props) {
  const { t, i18n } = useTranslation()
  const { title, periodLabel, points, loading, to, hint } = props
  const series: Series[] =
    "series" in props
      ? props.series
      : [{ key: "count", label: title, color: props.color }]
  const showSummary = series.some((s) => s.value != null)
  return (
    <Card
      size="default"
      className="min-w-0 [--card-spacing:1rem]"
      role={props.role ?? "figure"}
      aria-label={title}
    >
      <CardHeader>
        <CardTitle role="heading" aria-level={2}>
          {title}
        </CardTitle>
        <CardDescription>{periodLabel}</CardDescription>
        {to && (
          <CardAction>
            <Link
              to={to}
              aria-label={t("analytics.details", { title })}
              title={t("analytics.details", { title })}
              className={buttonVariants({ variant: "ghost", size: "icon-sm" })}
            >
              <ArrowUpRight aria-hidden="true" />
            </Link>
          </CardAction>
        )}
      </CardHeader>
      <CardContent className="gap-4" aria-busy={loading}>
        {loading ? (
          <StatSkeleton shape="chart" label={t("statistics.loading")} />
        ) : points?.length ? (
          <StatisticsBarChart
            data={points}
            series={series}
            rightAxis={props.rightAxis}
            formatValue={props.formatValue}
          />
        ) : (
          <div
            role="status"
            className="grid h-[140px] place-items-center text-sm text-muted-foreground"
          >
            {t("statistics.empty")}
          </div>
        )}
        {showSummary && (
          <>
            <Separator />
            <dl
              aria-label={t("analytics.legend")}
              className="grid auto-cols-fr grid-flow-col gap-4"
            >
              {series.map(({ key, label, value, color }) => (
                <div key={key} className="flex min-w-0 flex-col gap-0.5">
                  <dt className="flex flex-wrap items-baseline gap-x-1 text-sm text-muted-foreground [overflow-wrap:anywhere]">
                    <span className="inline-flex min-w-0 items-center gap-2">
                      <span
                        aria-hidden="true"
                        className="size-2 shrink-0 rounded-full"
                        style={{ backgroundColor: color }}
                      />
                      {label}
                    </span>
                    {props.rightAxis?.key === key && (
                      <span
                        className="text-xs"
                        title={t("analytics.scaleHint")}
                      >
                        {t("analytics.scale", {
                          factor: props.rightAxis.factor,
                        })}
                      </span>
                    )}
                  </dt>
                  <dd
                    className="mt-auto text-lg font-semibold tabular-nums [overflow-wrap:anywhere]"
                    title={
                      typeof value === "number"
                        ? value.toLocaleString(i18n.language)
                        : value
                    }
                  >
                    {typeof value === "string" ? (
                      value
                    ) : (
                      <RollingCount
                        value={value}
                        locale={i18n.language}
                        compact={isTokenMetric(key)}
                      />
                    )}
                  </dd>
                </div>
              ))}
            </dl>
          </>
        )}
      </CardContent>
      {hint && (
        <CardFooter className="text-sm text-muted-foreground">
          {hint}
        </CardFooter>
      )}
    </Card>
  )
}
