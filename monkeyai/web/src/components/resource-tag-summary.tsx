import { Children, type ReactNode } from "react"
import { useTranslation } from "react-i18next"

import { Badge } from "@/components/ui/badge"
import { CardContent } from "@/components/ui/card"
import {
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
} from "@/components/ui/popover"
import { ScrollArea } from "@/components/ui/scroll-area"
import { useSkillTags } from "@/hooks/use-skill-tags"
import { cn } from "@/lib/utils"

function TagOverflow({
  title,
  items,
  limit,
  selectable,
}: {
  title: string
  items: string[]
  limit: number
  selectable: boolean
}) {
  const count = <bdi>+{items.length - limit}</bdi>
  if (selectable) return <Badge variant="secondary">{count}</Badge>

  return (
    <Popover>
      <Badge
        variant="secondary"
        render={<PopoverTrigger />}
        className="cursor-pointer"
      >
        <span className="sr-only">{title}</span>
        {count}
      </Badge>
      <PopoverContent align="start" className="max-w-[calc(100vw-2rem)] gap-2">
        <PopoverTitle>{title}</PopoverTitle>
        <ScrollArea className="[&_[data-slot=scroll-area-viewport]]:h-auto [&_[data-slot=scroll-area-viewport]]:max-h-60">
          <ul className="space-y-1.5 pe-3 [overflow-wrap:anywhere]">
            {items.map((name, index) => (
              <li key={index}>
                <bdi>{name}</bdi>
              </li>
            ))}
          </ul>
        </ScrollArea>
      </PopoverContent>
    </Popover>
  )
}

type Feature = { label: string; color?: string }

type Props = {
  tagIds: string[]
  children?: ReactNode
  features?: Feature[]
  disabled?: boolean
  selectable?: boolean
  card?: boolean
}

export function ResourceTagSummary({
  tagIds,
  children,
  features = [],
  disabled = false,
  selectable = false,
  card = false,
}: Props) {
  const { t } = useTranslation()
  const { tags } = useSkillTags()
  const selectedTags = tags.filter((tag) => tagIds.includes(tag.id))
  const leadingCount = Children.toArray(children).length
  if (!selectedTags.length && !features.length && !leadingCount) {
    return card ? null : (
      <span className="text-muted-foreground">{t("pages.skills.noTags")}</span>
    )
  }
  const featureLimit = card ? Math.max(0, 3 - leadingCount) : features.length
  const tagLimit = card
    ? Math.max(0, featureLimit - features.length)
    : selectedTags.length
  const badges = (
    <div className="flex min-w-0 flex-wrap items-center gap-2">
      {children}
      {features.slice(0, featureLimit).map(({ label, color }) => (
        <Badge
          key={label}
          variant="outline"
          className={cn(
            "max-w-full",
            disabled ? "text-muted-foreground" : color
          )}
          title={label}
        >
          <span className="truncate">{label}</span>
        </Badge>
      ))}
      {selectedTags.slice(0, tagLimit).map((tag) => (
        <Badge
          key={tag.id}
          variant="outline"
          className={cn("max-w-full", disabled && "text-muted-foreground")}
          title={tag.name}
        >
          <bdi className="truncate">{tag.name}</bdi>
        </Badge>
      ))}
      {(features.length > featureLimit || selectedTags.length > tagLimit) && (
        <TagOverflow
          title={t("pages.skills.tags")}
          items={[
            ...features.slice(featureLimit).map(({ label }) => label),
            ...selectedTags.map((tag) => tag.name),
          ]}
          limit={tagLimit}
          selectable={selectable}
        />
      )}
    </div>
  )
  return card ? <CardContent>{badges}</CardContent> : badges
}
