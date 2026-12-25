import { memo, useState } from "react"
import { Link } from "react-router-dom"
import { useTranslation } from "react-i18next"
import { Bar, BarChart, Rectangle, XAxis, YAxis } from "recharts"

import { statsColor } from "@/components/statistics-palette"
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import {
  ChartContainer,
  ChartLegend,
  ChartLegendContent,
  ChartTooltip,
  ChartTooltipContent,
  type ChartConfig,
} from "@/components/ui/chart"

type DistributionItem = {
  id: string
  label: string
  count: number
  color: string
  detail: string
  to?: string
  legendValue?: string
}

export function StatisticsDistributionCard({
  title,
  periodLabel,
  barLabel = title,
  description,
  items,
  emptyText,
  note,
}: {
  title: string
  periodLabel: string
  barLabel?: string
  description: string
  items: DistributionItem[]
  emptyText: string
  note?: string
}) {
  const [focused, setFocused] = useState<string | null>(null)
  return (
    <Card
      size="default"
      className="min-w-0 [--card-spacing:1rem]"
      role="region"
      aria-label={title}
    >
      <CardHeader>
        <CardTitle>{title}</CardTitle>
        <CardDescription>{periodLabel}</CardDescription>
      </CardHeader>
      <CardContent
        onFocusCapture={(event) =>
          setFocused(
            event.target.dataset.segment ?? event.target.dataset.modelId ?? null
          )
        }
        onBlurCapture={() => setFocused(null)}
        onKeyDown={(event) => {
          if (event.key === "Escape") setFocused(null)
        }}
      >
        {items.some((item) => item.count > 0) ? (
          <>
            <p className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
              {items.find((item) => item.id === focused)?.detail ?? description}
            </p>
            <DistributionBar items={items} label={barLabel} />
            {note && <p className="text-sm text-muted-foreground">{note}</p>}
          </>
        ) : (
          <p
            role="status"
            className="py-6 text-center text-sm text-muted-foreground"
          >
            {emptyText}
          </p>
        )}
      </CardContent>
    </Card>
  )
}

// 更新聚焦说明时避免 Recharts 重建柱段，保留当前键盘焦点。
const DistributionBar = memo(function DistributionBar({
  items,
  label,
}: {
  items: DistributionItem[]
  label: string
}) {
  const { i18n } = useTranslation()
  const [legend, setLegend] = useState<HTMLDivElement | null>(null)
  const maxCount = Math.max(...items.map((item) => item.count))
  const series = items.map((item, i) => ({
    ...item,
    key: "segment" + i,
    color: item.count === maxCount ? statsColor.volume : item.color,
  }))
  const row = Object.fromEntries(series.map(({ key, count }) => [key, count]))
  const config = Object.fromEntries(
    series.map(({ key, label, color, detail, legendValue }) => [
      key,
      {
        color,
        label: (
          <span
            className="inline-flex min-w-0 items-center gap-1.5"
            title={detail}
          >
            <span data-slot="distribution-label" className="truncate">
              {label}
            </span>
            {legendValue && (
              <span className="shrink-0 tabular-nums text-muted-foreground">
                {legendValue}
              </span>
            )}
          </span>
        ),
      },
    ])
  ) satisfies ChartConfig

  return (
    <>
      <ChartContainer
        data-slot="distribution-bar"
        role="group"
        aria-label={label}
        className="aspect-auto h-3 w-full [&_.recharts-surface]:rounded-full"
        config={config}
      >
        <BarChart
          data={[row]}
          layout="vertical"
          stackOffset="expand"
          barCategoryGap={0}
          margin={{ top: 0, right: 0, bottom: 0, left: 0 }}
          accessibilityLayer={false}
        >
          <XAxis
            type="number"
            hide
            domain={[0, 1]}
            reversed={i18n.dir() === "rtl"}
          />
          <YAxis type="category" hide />
          <ChartTooltip
            cursor={false}
            shared={false}
            isAnimationActive={false}
            allowEscapeViewBox={{ y: true }}
            content={
              <ChartTooltipContent
                hideLabel
                className="max-w-[min(18rem,80vw)] [overflow-wrap:anywhere]"
                formatter={(_, name) => name}
              />
            }
          />
          {series.map(({ key, id, count, color, detail, to }) => (
            <Bar
              key={id}
              dataKey={key}
              name={detail}
              stackId="share"
              fill={color}
              stroke="var(--card)"
              strokeWidth={0.75}
              isAnimationActive={false}
              shape={({ x, y, width, height }) => {
                const segment = (
                  <Rectangle
                    x={x}
                    y={y}
                    width={width}
                    height={height}
                    fill={color}
                    stroke="var(--card)"
                    strokeWidth={0.75}
                    data-segment={id}
                    data-count={count}
                    role={to ? undefined : "img"}
                    aria-label={detail}
                    tabIndex={to ? undefined : 0}
                    className="focus-visible:stroke-foreground focus-visible:stroke-2"
                  />
                )
                return to ? (
                  <Link
                    to={to}
                    aria-label={detail}
                    data-model-id={id}
                    className="cursor-pointer hover:brightness-90 focus-visible:[&>path]:stroke-foreground focus-visible:[&>path]:stroke-2"
                  >
                    {segment}
                  </Link>
                ) : (
                  segment
                )
              }}
            />
          ))}
          {legend && (
            <ChartLegend
              portal={legend}
              itemSorter={({ dataKey }) =>
                series.findIndex((item) => item.key === dataKey)
              }
              content={
                <ChartLegendContent className="flex-wrap justify-start gap-x-5 gap-y-2 pt-0 [&>div]:min-w-0" />
              }
            />
          )}
        </BarChart>
      </ChartContainer>
      <div
        ref={setLegend}
        data-slot="distribution-legend"
        className="min-w-0 text-xs"
      />
    </>
  )
})
