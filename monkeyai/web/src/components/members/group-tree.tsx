import { useMemo, useState, type DragEvent } from "react"
import {
  Add01Icon,
  ArrowDown01Icon,
  ArrowRight01Icon,
  CrownPlusIcon,
  Delete02Icon,
  Edit02Icon,
  Folder02Icon,
  FolderIcon,
  MoreHorizontalIcon,
  MoveIcon,
  UserMultiple02Icon,
} from "@hugeicons/core-free-icons"
import { HugeiconsIcon } from "@hugeicons/react"
import { useTranslation } from "react-i18next"

import { Button } from "@/components/ui/button"
import { CardHeader, CardTitle } from "@/components/ui/card"
import { ScrollArea } from "@/components/ui/scroll-area"
import { ContentSkeleton } from "@/components/content-skeleton"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import {
  type GroupAction,
  groupActionKeys,
  type ActiveGroupAction,
  type MemberGroup,
} from "@/lib/member-groups"
import { cn } from "@/lib/utils"
import { buildMemberTree, flattenMemberTree } from "@/lib/member-tree"
import { useVirtualRows } from "@/hooks/use-virtual-rows"

const allGroupActions: GroupAction[] = [
  "add-subgroup",
  "rename",
  "adjust-members",
  "set-supervisors",
  "move",
  "delete",
]

const actionIcons = {
  "add-subgroup": Add01Icon,
  rename: Edit02Icon,
  "adjust-members": UserMultiple02Icon,
  "set-supervisors": CrownPlusIcon,
  move: MoveIcon,
  delete: Delete02Icon,
}

type Props = {
  inSheet: boolean
  groups: MemberGroup[]
  total: number
  loading: boolean
  disabled: boolean
  selected?: MemberGroup
  nameCollator: Intl.Collator
  onSelect: (id: string | null) => void
  onAction: (action: ActiveGroupAction) => void
  onGroupDragStart: (group: MemberGroup, event: DragEvent) => void
  onDragEnd: () => void
  canDropOn: (group: MemberGroup) => boolean
  onDropOn: (group: MemberGroup, event: DragEvent) => void
}

