import { useCallback, useEffect, useMemo, useRef, useState } from "react"
import {
  Add01Icon,
  Cancel01Icon,
  MoreHorizontalIcon,
} from "@hugeicons/core-free-icons"
import { HugeiconsIcon } from "@hugeicons/react"
import { useTranslation } from "react-i18next"
import { Navigate } from "react-router-dom"

import {
  NotificationDialog,
  type NotificationAction,
} from "@/components/notification-dialog"
import { TableLoading } from "@/components/table-loading"
import { TableLoadError } from "@/components/table-load-error"
import { TablePagination } from "@/components/table-pagination"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardContent } from "@/components/ui/card"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { UserSearch } from "@/components/user-search"
import { useAuth } from "@/hooks/use-auth"
import { useNotificationQuery } from "@/hooks/use-notification-query"
import { useTableQuery } from "@/hooks/use-table-query"
import { api } from "@/lib/api"
import { TABLE_DATE_TIME_OPTIONS } from "@/lib/date-time"
import {
  notificationKinds,
  notificationPageSizes,
  notificationsPath,
  type NotificationPage,
  type NotificationSummary,
} from "@/lib/notifications"
import { DEFAULT_CONSOLE_PATH } from "@/lib/routes"
import { translateMessage } from "@/lib/ui-message"

const filterKeys = ["keyword", "kind", "recipient_id"] as const

const kindVariants = {
  announcement: "blue",
  approval: "amber",
  feedback: "violet",
} as const satisfies Record<NotificationSummary["kind"], string>

export function NotificationsPage() {
  const { user } = useAuth()
  return user?.role === "admin" ? (
    <Notifications />
  ) : (
    <Navigate to={DEFAULT_CONSOLE_PATH} replace />
  )
}

