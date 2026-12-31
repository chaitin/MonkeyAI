import { Fragment } from "react"
import { ChevronLeftIcon, ChevronRightIcon } from "lucide-react"
import { useTranslation } from "react-i18next"
import { PageSizeSelect } from "@/components/page-size-select"
import { Skeleton } from "@/components/ui/skeleton"
import { Button } from "@/components/ui/button"
import { pageNumbers } from "@/lib/pagination"

type PageControls =
  | { onPrevious: () => void; onNext: () => void; onPageChange?: never }
  | {
      onPrevious?: never
      onNext?: never
      onPageChange: (page: number) => void
      total: number
    }

export function TablePagination({
  page,
  pageSize,
  itemCount,
  summary,
  total,
  loading,
  error = false,
  hasNext,
  onPageSizeChange,
  pageSizeOptions,
  onPrevious,
  onNext,
  onPageChange,
}: {
  page: number
  pageSize: number
  itemCount: number
  summary?: string
  total?: number
  loading: boolean
  error?: boolean
  hasNext?: boolean
  onPageSizeChange?: (size: number) => void
  pageSizeOptions?: readonly string[]
} & PageControls) {
  const { t } = useTranslation()
  const pages =
    total === undefined ? undefined : Math.max(1, Math.ceil(total / pageSize))
  const from = itemCount ? (page - 1) * pageSize + 1 : 0
  const to = itemCount ? (page - 1) * pageSize + itemCount : 0
  const canNext = hasNext ?? (pages !== undefined && page < pages)
  const waiting = loading && !itemCount
  const pageIndicator = (
    <span className="text-sm text-muted-foreground">
      {waiting || pages === undefined
        ? t("pages.sessionReporting.clients.cursorPage", { page })
        : t("pages.operationLogs.pagination.page", { page, pages })}
    </span>
  )
  return (
    <div
      data-slot="table-pagination"
      aria-busy={loading}
      className="flex shrink-0 flex-wrap items-center justify-between gap-3 px-[var(--card-spacing)]"
    >
      <div className="flex flex-wrap items-center gap-3">
        {onPageSizeChange && (
          <PageSizeSelect
            value={pageSize}
            options={pageSizeOptions}
            onValueChange={(size) => {
              if (size !== pageSize) onPageSizeChange(size)
            }}
          />
        )}
        {waiting ? (
          <Skeleton aria-hidden="true" className="h-3 w-24 motion-reduce:animate-none" />
        ) : (
          <p className="text-sm text-muted-foreground">
            {summary ??
              (total === undefined
                ? t("pages.sessionReporting.clients.cursorSummary", { from, to })
                : t("pages.operationLogs.pagination.summary", {
                    from,
                    to,
                    total,
                  }))}
          </p>
        )}
        {onPageChange && pageIndicator}
      </div>
      <div className="flex flex-wrap items-center gap-2">
        {!onPageChange && pageIndicator}
        <Button
          type="button"
          variant="outline"
          size="icon-sm"
          disabled={loading || page <= 1}
          onClick={onPageChange ? () => onPageChange(page - 1) : onPrevious}
          aria-label={t("pages.operationLogs.pagination.previous")}
        >
          <ChevronLeftIcon className="[[dir=rtl]_&]:rotate-180" />
        </Button>
        {onPageChange &&
          pages &&
          pageNumbers(page, pages).map((number, index, numbers) => (
            <Fragment key={number}>
              {index > 0 && number > numbers[index - 1] + 1 && (
                <span aria-hidden>…</span>
              )}
              <Button
                type="button"
                variant={number === page ? "default" : "outline"}
                size="sm"
                className="min-w-8"
                disabled={loading || error}
                aria-current={number === page ? "page" : undefined}
                onClick={() => onPageChange(number)}
              >
                {number}
              </Button>
            </Fragment>
          ))}
        <Button
          type="button"
          variant="outline"
          size="icon-sm"
          disabled={loading || error || !canNext}
          onClick={onPageChange ? () => onPageChange(page + 1) : onNext}
          aria-label={t("pages.operationLogs.pagination.next")}
        >
          <ChevronRightIcon className="[[dir=rtl]_&]:rotate-180" />
        </Button>
      </div>
    </div>
  )
}
