import { StatSkeleton } from "@/components/statistics-skeleton"
import type { ReactNode } from "react"
import { Link } from "react-router-dom"
import { useTranslation } from "react-i18next"
import { ChevronRight, type LucideIcon } from "lucide-react"
import {
  Card,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import { cn } from "@/lib/utils"

export function StatisticsMetricCard({
  icon: Icon,
  label,
  value,
  valueLabel,
  secondary,
  period,
  hint,
  comparison,
  loading = false,
  to,
  valueClassName,
  accessibleLabel = label,
}: {
  icon: LucideIcon
  label: string
  value: string | number
  valueLabel?: string
  secondary?: {
    label: string
    value: string
    hint?: string
    valueClassName?: string
  }
  period?: string
  hint?: string
  comparison?: ReactNode
  loading?: boolean
  to?: string
  valueClassName?: string
  accessibleLabel?: string
}) {
  const { t, i18n } = useTranslation()
  const Heading = secondary ? CardTitle : CardDescription
  const count =
    typeof value === "number"
      ? value.toLocaleString(i18n.resolvedLanguage ?? i18n.language)
      : undefined
  const displayValue = count ?? value
  const amount = loading ? (
    <StatSkeleton shape="metric" label={t("statistics.loading")} />
  ) : (
    <strong
      title={hint ?? count}
      className={cn("block text-2xl font-medium tabular-nums", valueClassName)}
    >
      {to ? (
        <Link
          to={to}
          aria-label={label}
          className="rounded-sm after:absolute after:inset-0 after:rounded-2xl hover:underline focus-visible:outline-ring"
        >
          {displayValue}
        </Link>
      ) : (
        displayValue
      )}
    </strong>
  )
  return (
    <Card
      size={secondary ? "default" : "sm"}
      role="group"
      aria-label={accessibleLabel}
      aria-busy={loading}
      className={cn("relative min-w-0", secondary && "[--card-spacing:1rem]")}
    >
      <CardHeader
        className={cn(
          "[overflow-wrap:anywhere]",
          secondary ? "gap-3" : "gap-4"
        )}
      >
        <Heading className="flex flex-wrap items-center gap-x-2">
          <span className="inline-flex min-w-0 items-center gap-2">
            <Icon
              className="size-4 shrink-0 text-muted-foreground"
              aria-hidden="true"
            />
            <span>{label}</span>
          </span>
          {period && <span className="ms-auto text-end text-xs">{period}</span>}
          {to && (
            <ChevronRight
              aria-hidden="true"
              className={cn("size-4 rtl:rotate-180", !period && "ms-auto")}
            />
          )}
        </Heading>
        {secondary ? (
          <dl className="flex flex-wrap gap-x-4 gap-y-3 break-words">
            <div className="flex max-w-full flex-1 flex-col justify-end gap-1">
              <dt className="text-xs text-muted-foreground">{valueLabel}</dt>
              <dd>{amount}</dd>
            </div>
            <div className="flex max-w-full flex-1 flex-col justify-end gap-1">
              <dt className="text-xs text-muted-foreground">
                {secondary.label}
              </dt>
              <dd
                title={secondary.hint}
                className={cn(
                  "text-2xl font-medium tabular-nums",
                  secondary.valueClassName
                )}
              >
                {loading ? <StatSkeleton shape="metric" /> : secondary.value}
              </dd>
            </div>
          </dl>
        ) : (
          <CardTitle className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
            {amount}
            {!loading && comparison}
          </CardTitle>
        )}
      </CardHeader>
    </Card>
  )
}