function GroupActions({
  group,
  onAction,
  onOpenChange,
  disabled,
}: Pick<Props, "onAction" | "disabled"> & {
  group: MemberGroup
  onOpenChange?: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const label = t("pages.membersAndGroups.manageGroups")
  return (
    <DropdownMenu onOpenChange={onOpenChange}>
      <DropdownMenuTrigger
        render={
          onOpenChange ? (
            <Button
              type="button"
              variant="ghost"
              size="icon-xs"
              className="row-action transition-colors"
              disabled={disabled}
              aria-label={
                group.name + " · " + t("pages.membersAndGroups.groupActions")
              }
            />
          ) : (
            <Button
              type="button"
              size="sm"
              variant="secondary"
              disabled={disabled}
              title={group.name}
            />
          )
        }
      >
        {onOpenChange ? (
          <HugeiconsIcon icon={MoreHorizontalIcon} strokeWidth={2} />
        ) : (
          label
        )}
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="min-w-40">
        <DropdownMenuGroup>
          {allGroupActions
            .filter((action) => action !== "delete")
            .map((action) => (
              <DropdownMenuItem
                key={action}
                disabled={!group.actions.includes(action)}
                onClick={() => onAction({ action, group })}
              >
                <HugeiconsIcon icon={actionIcons[action]} strokeWidth={2} />
                {t(`pages.membersAndGroups.${groupActionKeys[action]}`)}
              </DropdownMenuItem>
            ))}
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuGroup>
          <DropdownMenuItem
            variant="destructive"
            disabled={!group.actions.includes("delete")}
            onClick={() => onAction({ action: "delete", group })}
          >
            <HugeiconsIcon icon={actionIcons.delete} strokeWidth={2} />
            {t("pages.membersAndGroups.deleteGroup")}
          </DropdownMenuItem>
        </DropdownMenuGroup>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export function MemberGroupTree({
  inSheet,
  groups,
  total,
  loading,
  disabled,
  selected,
  nameCollator,
  onSelect,
  onAction,
  onGroupDragStart,
  onDragEnd,
  canDropOn,
  onDropOn,
}: Props) {
  const { t } = useTranslation()
  const [scrollElement, setScrollElement] = useState<HTMLDivElement | null>(
    null
  )
  const [collapsed, setCollapsed] = useState<ReadonlySet<string>>(new Set())
  const [dropTarget, setDropTarget] = useState<string | null>(null)
  const tree = useMemo(
    () => buildMemberTree(groups, nameCollator),
    [groups, nameCollator]
  )
  const rows = useMemo(
    () => flattenMemberTree(tree, collapsed),
    [tree, collapsed]
  )
  const keys = useMemo(() => rows.map((row) => row.key), [rows])
  const { items, totalSize, pin, onFocusCapture, onBlurCapture } =
    useVirtualRows({ keys, scrollElement, estimateSize: 36, gap: 4 })
  const managed = selected ?? tree.roots[0]
  const toggle = (id: string) => {
    const next = new Set(collapsed)
    if (!next.delete(id)) next.add(id)
    setCollapsed(next)
  }
  return (
    <>
      <CardHeader
        className={cn(
          "flex flex-wrap items-center justify-between gap-2",
          inSheet && "pe-14"
        )}
      >
        <CardTitle>{t("pages.membersAndGroups.groupsTitle")}</CardTitle>
        {managed && (
          <GroupActions
            group={managed}
            onAction={onAction}
            disabled={disabled}
          />
        )}
      </CardHeader>
      {loading ? (
        <ContentSkeleton count={6} className="px-4" />
      ) : (
        <>
          <div className="mx-2 border-b pb-3">
            <Button
              type="button"
              variant="ghost"
              className="list-row w-full justify-start"
              aria-pressed={!selected}
              onClick={() => onSelect(null)}
            >
              <HugeiconsIcon icon={UserMultiple02Icon} strokeWidth={2} />
              {t("pages.membersAndGroups.allMembers")}
              <span className="ms-auto text-xs tabular-nums text-muted-foreground">
                {total}
              </span>
            </Button>
          </div>
          <ScrollArea
            viewportRef={setScrollElement}
            className="min-h-0 flex-1 px-2"
          >
            <ul
              className="relative"
              aria-label={t("pages.membersAndGroups.groupsTitle")}
              style={{ height: totalSize }}
              onFocusCapture={onFocusCapture}
              onBlurCapture={onBlurCapture}
            >
              {items.map((item) => {
                const { key, group, level, count, expanded, hasChildren } =
                  rows[item.index]
                const active = group.id === selected?.id
                const canDrag = !disabled && group.actions.includes("move")
                return (
                  <li
                    key={key}
                    data-virtual-key={key}
                    aria-level={level + 1}
                    aria-posinset={item.index + 1}
                    aria-setsize={rows.length}
                    className="absolute inset-x-0 top-0"
                    style={{
                      height: item.size,
                      transform: `translateY(${item.start}px)`,
                    }}
                  >
                    <div
                      data-state={active ? "selected" : undefined}
                      className={cn(
                        "list-row flex h-full items-center rounded-lg pe-2",
                        dropTarget === group.id &&
                          "bg-accent ring-1 ring-inset ring-primary"
                      )}
                      style={{
                        paddingInlineStart: `min(${level * 1.125 + 0.25}rem, 40%)`,
                      }}
                      onDragOver={(event) => {
                        if (!canDropOn(group)) return
                        event.preventDefault()
                        event.dataTransfer.dropEffect = "move"
                        setDropTarget(group.id)
                      }}
                      onDragLeave={() => setDropTarget(null)}
                      onDrop={(event) => {
                        setDropTarget(null)
                        onDropOn(group, event)
                      }}
                    >
                      {hasChildren ? (
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-xs"
                          className="row-trigger"
                          aria-expanded={expanded}
                          aria-label={t("billingUi.toggleGroup", {
                            name: group.name,
                          })}
                          onClick={() => toggle(group.id)}
                        >
                          <HugeiconsIcon
                            icon={expanded ? ArrowDown01Icon : ArrowRight01Icon}
                            className={cn(
                              !expanded && "[[dir=rtl]_&]:rotate-180"
                            )}
                            strokeWidth={2}
                          />
                        </Button>
                      ) : (
                        <span className="w-6 shrink-0" />
                      )}
                      <Button
                        type="button"
                        variant="ghost"
                        size="sm"
                        aria-pressed={active}
                        title={group.name}
                        className={cn(
                          "row-trigger min-w-0 flex-1 justify-start gap-2 ps-1",
                          !active && "font-normal"
                        )}
                        onClick={() => onSelect(group.id)}
                        draggable={canDrag}
                        onDragStart={(event) => {
                          pin("drag", key, true)
                          onGroupDragStart(group, event)
                        }}
                        onDragEnd={() => {
                          pin("drag", key, false)
                          setDropTarget(null)
                          onDragEnd()
                        }}
                      >
                        <HugeiconsIcon
                          icon={expanded ? Folder02Icon : FolderIcon}
                          className="shrink-0 text-warning"
                          strokeWidth={2}
                        />
                        <bdi className="truncate">{group.name}</bdi>
                      </Button>
                      <div className="row-tools">
                        <span className="pointer-events-none min-w-6 text-center text-xs tabular-nums text-muted-foreground">
                          {count}
                        </span>
                        <GroupActions
                          group={group}
                          onAction={onAction}
                          disabled={disabled}
                          onOpenChange={(open) => pin("menu", key, open)}
                        />
                      </div>
                    </div>
                  </li>
                )
              })}
            </ul>
          </ScrollArea>
          <div className="flex flex-wrap items-center justify-between gap-2 border-t px-4 pt-[var(--card-spacing)] text-xs text-muted-foreground">
            <span className="flex min-h-8 items-center">
              {t("pages.membersAndGroups.groupCount", { count: groups.length })}
            </span>
            {tree.children.size > 0 && (
              <Button
                type="button"
                size="sm"
                variant="ghost"
                onClick={() =>
                  setCollapsed(
                    collapsed.size ? new Set() : new Set(tree.children.keys())
                  )
                }
              >
                {t(
                  collapsed.size
                    ? "pages.membersAndGroups.expandAll"
                    : "pages.membersAndGroups.collapseAll"
                )}
              </Button>
            )}
          </div>
        </>
      )}
    </>
  )
}
