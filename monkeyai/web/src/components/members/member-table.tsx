import { useMemo, type ComponentProps, type DragEvent } from "react"
import { useTranslation } from "react-i18next"
import {
  MemberActions,
  type MemberActionUser,
} from "@/components/members/member-actions"
import { SettingsTableArea } from "@/components/settings-layout"
import { TableLoading } from "@/components/table-loading"
import { TableLoadError } from "@/components/table-load-error"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import {
  Popover,
  PopoverTrigger,
  PopoverTitle,
  PopoverContent,
} from "@/components/ui/popover"
import {
  Table,
  TableHeader,
  TableHead,
  TableBody,
  TableRow,
  TableCell,
} from "@/components/ui/table"
import {
  Tooltip,
  TooltipTrigger,
  TooltipContent,
} from "@/components/ui/tooltip"
import { UserAvatar } from "@/components/user-avatar"
import { useContainerBreakpoint } from "@/hooks/use-container-breakpoint"
import type { MemberGroup } from "@/lib/member-groups"
import { cn } from "@/lib/utils"

export type ListedUser = MemberActionUser & {
  joined_at: string
  last_login_at?: string
  supervised_groups: { id: string; name: string }[]
}

function MemberGroups({ groups }: { groups: MemberGroup[] }) {
  const { t } = useTranslation()
  if (!groups.length) return <span className="text-muted-foreground">—</span>
  return (
    <div className="flex min-w-0 items-center gap-1">
      <Badge variant="secondary" className="min-w-0 shrink text-inherit">
        <bdi title={groups[0].name} className="truncate">
          {groups[0].name}
        </bdi>
      </Badge>
      {groups.length > 1 && (
        <Popover>
          <PopoverTrigger
            render={
              <Button
                type="button"
                variant="outline"
                size="xs"
                className="row-action"
              />
            }
          >
            <span className="sr-only">
              {t("pages.membersAndGroups.memberGroups")}
            </span>
            <bdi>+{groups.length - 1}</bdi>
          </PopoverTrigger>
          <PopoverContent align="start" className="max-w-[calc(100vw-2rem)]">
            <PopoverTitle>
              {t("pages.membersAndGroups.memberGroups")}
            </PopoverTitle>
            <ul className="max-h-60 space-y-2 overflow-y-auto overscroll-contain [overflow-wrap:anywhere]">
              {groups.map((group) => (
                <li key={group.id}>{group.name}</li>
              ))}
            </ul>
          </PopoverContent>
        </Popover>
      )}
    </div>
  )
}

function MemberRoles({
  user,
  compact,
}: {
  user: ListedUser
  compact: boolean
}) {
  const { t } = useTranslation()
  const admin = user.role === "admin"
  const supervisor = !!user.supervised_groups?.length
  if (!admin && !supervisor)
    return compact ? null : (
      <span className="text-xs text-muted-foreground">
        {t("pages.membersAndGroups.bulk.member")}
      </span>
    )
  return (
    <div
      className={cn(
        "flex min-w-0 flex-wrap items-center gap-1 whitespace-normal",
        user.status === "disabled" && "grayscale"
      )}
    >
      {admin && (
        <Badge
          variant="successOutline"
          className="h-auto max-w-full whitespace-normal"
        >
          {t("pages.membersAndGroups.bulk.administrator")}
        </Badge>
      )}
      {supervisor && (
        <Tooltip>
          <Badge
            variant="warningOutline"
            className="h-auto max-w-full cursor-help whitespace-normal"
            render={<TooltipTrigger render={<span />} tabIndex={0} />}
          >
            {t("pages.membersAndGroups.supervisorBadge")}
          </Badge>
          <TooltipContent className="break-words">
            {t("pages.membersAndGroups.supervisorBadgeHint", {
              groups: user.supervised_groups
                .map((group) => group.name)
                .join(", "),
            })}
          </TooltipContent>
        </Tooltip>
      )}
    </div>
  )
}

type Props = Omit<ComponentProps<typeof MemberActions>, "user"> & {
  users: ListedUser[]
  groupsByMember: ReadonlyMap<string, MemberGroup[]>
  selected: ReadonlySet<string>
  loading: boolean
  error: string
  onRetry: () => void
  onSelect: (ids: string[], checked: boolean) => void
  onMemberDragStart: (id: string, event: DragEvent) => void
  onDragEnd: () => void
}