function Notifications() {
  const { i18n, t } = useTranslation()
  const { filters, filterQuery, page, pageSize, setPage, setPageSize, commit } =
    useTableQuery(filterKeys, 20, notificationPageSizes)
  const [action, setAction] = useState<NotificationAction>()
  const formatter = useMemo(
    () =>
      new Intl.DateTimeFormat(
        i18n.resolvedLanguage ?? i18n.language,
        TABLE_DATE_TIME_OPTIONS
      ),
    [i18n.resolvedLanguage, i18n.language]
  )

  const params = new URLSearchParams(filterQuery)
  params.set("page", String(page))
  params.set("page_size", String(pageSize))
  const path = `${notificationsPath}/list?${params}`
  const load = useCallback(
    (signal: AbortSignal) =>
      api<NotificationPage<NotificationSummary>>(path, { signal }),
    [path]
  )
  const { data, loading, error, refresh } = useNotificationQuery(load)
  const rows = data?.items ?? []

  useEffect(() => {
    if (!data) return
    const lastPage = Math.max(1, Math.ceil(data.total / pageSize))
    if (page > lastPage) setPage(lastPage, { replace: true })
  }, [data, page, pageSize, setPage])

  const formRef = useRef<HTMLFormElement>(null)
  function applyFilters(
    changes: { kind?: string; recipient_id?: string } = {}
  ) {
    if (!formRef.current) return
    const form = new FormData(formRef.current)
    const keyword = String(form.get("keyword") ?? "").trim()
    if (!commit({ ...filters, keyword, ...changes })) refresh()
  }

  function renderKind(kind: NotificationSummary["kind"] | "all") {
    const label = t(`pages.notifications.kinds.${kind}`)
    if (kind === "all") return label
    return (
      <Badge variant={kindVariants[kind] ?? "outline"} className="max-w-full">
        <span className="truncate">{label}</span>
      </Badge>
    )
  }

  const sources = (["all", ...notificationKinds] as const).map((value) => ({
    value,
    label: renderKind(value),
  }))

  return (
    <section className="flex min-h-0 flex-1 flex-col p-4 pt-px md:h-[calc(100vh-5rem)] md:flex-none md:overflow-hidden">
      <Card className="min-h-0 flex-1">
        <CardContent className="min-h-0 flex-1 gap-4 px-0">
          <form
            ref={formRef}
            className="flex flex-wrap items-center gap-2 px-[var(--card-spacing)]"
            onSubmit={(event) => {
              event.preventDefault()
              applyFilters()
            }}
          >
            <Input
              key={`keyword-${filters.keyword}`}
              type="search"
              name="keyword"
              className="w-full sm:w-64"
              defaultValue={filters.keyword}
              onKeyDown={(event) => {
                if (
                  event.key === "Enter" &&
                  !event.nativeEvent.isComposing &&
                  event.nativeEvent.keyCode !== 229
                ) {
                  event.preventDefault()
                  event.currentTarget.form?.requestSubmit()
                }
              }}
              placeholder={t("pages.notifications.search")}
              aria-label={t("pages.notifications.search")}
            />
            <Select
              items={sources}
              value={filters.kind ?? "all"}
              onValueChange={(kind) => {
                if (kind !== null)
                  applyFilters({ kind: kind === "all" ? "" : kind })
              }}
            >
              <SelectTrigger
                className="min-w-32 max-w-full"
                aria-label={t("pages.notifications.source")}
              >
                <SelectValue className="min-w-0 truncate" />
              </SelectTrigger>
              <SelectContent
                alignItemWithTrigger={false}
                className="w-max max-w-[calc(100vw-2rem)]"
              >
                <SelectGroup>
                  {sources.map(({ value, label }) => (
                    <SelectItem key={value} value={value}>
                      {label}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
            <UserSearch
              className="ms-0 w-52"
              userID={filters.recipient_id ?? ""}
              query=""
              placeholder={t("pages.notifications.recipientFilter")}
              searchPlaceholder={t(
                "pages.sessionReporting.memberAnalysis.searchMembers"
              )}
              searchInPopup
              selectionOnly
              onChange={({ userID }) => applyFilters({ recipient_id: userID })}
            />
            {filters.recipient_id && (
              <Button
                type="button"
                variant="ghost"
                size="icon-sm"
                aria-label={t("pages.billingDetails.filters.clearUser")}
                onClick={() => applyFilters({ recipient_id: "" })}
              >
                <HugeiconsIcon icon={Cancel01Icon} />
              </Button>
            )}
            <Button
              type="button"
              className="ms-auto"
              onClick={() => setAction({ type: "create" })}
            >
              <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" />
              {t("pages.notifications.create")}
            </Button>
          </form>
          <div className="min-h-0 flex-1 overflow-auto [&_[data-slot=table-container]]:h-full">
            <Table
              aria-label={t("pages.notifications.title")}
              aria-busy={loading}
              className={!rows.length ? "h-full" : undefined}
            >
              <TableHeader className="sticky top-0 z-10">
                <TableRow>
                  <TableHead className="ps-[var(--card-spacing)]">
                    {t("pages.notifications.subject")}
                  </TableHead>
                  <TableHead>{t("pages.notifications.source")}</TableHead>
                  <TableHead>{t("pages.notifications.count")}</TableHead>
                  <TableHead>{t("pages.notifications.publisher")}</TableHead>
                  <TableHead>{t("pages.notifications.publishedAt")}</TableHead>
                  <TableHead className="pe-[var(--card-spacing)]">
                    {t("pages.operationLogs.columns.operations")}
                  </TableHead>
                </TableRow>
              </TableHeader>
              <TableBody className={!rows.length ? "h-full" : undefined}>
                {rows.map((item) => (
                  <TableRow
                    key={item.id}
                    className="cursor-pointer"
                    onClick={() => setAction({ type: "detail", item })}
                  >
                    <TableCell className="ps-[var(--card-spacing)]">
                      <Button
                        variant="link"
                        className="max-w-80 justify-start px-0"
                        title={item.title}
                        onClick={() => setAction({ type: "detail", item })}
                      >
                        <span className="truncate">{item.title}</span>
                      </Button>
                    </TableCell>
                    <TableCell>{renderKind(item.kind)}</TableCell>
                    <TableCell>
                      {item.read_count ?? 0} / {item.recipient_count}
                    </TableCell>
                    <TableCell
                      className="max-w-56 truncate"
                      title={item.actor_name || item.actor_id}
                    >
                      {item.actor_name || item.actor_id}
                    </TableCell>
                    <TableCell>
                      {formatter.format(new Date(item.created_at))}
                    </TableCell>
                    <TableCell
                      className="cursor-default pe-[var(--card-spacing)]"
                      onClick={(event) => event.stopPropagation()}
                    >
                      <DropdownMenu>
                        <DropdownMenuTrigger
                          render={
                            <Button
                              variant="ghost"
                              size="icon-sm"
                              aria-label={t("common.more")}
                            />
                          }
                        >
                          <HugeiconsIcon icon={MoreHorizontalIcon} />
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end" className="w-max">
                          <DropdownMenuGroup>
                            <DropdownMenuItem
                              onClick={() =>
                                setAction({ type: "detail", item })
                              }
                            >
                              {t("pages.notifications.details")}
                            </DropdownMenuItem>
                            <DropdownMenuItem
                              onClick={() => setAction({ type: "edit", item })}
                            >
                              {t("pages.experts.edit")}
                            </DropdownMenuItem>
                            <DropdownMenuItem
                              variant="destructive"
                              onClick={() =>
                                setAction({ type: "delete", item })
                              }
                            >
                              {t("pages.experts.delete")}
                            </DropdownMenuItem>
                          </DropdownMenuGroup>
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </TableCell>
                  </TableRow>
                ))}
                {!rows.length && (
                  <TableRow className="h-full">
                    <TableCell
                      colSpan={6}
                      className="h-full py-12 text-center text-muted-foreground"
                    >
                      {loading ? (
                        <TableLoading />
                      ) : error ? (
                        <TableLoadError
                          error={translateMessage(t, error)}
                          onRetry={refresh}
                        />
                      ) : (
                        t("pages.notifications.empty")
                      )}
                    </TableCell>
                  </TableRow>
                )}
              </TableBody>
            </Table>
          </div>
          <TablePagination
            page={page}
            pageSize={pageSize}
            itemCount={rows.length}
            total={data?.total ?? 0}
            loading={loading}
            error={Boolean(error)}
            pageSizeOptions={notificationPageSizes}
            onPageSizeChange={setPageSize}
            onPageChange={setPage}
          />
        </CardContent>
      </Card>
      {action && (
        <NotificationDialog
          action={action}
          onClose={() => setAction(undefined)}
          onSaved={() => {
            setAction(undefined)
            if (action.type === "create" && page !== 1) setPage(1)
            else refresh()
          }}
        />
      )}
    </section>
  )
}
