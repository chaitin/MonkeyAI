import { FolderIcon, UserRoundIcon } from "lucide-react"
import { useCallback, useState } from "react"
import { useTranslation } from "react-i18next"

import { Badge } from "@/components/ui/badge"
import { CardFooter } from "@/components/ui/card"
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from "@/components/ui/popover"
import { ScrollArea } from "@/components/ui/scroll-area"
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip"
import type { AccessSubject } from "@/lib/resources"
import { cn } from "@/lib/utils"

let textMetrics: CanvasRenderingContext2D | null

function usePreviewLimits(
  groups: AccessSubject[],
  members: AccessSubject[],
  separator: string
) {
  const [limits, setLimits] = useState({ group: 1, member: 1 })
  const measure = useCallback(
    (row: HTMLSpanElement | null) => {
      if (!row || (groups.length <= 1 && members.length <= 1)) return
      const context = (textMetrics ??= document
        .createElement("canvas")
        .getContext("2d"))
      if (!context) return
      const update = () => {
        const icon = row.querySelector("svg")
        if (!icon?.parentElement) return
        const style = getComputedStyle(row)
        context.font = `${style.fontWeight} ${style.fontSize} ${style.fontFamily}`
        const gap = parseFloat(getComputedStyle(icon.parentElement).columnGap)
        const inset = icon.getBoundingClientRect().width + gap
        const both = groups.length > 0 && members.length > 0
        const width =
          row.getBoundingClientRect().width -
          (both ? 2 * inset + parseFloat(style.columnGap) : inset)

        const fit = (items: AccessSubject[], space: number) => {
          let text = ""
          let used = 0
          let count = 0
          for (const { name } of items.slice(0, 3)) {
            text += (count ? separator : "") + name
            const more = items.length - count - 1
            const size =
              context.measureText(text).width +
              (more ? gap + context.measureText("+" + more).width : 0)
            if (count && size > space) break
            used = Math.min(size, space)
            count++
          }
          return { count: Math.max(count, 1), used }
        }

        // 两类先平分空间，再把一侧用不完的宽度交给另一侧。
        const groupSpace = both ? width / 2 : width
        const groupPreview = fit(groups, groupSpace)
        const memberPreview = fit(members, width - groupPreview.used)
        const group =
          both && memberPreview.used < width / 2
            ? fit(groups, width - memberPreview.used).count
            : groupPreview.count
        const member = memberPreview.count
        setLimits((prev) =>
          prev.group === group && prev.member === member
            ? prev
            : { group, member }
        )
      }
      const observer = new ResizeObserver(update)
      observer.observe(row)
      document.fonts.addEventListener("loadingdone", update)
      return () => {
        observer.disconnect()
        document.fonts.removeEventListener("loadingdone", update)
      }
    },
    [groups, members, separator]
  )
  return { limits, measure }
}

function ResourceAccess({
  groups,
  members,
  selectable,
}: {
  groups: AccessSubject[]
  members: AccessSubject[]
  selectable: boolean
}) {
  const { t, i18n } = useTranslation()
  const [detailsOpen, setDetailsOpen] = useState(false)
  const separator = i18n.language.startsWith("zh") ? "、" : ", "
  const { limits, measure } = usePreviewLimits(groups, members, separator)
  const sections = [
    {
      kind: "group",
      title: t("pages.membersAndGroups.groupsTitle"),
      icon: FolderIcon,
      items: groups,
      limit: limits.group,
    },
    {
      kind: "member",
      title: t("pages.membersAndGroups.membersTitle"),
      icon: UserRoundIcon,
      items: members,
      limit: limits.member,
    },
  ]
    .filter(({ items }) => items.length)
    .map((section) => ({
      ...section,
      preview: section.items.slice(0, section.limit),
      remaining: section.items.length - section.limit,
    }))
  const summary = (
    <span
      ref={measure}
      className="grid min-w-0 flex-1 auto-cols-[minmax(0,max-content)] grid-flow-col items-center gap-3 whitespace-nowrap"
    >
      {sections.map(({ kind, title, icon: Icon, preview, remaining }) => (
        <span key={kind} className="flex min-w-0 items-center gap-1">
          <Icon aria-hidden="true" className="size-4 shrink-0" />
          <span className="sr-only">{title}</span>
          <bdi className="truncate">
            {preview.map(({ name }) => name).join(separator)}
          </bdi>
          {remaining > 0 && (
            <bdi className="shrink-0 tabular-nums">+{remaining}</bdi>
          )}
        </span>
      ))}
    </span>
  )
  if (selectable) return summary

  const scope = [...groups, ...members].map(({ name }) => name).join(separator)
  return (
    <Popover onOpenChange={setDetailsOpen}>
      <Tooltip disabled={detailsOpen} disableHoverablePopup>
        <PopoverTrigger
          render={<TooltipTrigger />}
          className="flex min-w-0 flex-1 cursor-pointer rounded-sm hover:text-foreground focus-visible:outline-ring aria-expanded:text-foreground"
        >
          <span className="sr-only">{t("pages.models.authorizedScope")}</span>
          {summary}
        </PopoverTrigger>
        <TooltipContent
          align="start"
          className="max-w-[min(20rem,calc(100vw-2rem))] [overflow-wrap:anywhere]"
        >
          <span className="line-clamp-6">
            {t("resources.authorizationTooltip", { scope })}
          </span>
        </TooltipContent>
      </Tooltip>
      <PopoverContent align="start" className="max-w-[calc(100vw-2rem)] gap-3">
        <PopoverTitle>{t("pages.models.authorizedScope")}</PopoverTitle>
        <ScrollArea className="[&_[data-slot=scroll-area-viewport]]:h-auto [&_[data-slot=scroll-area-viewport]]:max-h-60">
          <div className="divide-y pe-2">
            {sections.map(({ kind, title, items }) => (
              <section
                key={kind}
                className="space-y-2 py-3 first:pt-0 last:pb-0"
              >
                <h4 className="text-xs text-muted-foreground">
                  {title} {items.length}
                </h4>
                <ul className="flex flex-wrap gap-x-3 gap-y-1 [overflow-wrap:anywhere]">
                  {items.map(({ id, name }) => (
                    <li key={id}>
                      <bdi>{name}</bdi>
                    </li>
                  ))}
                </ul>
              </section>
            ))}
          </div>
        </ScrollArea>
      </PopoverContent>
    </Popover>
  )
}

export function ResourceCardFooter({
  disabled,
  groups,
  members: grantedMembers,
  owner,
  selectable = false,
}: {
  disabled: boolean
  groups: AccessSubject[]
  members: AccessSubject[]
  owner?: AccessSubject
  selectable?: boolean
}) {
  const { t } = useTranslation()
  const members = owner?.id
    ? [owner, ...grantedMembers.filter(({ id }) => id !== owner.id)]
    : grantedMembers
  const hasAccess = groups.length > 0 || members.length > 0

  return (
    <CardFooter
      className={cn(
        "mx-[var(--card-spacing)] mt-auto min-w-0 gap-3 border-t px-0 text-xs leading-5 text-muted-foreground",
        disabled && "border-gray-300 dark:border-gray-700"
      )}
    >
      {hasAccess ? (
        <ResourceAccess
          groups={groups}
          members={members}
          selectable={selectable}
        />
      ) : (
        <span className="truncate">{t("resources.authorizationEmpty")}</span>
      )}
      {disabled && (
        <Badge variant="outline" className="ms-auto">
          {t("resources.batch.disabled")}
        </Badge>
      )}
    </CardFooter>
  )
}