export function MemberTable({
  users,
  groupsByMember,
  selected,
  loading,
  error,
  onRetry,
  onSelect,
  onMemberDragStart,
  onDragEnd,
  ...actions
}: Props) {
  const { t, i18n } = useTranslation()
  const { ref, wide } = useContainerBreakpoint<HTMLDivElement>(660)
  const selectedCount = users.filter((user) => selected.has(user.id)).length
  const locale = i18n.resolvedLanguage ?? i18n.language
  const dateFormatter = useMemo(
    () =>
      new Intl.DateTimeFormat(locale, {
        year: "numeric",
        month: "2-digit",
        day: "2-digit",
      }),
    [locale]
  )
  return (
    <div ref={ref} className="flex min-h-0 min-w-0 flex-1 flex-col">
      <SettingsTableArea>
        <Table
          className={cn("table-fixed", !users.length && "h-full")}
          aria-label={t("pages.membersAndGroups.membersTitle")}
          aria-busy={loading}
        >
          <TableHeader className="sticky top-0 z-10">
            <TableRow>
              <TableHead scope="col" className="w-11 ps-4">
                <Checkbox
                  aria-label={t("pages.membersAndGroups.selectPage")}
                  disabled={actions.disabled || !users.length}
                  checked={selectedCount > 0 && selectedCount === users.length}
                  indeterminate={
                    selectedCount > 0 && selectedCount < users.length
                  }
                  onCheckedChange={(checked) =>
                    onSelect(
                      users.map((user) => user.id),
                      checked
                    )
                  }
                />
              </TableHead>
              <TableHead scope="col">
                {t("pages.membersAndGroups.membersTitle")}
              </TableHead>
              {wide && (
                <>
                  <TableHead scope="col" className="w-[17%] whitespace-normal">
                    {t("pages.membersAndGroups.memberGroups")}
                  </TableHead>
                  <TableHead scope="col" className="w-[20%] whitespace-normal">
                    {t("pages.membersAndGroups.bulk.role")}
                  </TableHead>
                  <TableHead scope="col" className="w-24 whitespace-normal">
                    {t("pages.membersAndGroups.status")}
                  </TableHead>
                  <TableHead scope="col" className="w-28 whitespace-normal">
                    {t("billingUi.joined")}
                  </TableHead>
                </>
              )}
              <TableHead scope="col" className="w-14 pe-4 text-end">
                <span
                  className="block truncate"
                  title={t("pages.membersAndGroups.treeSelection.actions")}
                >
                  {t("pages.membersAndGroups.treeSelection.actions")}
                </span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {!users.length && (
              <TableRow>
                <TableCell
                  colSpan={wide ? 7 : 3}
                  className={loading ? "align-top" : "whitespace-normal py-12 text-center text-muted-foreground"}
                >
                  {loading ? (
                    <TableLoading />
                  ) : error ? (
                    <TableLoadError error={error} onRetry={onRetry} />
                  ) : (
                    t("pages.membersAndGroups.noMembersFound")
                  )}
                </TableCell>
              </TableRow>
            )}
            {users.map((user) => {
              const checked = selected.has(user.id)
              const groups = (
                <MemberGroups groups={groupsByMember.get(user.id) ?? []} />
              )
              const roles = <MemberRoles user={user} compact={!wide} />
              const disabled = user.status === "disabled"
              const status = disabled ? (
                <Badge
                  variant="destructiveOutline"
                  className="h-auto max-w-full whitespace-normal [overflow-wrap:anywhere]"
                >
                  {t("pages.membersAndGroups.memberDisabled")}
                </Badge>
              ) : (
                <span className="text-xs text-muted-foreground">
                  {t("billingUi.active")}
                </span>
              )
              return (
                <TableRow
                  key={user.id}
                  className={cn(
                    disabled && "bg-muted/60 text-muted-foreground"
                  )}
                  data-state={checked ? "selected" : undefined}
                  aria-busy={actions.savingID === user.id}
                >
                  <TableCell className="ps-4">
                    <Checkbox
                      checked={checked}
                      disabled={actions.disabled}
                      aria-label={t("resources.batch.selectResource", {
                        name: user.name,
                      })}
                      onCheckedChange={(next) => onSelect([user.id], next)}
                    />
                  </TableCell>
                  <TableCell className="py-3">
                    <div className="flex min-w-0 items-center gap-2">
                      <div
                        draggable={!actions.disabled}
                        className={cn(
                          "shrink-0",
                          !actions.disabled &&
                            "cursor-grab active:cursor-grabbing"
                        )}
                        onDragStart={(event) =>
                          onMemberDragStart(user.id, event)
                        }
                        onDragEnd={onDragEnd}
                      >
                        <UserAvatar
                          size="default"
                          src={user.avatar_url}
                          className={cn(
                            "pointer-events-none",
                            disabled && "opacity-60 grayscale"
                          )}
                        />
                      </div>
                      <div className="min-w-0 flex-1">
                        <button
                          type="button"
                          className="account-user-link block max-w-full cursor-pointer truncate text-start font-medium"
                          title={user.name}
                          aria-haspopup="dialog"
                          onClick={() => actions.onViewDetails(user.id)}
                        >
                          {user.name}
                        </button>
                        <bdi
                          className="block truncate text-start text-xs text-muted-foreground"
                          title={user.email}
                        >
                          {user.email}
                        </bdi>
                        {!wide && (
                          <div className="mt-1 flex min-w-0 flex-wrap items-center gap-1">
                            {groups}
                            {roles}
                            {disabled && status}
                          </div>
                        )}
                      </div>
                    </div>
                  </TableCell>
                  {wide && (
                    <>
                      <TableCell>{groups}</TableCell>
                      <TableCell>{roles}</TableCell>
                      <TableCell className="whitespace-normal">
                        {status}
                      </TableCell>
                      <TableCell>
                        <time
                          className="text-xs tabular-nums text-muted-foreground"
                          dateTime={user.joined_at}
                        >
                          {dateFormatter.format(new Date(user.joined_at))}
                        </time>
                      </TableCell>
                    </>
                  )}
                  <TableCell className="pe-4 text-end">
                    <MemberActions user={user} {...actions} />
                  </TableCell>
                </TableRow>
              )
            })}
          </TableBody>
        </Table>
      </SettingsTableArea>
    </div>
  )
}
