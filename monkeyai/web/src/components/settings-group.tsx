import { useId, type ReactNode } from "react"
import { Card, CardContent } from "@/components/ui/card"
import {
  Item,
  ItemActions,
  ItemContent,
  ItemDescription,
  ItemTitle,
} from "@/components/ui/item"
import { cn } from "@/lib/utils"

export function SettingsGroup({
  title,
  description,
  actions,
  children,
  className,
  id,
}: {
  title: string
  description?: ReactNode
  actions?: ReactNode
  children: ReactNode
  className?: string
  id?: string
}) {
  const heading = useId()
  return (
    <section
      id={id}
      data-slot="settings-group"
      aria-labelledby={heading}
      className={cn("flex min-w-0 flex-col gap-2", className)}
    >
      <Item size="sm" className="shrink-0 border-0 p-0">
        <ItemContent className="min-w-0 basis-32">
          <ItemTitle
            id={heading}
            role="heading"
            aria-level={2}
            className="line-clamp-none max-w-full break-words"
          >
            {title}
          </ItemTitle>
          {description && (
            <ItemDescription className="line-clamp-none">
              {description}
            </ItemDescription>
          )}
        </ItemContent>
        {actions && (
          <ItemActions className="max-w-full flex-wrap">{actions}</ItemActions>
        )}
      </Item>
      <Card size="sm" className="min-h-0 flex-auto">
        <CardContent className="min-h-0 flex-auto">{children}</CardContent>
      </Card>
    </section>
  )
}

export function SettingsActionRow({
  label,
  description,
  children,
}: {
  label: ReactNode
  description?: ReactNode
  children: ReactNode
}) {
  return (
    <Item size="sm" role="listitem">
      <ItemContent className="min-w-0 basis-28 break-words font-medium">
        {label}
        {description && (
          <ItemDescription className="line-clamp-none">
            {description}
          </ItemDescription>
        )}
      </ItemContent>
      <ItemActions className="min-w-0 max-w-full flex-wrap text-end">
        {children}
      </ItemActions>
    </Item>
  )
}

export function SettingsDetailRow({
  label,
  children,
  tone,
}: {
  label: string
  children: ReactNode
  tone?: "danger"
}) {
  return (
    <Item size="sm" role="listitem" className="flex-nowrap">
      <ItemContent className="min-w-0">
        <ItemTitle className="max-w-full break-words">{label}</ItemTitle>
      </ItemContent>
      <ItemDescription
        className={cn(
          "line-clamp-none max-w-[75%] text-end [overflow-wrap:anywhere]",
          tone === "danger" && "text-destructive"
        )}
      >
        {children}
      </ItemDescription>
    </Item>
  )
}
