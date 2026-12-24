import { FolderIcon, UserRoundIcon } from "lucide-react"
import { useState } from "react"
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
  const previewLimit = groups.length && members.length ? 1 : 3
  const sections = [
    {
      kind: "group",
      title: t("pages.membersAndGroups.groupsTitle"),
      icon: FolderIcon,
      items: groups,
    },
    {
      kind: "member",
      title: t("pages.membersAndGroups.membersTitle"),
      icon: UserRoundIcon,
      items: members,
    },
  ]
    .filter(({ items }) => items.length)
    .map((section) => ({
      ...section,
      preview: section.items.slice(0, previewLimit),
      remaining: Math.max(0, section.items.length - previewLimit),
    }))
  const separator = i18n.language.startsWith("zh") ? "、" : ", "
  const summary = sections.map(
    ({ kind, title, icon: Icon, preview, remaining }) => (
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
    )
  )
  const className =
    "grid min-w-0 grid-flow-col items-center gap-3 whitespace-nowrap"
  if (selectable) return <span className={className}>{summary}</span>

  const scope = [...groups, ...members].map(({ name }) => name).join(separator)
  return (
    <Popover onOpenChange={setDetailsOpen}>
      <Tooltip disabled={detailsOpen} disableHoverablePopup>
        <PopoverTrigger
          render={<TooltipTrigger />}
          className={cn(
            className,
            "cursor-pointer rounded-sm hover:text-foreground focus-visible:outline-ring aria-expanded:text-foreground"
          )}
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
    <CardFooter className="row-start-3 mt-auto min-w-0 gap-3 border-t text-xs leading-5 text-muted-foreground sm:supports-[grid-template-rows:subgrid]:mt-0">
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
