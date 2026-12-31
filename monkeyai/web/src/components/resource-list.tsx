import { useId, useState, type ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { ChevronLeftIcon, ChevronRightIcon } from "lucide-react"
import {
  type useResourceList,
  type ResourceType,
} from "@/hooks/use-resource-list"
import { ResourceNotice } from "@/components/resource-notice"
import { SkillTagSelect } from "@/components/skill-tag-select"
import { useSkillTags } from "@/hooks/use-skill-tags"
import { ContentSkeleton } from "@/components/content-skeleton"
import { PageSizeSelect } from "@/components/page-size-select"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { ScrollArea } from "@/components/ui/scroll-area"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { cn } from "@/lib/utils"

type Props = {
  page: Omit<ReturnType<typeof useResourceList<unknown>>, "run">
  typeLabel: string
  systemLabel: string
  userLabel: string
  searchPlaceholder?: string
  searchClassName?: string
  error?: string
  pending?: boolean
  actions?: ReactNode
  showUserActions?: boolean
  children: ReactNode
}

export function ResourceList({
  page,
  typeLabel,
  systemLabel,
  userLabel,
  searchPlaceholder,
  searchClassName,
  error = "",
  pending = false,
  actions,
  showUserActions = false,
  children,
}: Props) {
  const { t } = useTranslation()
  const { tags } = useSkillTags()
  const tagFilterId = useId()
  const [filterOpen, setFilterOpen] = useState(false)
  const busy = page.pending || pending
  const statuses = [
    { value: "all", label: t("resources.statusFilter.all") },
    { value: "enabled", label: t("resources.statusFilter.enabled") },
    { value: "disabled", label: t("resources.statusFilter.disabled") },
  ] as const
  const placeholder = searchPlaceholder ?? t("resources.ruleSearchPlaceholder")
  return (
    <>
      <Tabs
        className="-mx-4 -mb-1 -mt-px min-h-0 flex-1 gap-4 overflow-hidden py-1"
        value={page.type}
        onValueChange={(value) => page.setType(value as ResourceType)}
      >
        <div className="mx-4 flex shrink-0 flex-wrap items-center gap-3">
          <TabsList className="shrink-0" aria-label={typeLabel}>
            <TabsTrigger value="system" disabled={busy}>
              {systemLabel}
            </TabsTrigger>
            <TabsTrigger value="user" disabled={busy}>
              {userLabel}
            </TabsTrigger>
          </TabsList>
          <div className="order-2 grid min-w-0 basis-full grid-cols-2 items-center gap-2 sm:order-none sm:flex sm:basis-auto">
            <form
              className={cn("col-span-2 min-w-0 sm:w-36 sm:flex-none", searchClassName)}
              onSubmit={page.handleSearch}
            >
              <Input
                type="search"
                value={page.searchDraft}
                onChange={(event) => page.setSearchDraft(event.target.value)}
                placeholder={placeholder}
                aria-label={placeholder}
                disabled={busy}
              />
            </form>
            <div className="min-w-0 shrink-0 sm:w-36">
              <SkillTagSelect
                id={tagFilterId}
                filterMode
                disabled={busy}
                open={filterOpen}
                options={tags}
                placeholder={t("resources.tagFilter")}
                value={page.filters.tagIds}
                onOpenChange={setFilterOpen}
                onValueChange={(tagIds) => page.setFilters({ tagIds })}
              />
            </div>
            <Select
              items={statuses}
              disabled={busy}
              value={page.filters.status}
              onValueChange={(status) => {
                if (status && status !== page.filters.status) page.setFilters({ status })
              }}
            >
              <SelectTrigger
                aria-label={t("resources.statusFilter.label")}
                className="w-full min-w-0 sm:w-auto sm:min-w-28"
              >
                <SelectValue className="truncate" />
              </SelectTrigger>
              <SelectContent>
                {statuses.map(({ value, label }) => (
                  <SelectItem key={value} value={value}>
                    {label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {(page.type === "system" || showUserActions) && actions}
        </div>
        <TabsContent
          key={page.type}
          value={page.type}
          className="min-h-0 overflow-hidden"
        >
          <ScrollArea
            key={page.listKey}
            className="h-full"
          >
            <div className="mx-4 flex flex-col gap-4 p-px">
              <ResourceNotice error={page.error || error} pending={busy} />
              {page.error && (
                <Button
                  className="self-start"
                  type="button"
                  variant="outline"
                  onClick={page.reload}
                >
                  {t("statistics.retry")}
                </Button>
              )}
              {!page.loading && !page.error && page.items.length === 0 && (
                <p className="py-12 text-center text-sm text-muted-foreground">
                  {t("statistics.empty")}
                </p>
              )}
              {page.loading && !page.error ? (
                <ContentSkeleton layout="cards" />
              ) : (
                children
              )}
            </div>
          </ScrollArea>
        </TabsContent>
      </Tabs>
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-3">
        <PageSizeSelect
          value={page.pageSize}
          onValueChange={page.setPageSize}
          disabled={busy}
        />
        <div className="flex items-center gap-2">
          <span className="text-sm text-muted-foreground" aria-live="polite">
            {t("pages.sessionReporting.clients.cursorPage", {
              page: page.page,
            })}
          </span>
          <Button
            type="button"
            variant="outline"
            size="icon-sm"
            disabled={page.loading || busy || page.page === 1}
            onClick={() => page.previousPage()}
            aria-label={t("pages.operationLogs.pagination.previous")}
          >
            <ChevronLeftIcon className="[[dir=rtl]_&]:rotate-180" />
          </Button>
          <Button
            type="button"
            variant="outline"
            size="icon-sm"
            disabled={page.loading || busy || !page.nextCursor}
            onClick={page.nextPage}
            aria-label={t("pages.operationLogs.pagination.next")}
          >
            <ChevronRightIcon className="[[dir=rtl]_&]:rotate-180" />
          </Button>
        </div>
      </div>
    </>
  )
}
