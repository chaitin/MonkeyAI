import type { ComponentProps, ReactNode } from "react"
import { useTranslation } from "react-i18next"
import { Link } from "react-router-dom"
import { Avatar, AvatarFallback, AvatarImage } from "@/components/ui/avatar"
import {
  Card,
  CardAction,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card"
import { cn } from "@/lib/utils"

type Props = ComponentProps<typeof Card> & {
  disabled?: boolean
  selectable?: boolean
  selected?: boolean
}

export function ResourceCard({
  disabled = false,
  selectable = false,
  selected = false,
  className,
  ...props
}: Props) {
  return (
    <Card
      {...props}
      className={cn(
        "min-w-0 sm:grid-cols-1 sm:grid-rows-subgrid sm:supports-[grid-template-rows:subgrid]:row-span-3 sm:supports-[grid-template-rows:subgrid]:grid",
        disabled && [
          "[&_[data-slot=avatar-fallback]]:bg-inherit [&_[data-slot=avatar-fallback]]:text-inherit",
          "bg-muted ring-gray-300 dark:bg-muted dark:ring-gray-700",
          "[&>[data-slot=card-footer]]:border-gray-300 dark:[&>[data-slot=card-footer]]:border-gray-700",
          "[&_[data-slot=avatar]]:bg-gray-200 [&_[data-slot=avatar]]:text-gray-600 dark:[&_[data-slot=avatar]]:bg-gray-700 dark:[&_[data-slot=avatar]]:text-gray-300",
          "[&_[data-slot=avatar]]:after:border-gray-300 dark:[&_[data-slot=avatar]]:after:border-gray-700",
        ],
        selectable && "cursor-pointer",
        selected &&
          "relative ring-0 after:pointer-events-none after:absolute after:inset-0 after:rounded-[inherit] after:border-2",
        selected &&
          (disabled
            ? "after:border-gray-500 dark:after:border-gray-400"
            : "after:border-primary"),
        className
      )}
    />
  )
}

export function ResourceCardHeader({
  name,
  status,
  owner,
  description,
  icon,
  image,
  to,
  onNameClick,
  disabled,
  url = false,
  children,
}: {
  name: string
  status?: ReactNode
  owner?: string
  description?: string
  icon: ReactNode
  image?: string | null
  to?: string
  onNameClick?: () => void
  disabled: boolean
  url?: boolean
  children?: ReactNode
}) {
  const { t } = useTranslation()
  const details = description && (
    <CardDescription
      className={cn(
        "order-last w-full",
        url
          ? "truncate rtl:text-right"
          : "line-clamp-2 [overflow-wrap:anywhere]"
      )}
      dir={url ? "ltr" : undefined}
      title={description}
    >
      {description}
    </CardDescription>
  )
  return (
    <CardHeader className="flex min-w-0 flex-wrap items-start gap-3">
      <Avatar size="lg" className={cn(disabled && "opacity-60 grayscale")}>
        {image && (
          <AvatarImage
            src={image}
            alt=""
            className="m-0.5 size-9 self-center object-contain"
          />
        )}
        <AvatarFallback
          className={cn(typeof icon === "string" && "text-lg font-normal")}
        >
          {icon}
        </AvatarFallback>
      </Avatar>
      <div className="flex min-w-0 flex-1 flex-wrap items-center gap-x-2">
        <CardTitle
          className={cn(
            "min-w-0 flex-1",
            status &&
              "flex flex-wrap items-center gap-x-2 gap-y-1 sm:flex-nowrap",
            !onNameClick && "truncate",
            disabled && "text-muted-foreground"
          )}
          title={onNameClick ? undefined : name}
        >
          {to ? (
            <Link to={to}>
              <bdi>{name}</bdi>
            </Link>
          ) : onNameClick ? (
            <button
              type="button"
              className="detail-link block max-w-full truncate text-start transition-colors"
              title={name}
              onClick={onNameClick}
            >
              <bdi>{name}</bdi>
            </button>
          ) : (
            <bdi>{name}</bdi>
          )}
          {status}
        </CardTitle>
        {owner ? (
          <CardDescription className="order-last w-full truncate" title={owner}>
            <span className="sr-only">{t("pages.models.creator")} </span>
            <bdi>{owner}</bdi>
          </CardDescription>
        ) : (
          details
        )}
        {children && (
          <CardAction className="flex shrink-0 items-center gap-2">
            {children}
          </CardAction>
        )}
      </div>
      {owner && details}
    </CardHeader>
  )
}
