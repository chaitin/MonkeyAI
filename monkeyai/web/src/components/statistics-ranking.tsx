import type { MouseEventHandler, ReactNode } from "react"
import { Link, type To } from "react-router-dom"
import { useTranslation } from "react-i18next"
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card"
import { cn } from "@/lib/utils"

type RankingItem = {
  id: string
  avatar: ReactNode
  name: string
  value: string
  fullValue: string
} & (
  | { to: To; onClick: MouseEventHandler<HTMLAnchorElement> }
  | { selected: boolean; onClick: () => void }
)

const row =
  "grid w-full grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-2 px-2 py-1.5 text-start text-sm sm:gap-3 lg:h-full lg:py-0"
const action = cn(
  row,
  "rounded-lg hover:bg-muted focus-visible:outline-ring aria-pressed:bg-accent"
)

function RankingAction({ item }: { item: RankingItem }) {
  const label = item.name + " · " + item.fullValue
  const content = (
    <>
      {item.avatar}
      <span title={item.name} className="truncate">
        {item.name}
      </span>
      <span title={item.fullValue} className="tabular-nums">
        {item.value}
      </span>
    </>
  )
  return "to" in item ? (
    <Link
      to={item.to}
      preventScrollReset
      onClick={item.onClick}
      aria-label={label}
      className={action}
    >
      {content}
    </Link>
  ) : (
    <button
      type="button"
      title={label}
      aria-label={label}
      aria-pressed={item.selected}
      onClick={item.onClick}
      className={action}
    >
      {content}
    </button>
  )
}

export function StatisticsRanking({
  title,
  subtitle,
  limit,
  items,
  emptyLabel = title,
  status,
}: {
  title: string
  subtitle: string
  limit: number
  items: RankingItem[]
  emptyLabel?: string
  status?: ReactNode
}) {
  const { t } = useTranslation()
  return (
    <Card
      size="default"
      role="region"
      aria-label={title}
      className="min-h-0 min-w-0 [--card-spacing:1rem]"
    >
      <CardHeader className="flex flex-row items-center gap-2">
        <CardTitle role="heading" aria-level={2} className="min-w-0 flex-1">
          {title}
        </CardTitle>
        <span className="text-end text-xs text-muted-foreground">
          {subtitle}
        </span>
      </CardHeader>
      <CardContent className="min-h-0 min-w-0 flex-1 gap-4">
        {status ?? (
          <ol
            aria-label={items.length ? title : emptyLabel}
            tabIndex={0}
            className="-m-2 max-h-80 divide-y divide-border/50 overflow-y-auto lg:grid lg:h-0 lg:max-h-none lg:min-h-80 lg:flex-1 lg:auto-rows-fr"
          >
            {Array.from({ length: limit }, (_, i) => {
              const item = items[i]
              return item ? (
                <li key={item.id}>
                  <RankingAction item={item} />
                </li>
              ) : (
                <li
                  key={`placeholder-${i}`}
                  aria-hidden="true"
                  className={cn(row, "text-muted-foreground")}
                >
                  <span className="size-6 rounded-full border border-dashed border-muted-foreground/40" />
                  <span>{t("usageDepth.vacant")}</span>
                  <span className="text-xs">—</span>
                </li>
              )
            })}
          </ol>
        )}
      </CardContent>
    </Card>
  )
}
