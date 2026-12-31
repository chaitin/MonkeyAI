import { useTranslation } from "react-i18next"
import { Card, CardContent, CardHeader } from "@/components/ui/card"
import { Skeleton } from "@/components/ui/skeleton"
import { cn } from "@/lib/utils"

type Layout = "table" | "list" | "cards" | "form" | "text"

export function ContentSkeleton({
  layout = "list",
  count = layout === "cards" ? 6 : layout === "table" ? 5 : 3,
  label,
  className,
}: {
  layout?: Layout
  count?: number
  label?: string
  className?: string
}) {
  const { t } = useTranslation()
  return (
    <div
      role="status"
      aria-label={label ?? t("resources.tableLoading")}
      className={cn(
        "w-full min-w-0 motion-safe:animate-pulse [&_[data-slot=skeleton]]:animate-none",
        className
      )}
    >
      <div
        aria-hidden="true"
        className={cn(
          layout === "cards" && "grid gap-4 sm:grid-cols-2 xl:grid-cols-3",
          layout === "form" && "space-y-4",
          layout === "text" && "space-y-3",
          layout === "table" && "divide-y divide-border/50"
        )}
      >
        {Array.from({ length: count }, (_, i) => {
          if (layout === "cards")
            return (
              <Card key={i} className="min-w-0">
                <CardHeader className="flex items-center gap-3">
                  <Skeleton className="size-10 shrink-0" />
                  <Skeleton className="h-4 w-1/2" />
                </CardHeader>
                <CardContent>
                  <Skeleton className="h-3 w-full" />
                  <Skeleton className="h-3 w-2/3" />
                  <Skeleton className="mt-2 h-5 w-20" />
                </CardContent>
              </Card>
            )
          if (layout === "form")
            return (
              <div key={i} className="space-y-2">
                <Skeleton className="h-3 w-1/3" />
                <Skeleton className="h-9 w-full" />
              </div>
            )
          if (layout === "text")
            return (
              <Skeleton
                key={i}
                className={cn("h-3", i === count - 1 ? "w-2/3" : "w-full")}
              />
            )
          return (
            <div
              key={i}
              className="flex h-12 items-center justify-between gap-4"
            >
              <div className="w-1/3">
                <Skeleton className={cn("h-3", i % 2 ? "w-3/4" : "w-full")} />
              </div>
              {layout === "table" && (
                <>
                  <Skeleton className="h-3 w-1/5" />
                  <Skeleton className="hidden h-3 w-1/6 sm:block" />
                </>
              )}
              <Skeleton className="h-4 w-16 max-w-[25%]" />
            </div>
          )
        })}
      </div>
    </div>
  )
}
