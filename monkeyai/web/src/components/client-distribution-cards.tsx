import { StatSkeleton } from "@/components/statistics-skeleton"
import { categoryColors, statsColor } from "@/components/statistics-palette"
import { useContainerBreakpoint } from "@/hooks/use-container-breakpoint"
import { useTranslation } from "react-i18next"
import { Pie, PieChart } from "recharts"

import { TableLoadError } from "@/components/table-load-error"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import {
  ChartContainer,
  ChartTooltip,
  ChartTooltipContent,
} from "@/components/ui/chart"
import type {
  DeviceDistributionDimension,
  DeviceOverview,
} from "@/lib/client-devices"

type DistributionItem = {
  id: string
  label: string
  count: number
  fill: string
}

const key = "pages.clientDevices.distribution"
const dimensions: DeviceDistributionDimension[] = [
  "client_type",
  "platform",
  "client_version",
]
const knownValues = {
  client_type: ["desktop", "web", "extension", "mobile", "runtime", "unknown"],
  platform: ["windows", "macos", "linux", "web", "android", "ios"],
}
const platformLabels: Record<string, string> = {
  windows: "Windows",
  macos: "macOS",
  linux: "Linux",
  web: "Web",
  android: "Android",
  ios: "iOS",
}

function categoryColor(
  field: DeviceDistributionDimension,
  value: string | null
) {
  if (value === null || value === "unknown") return statsColor.unknown
  const index =
    field === "client_version" ? -1 : knownValues[field].indexOf(value)
  if (index >= 0) return categoryColors[index % categoryColors.length]
  let hash = 0
  for (const character of `${field}:${value}`) {
    hash = (Math.imul(hash, 31) + character.charCodeAt(0)) >>> 0
  }
  return categoryColors[hash % categoryColors.length]
}

function DistributionCard({
  title,
  items,
  total,
  loading,
}: {
  title: string
  items: DistributionItem[]
  total?: number
  loading: boolean
}) {
  const { i18n, t } = useTranslation()
  const { ref: containerRef, wide } =
    useContainerBreakpoint<HTMLDivElement>(300)
  const formatter = new Intl.NumberFormat(i18n.language)
  const chartDescription = items
    .map((item) => `${item.label}: ${formatter.format(item.count)}`)
    .join(", ")

  return (
    <Card
      ref={containerRef}
      size="default"
      data-container-wide={wide}
      role="figure"
      aria-label={title}
      className="group/distribution min-w-0 [--card-spacing:1rem]"
    >
      <CardHeader>
        <CardTitle
          role="heading"
          aria-level={2}
          title={title}
          className="min-w-0 truncate"
        >
          {title}
        </CardTitle>
      </CardHeader>
      <CardContent
        aria-busy={loading}
        className="min-h-40 flex-1 flex-col items-center justify-center gap-3 group-data-[container-wide=true]/distribution:flex-row"
      >
        {loading ? (
          <StatSkeleton shape="ring" label={t("statistics.loading")} />
        ) : (
          <>
            <div className="legacy-aspect-square relative aspect-square w-32 max-w-40 shrink-0 group-data-[container-wide=true]/distribution:w-[42%]">
              {items.length ? (
                <ChartContainer
                  config={{ count: { label: t(`${key}.devices`) } }}
                  className="absolute inset-0 aspect-square h-full w-full"
                  role="img"
                  aria-label={`${title}: ${chartDescription}`}
                >
                  <PieChart accessibilityLayer>
                    <ChartTooltip
                      cursor={false}
                      wrapperStyle={{ zIndex: 10 }}
                      content={
                        <ChartTooltipContent
                          hideLabel
                          nameKey="label"
                          formatter={(value, name) => (
                            <>
                              <span className="text-muted-foreground">
                                {name}
                              </span>
                              <span className="ms-auto font-mono tabular-nums">
                                {formatter.format(Number(value))}
                              </span>
                            </>
                          )}
                        />
                      }
                    />
                    <Pie
                      data={items}
                      dataKey="count"
                      nameKey="label"
                      innerRadius="68%"
                      outerRadius="96%"
                      startAngle={90}
                      endAngle={-270}
                      paddingAngle={items.length > 1 ? 3 : 0}
                      cornerRadius={3}
                      stroke="transparent"
                      isAnimationActive={false}
                    />
                  </PieChart>
                </ChartContainer>
              ) : (
                <div className="size-full rounded-full border-[12px] border-muted" />
              )}
              <div className="pointer-events-none absolute inset-0 flex items-center justify-center">
                <span className="font-mono text-base font-semibold tabular-nums leading-none">
                  {total === undefined ? "—" : formatter.format(total)}
                </span>
              </div>
            </div>
            {items.length ? (
              <ul className="grid w-full min-w-0 gap-2.5 group-data-[container-wide=true]/distribution:flex-1">
                {items.slice(0, 4).map((item) => (
                  <li
                    key={item.id}
                    className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 text-xs"
                    title={`${item.label} · ${formatter.format(item.count)} ${t(`${key}.devices`)}`}
                  >
                    <span className="flex min-w-0 items-center gap-2">
                      <span
                        className="size-1.5 shrink-0 rounded-full"
                        style={{ backgroundColor: item.fill }}
                        aria-hidden="true"
                      />
                      <span className="truncate">{item.label}</span>
                    </span>
                    <span className="text-end font-mono text-xs font-medium tabular-nums">
                      {formatter.format(item.count)}
                    </span>
                  </li>
                ))}
              </ul>
            ) : (
              <span className="flex-1 text-center text-xs text-muted-foreground">
                {t(`${key}.empty`)}
              </span>
            )}
          </>
        )}
      </CardContent>
    </Card>
  )
}

export function ClientDistributionCards({
  data,
  loading,
  error,
  onRetry,
}: {
  data?: DeviceOverview
  loading: boolean
  error?: string
  onRetry: () => void
}) {
  const { t } = useTranslation()
  if (error) {
    return (
      <Card className="shrink-0">
        <CardContent>
          <TableLoadError error={error} onRetry={onRetry} />
        </CardContent>
      </Card>
    )
  }
  return (
    <div className="grid shrink-0 gap-4 lg:grid-cols-3">
      {dimensions.map((field) => {
        const items = (data?.distributions[field] ?? []).map(
          ({ value, count }) => ({
            id: JSON.stringify(value),
            label:
              value === null || value === "unknown"
                ? t(`${key}.unknown`)
                : field === "client_type"
                  ? t(`${key}.types.${value}`, { defaultValue: value })
                  : field === "platform" && Object.hasOwn(platformLabels, value)
                    ? platformLabels[value]
                    : value,
            count,
            fill: categoryColor(field, value),
          })
        )
        return (
          <DistributionCard
            key={field}
            title={t(`${key}.${field}`)}
            items={items}
            total={data?.total}
            loading={loading}
          />
        )
      })}
    </div>
  )
}
