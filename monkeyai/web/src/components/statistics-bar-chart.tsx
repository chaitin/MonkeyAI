import { Bar, BarChart, XAxis, YAxis } from "recharts"
import { useTranslation } from "react-i18next"
import { formatStatCount, isTokenMetric } from "@/lib/statistics"
import {
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
  type ChartConfig,
} from "@/components/ui/chart"

export type StatisticsBarChartProps = {
  data: Record<string, string | number>[]
  series: { key: string; label: string; color: string }[]
  dateKey?: string
  className?: string
  rightAxis?: { key: string; factor: number; max: number }
  formatValue?: (n: number, row: Record<string, unknown>) => string
}

export function StatisticsBarChart({
  data,
  series,
  dateKey = "date",
  className = "h-[140px]",
  rightAxis,
  formatValue,
}: StatisticsBarChartProps) {
  const { i18n } = useTranslation()
  const number = new Intl.NumberFormat(i18n.language, {
    maximumFractionDigits: 1,
  })
  const config = Object.fromEntries(
    series.map((s) => [s.key, { label: s.label, color: s.color }])
  ) satisfies ChartConfig
  return (
    <ChartContainer
      className={`aspect-auto w-full ${className}`}
      config={config}
    >
      <BarChart
        accessibilityLayer
        data={data}
        barGap="8%"
        margin={{ top: 4, right: 0, bottom: 0, left: 0 }}
      >
        <XAxis dataKey={dateKey} hide />
        {rightAxis && (
          <>
            <YAxis hide domain={[0, rightAxis.max]} />
            <YAxis
              hide
              yAxisId="right"
              orientation="right"
              domain={[0, rightAxis.max / rightAxis.factor]}
            />
          </>
        )}
        <ChartTooltip
          cursor={false}
          content={({ active, label, payload }) => (
            <ChartTooltipContent
              indicator="dashed"
              active={active}
              label={label}
              payload={payload.map((item) => {
                if (item.value == null) return item
                const value = Number(item.value)
                return {
                  ...item,
                  value: formatValue
                    ? formatValue(value, item.payload)
                    : isTokenMetric(item.dataKey)
                      ? formatStatCount(value, number)
                      : number.format(value),
                }
              })}
            />
          )}
        />
        {series.map((s) => (
          <Bar
            key={s.key}
            yAxisId={s.key === rightAxis?.key ? "right" : 0}
            dataKey={s.key}
            fill={`var(--color-${s.key})`}
            radius={[4, 4, 0, 0]}
            isAnimationActive={false}
          />
        ))}
      </BarChart>
    </ChartContainer>
  )
}
