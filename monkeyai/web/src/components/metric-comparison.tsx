import { Badge } from "@/components/ui/badge"
import { cn } from "@/lib/utils"
import { useTranslation } from "react-i18next"

export function MetricComparison<T extends number | bigint>({
  value,
  prior,
  observed = true,
}: {
  value: T
  prior?: T | null
  observed?: boolean
}) {
  const { t, i18n } = useTranslation()
  if (!observed || prior == null)
    return (
      <span className="ms-auto text-end text-xs font-normal text-muted-foreground">
        {t("analytics.noComparison")}
      </span>
    )
  const direction = value === prior ? 0 : value > prior ? 1 : -1
  const delta =
    typeof value === "bigint" && typeof prior === "bigint"
      ? Number(value - prior)
      : Number(value) - Number(prior)
  const percent = prior ? Math.abs(delta / Number(prior)) : 0
  const format = (v: number) =>
    v.toLocaleString(i18n.language, {
      style: "percent",
      maximumFractionDigits: 1,
    })
  const change = !direction
    ? t("analytics.unchanged")
    : !prior
      ? value > 0
        ? t("pages.realtimeStatus.comparison.new")
        : t("analytics.negative")
      : percent < 0.001
        ? t("analytics.below", { value: format(0.001) })
        : format(percent)
  return (
    <Badge
      variant={direction < 0 ? "destructive" : "secondary"}
      className={cn(
        "ms-auto tabular-nums",
        direction > 0 && "bg-success/10 text-success"
      )}
    >
      {direction !== 0 && (
        <>
          <span aria-hidden="true">{direction > 0 ? "↗" : "↘"}</span>
          <span className="sr-only">
            {direction > 0 ? t("analytics.up") : t("analytics.down")}
          </span>
        </>
      )}
      {change}
    </Badge>
  )
}
