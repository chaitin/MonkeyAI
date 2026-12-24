import { DialogFormBody, ValidatedControl } from "@/components/form-dialog"
import {
  Fragment,
  useEffect,
  useMemo,
  useState,
  type DragEvent,
  type FormEvent,
} from "react"
import {
  Add01Icon,
  ArrowDown01Icon,
  Cancel01Icon,
  FolderIcon,
  Search01Icon,
  PowerIcon,
  PowerOffIcon,
} from "@hugeicons/core-free-icons"
import { HugeiconsIcon } from "@hugeicons/react"
import { useTranslation } from "react-i18next"

import { useAppToast } from "@/components/animated-toast-provider"
import { LocalizedMessage } from "@/components/localized-message"
import { AccountDialog } from "@/components/billing/account-dialog"
import { MoveMembersDialog } from "@/components/members/move-members-dialog"
import { TablePagination } from "@/components/table-pagination"
import { MemberTable, type ListedUser } from "@/components/members/member-table"
import {
  Sheet,
  SheetContent,
  SheetTitle,
  SheetTrigger,
} from "@/components/ui/sheet"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Card, CardHeader, CardTitle } from "@/components/ui/card"
import {
  BreadcrumbEllipsis,
  BreadcrumbItem,
  BreadcrumbList,
  BreadcrumbSeparator,
} from "@/components/ui/breadcrumb"
import { groupTrail } from "@/lib/group-select-tree"
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Field, FieldLabel } from "@/components/ui/field"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { useContainerBreakpoint } from "@/hooks/use-container-breakpoint"
import { useIsMobile } from "@/hooks/use-mobile"
import { cn } from "@/lib/utils"
import { useAuth } from "@/hooks/use-auth"
import { api } from "@/lib/api"
import { requestErrorToast } from "@/lib/request-error-toast"
import { compareMembers } from "@/lib/member-sorting"
import {
  canMoveTo,
  MAX_MOVE_MEMBERS,
  memberMoves,
  type MoveMember,
  type MovePayload,
} from "@/lib/group-move"
import { BulkAddMembersForm } from "@/components/members/bulk-add-members-form"
import {
  CreatedMembersResult,
  CopyCreatedMembersButton,
  type CreatedMemberCredentials,
} from "@/components/members/created-members-result"
import { GroupActionDialog } from "@/components/members/group-action-dialog"
import { MemberGroupSelect } from "@/components/members/member-group-select"
import { MemberGroupTree } from "@/components/members/group-tree"
import { ResetMemberPasswordDialog } from "@/components/members/reset-member-password-dialog"
import { type MemberActionUser } from "@/components/members/member-actions"
import {
  type ActiveGroupAction,
  directGroupsByMember,
  groupMemberIDs,
  type MemberGroup,
} from "@/lib/member-groups"
type User = MemberActionUser & {
  joined_at: string
  last_login_at?: string
}

type MemberAction =
  | "enableMember"
  | "disableMember"
  | "makeAdministrator"
  | "removeAdministrator"
  | "deleteMember"

export function MembersAndGroupsPage() {
  const { i18n, t } = useTranslation()
  const { showToast } = useAppToast()
  const { user: currentUser } = useAuth()
  const { ref, wide } = useContainerBreakpoint<HTMLDivElement>(920)
  const mobile = useIsMobile()
  const [groupSheetOpen, setGroupSheetOpen] = useState(false)
  const [users, setUsers] = useState<ListedUser[]>([])
  const [groups, setGroups] = useState<MemberGroup[]>([])
  const [groupID, setGroupID] = useState<string | null>(null)
  const [requestedPage, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(10)
  const [loadError, setLoadError] = useState("")
  const [selectedIDs, setSelectedIDs] = useState<ReadonlySet<string>>(new Set())
  const [moveSelection, setMoveSelection] = useState<MoveMember[] | null>(null)
  const [batchUpdatingStatus, setBatchUpdatingStatus] = useState(false)
  const [pendingBatchStatus, setPendingBatchStatus] = useState<
    User["status"] | null
  >(null)
  const [dragging, setDragging] = useState<MovePayload | null>(null)
  const [pendingMove, setPendingMove] = useState<{
    payload: MovePayload
    target: MemberGroup
  } | null>(null)
  const [moving, setMoving] = useState(false)
  const [activeGroupAction, setActiveGroupAction] =
    useState<ActiveGroupAction | null>(null)
  const [loading, setLoading] = useState(true)
  const [loadRevision, setLoadRevision] = useState(0)
  const [query, setQuery] = useState("")
  const [savingID, setSavingID] = useState("")
  const [createOpen, setCreateOpen] = useState(false)
  const [createMode, setCreateMode] = useState<"single" | "bulk">("single")
  const [creating, setCreating] = useState(false)
  const [newMemberGroupIDs, setNewMemberGroupIDs] = useState<string[]>([])
  const [batchSaving, setBatchSaving] = useState(false)
  const [createdMembers, setCreatedMembers] = useState<
    CreatedMemberCredentials[]
  >([])
  const [pendingMemberAction, setPendingMemberAction] = useState<{
    user: MemberActionUser
    action: MemberAction
  } | null>(null)
  const [passwordResetUser, setPasswordResetUser] =
    useState<MemberActionUser | null>(null)
  const [accountUserID, setAccountUserID] = useState<string | null>(null)
  const [newUser, setNewUser] = useState({
    name: "",
    email: "",
    role: "user" as User["role"],
    password: "",
  })

  useEffect(() => {
    let active = true
    Promise.all([
      api<{ users: ListedUser[] }>("/api/admin/v1/users"),
      api<{ groups: MemberGroup[] }>("/api/admin/v1/groups"),
    ])
      .then(([members, result]) => {
        if (!active) return
        setUsers(members.users)
        setGroups(result.groups)
        setLoadError("")
        setGroupID((id) =>
          result.groups.some((group) => group.id === id) ? id : null
        )
      })
      .catch((reason: Error) => {
        if (!active) return
        setLoadError(reason.message)
        showToast(
          requestErrorToast(reason, {
            label: <LocalizedMessage message={{ key: "statistics.retry" }} />,
            onClick: () => {
              setLoading(true)
              setLoadRevision((value) => value + 1)
            },
          })
        )
      })
      .finally(() => {
        if (active) setLoading(false)
      })
    return () => {
      active = false
    }
  }, [loadRevision, showToast])

  const updateUser = async (
    user: MemberActionUser,
    patch: Partial<Pick<MemberActionUser, "name" | "role" | "status">>,
    action: Exclude<MemberAction, "deleteMember">
  ) => {
    setSavingID(user.id)
    try {
      const updated = await api<User>(`/api/admin/v1/users/${user.id}`, {
        method: "PATCH",
        body: JSON.stringify({
          name: patch.name ?? user.name,
          role: patch.role ?? user.role,
          status: patch.status ?? user.status,
        }),
      })
      setUsers((current) =>
        current.map((item) =>
          item.id === updated.id ? { ...item, ...updated } : item
        )
      )
      showToast({
        status: "success",
        title: (
          <LocalizedMessage
            message={{ key: `pages.membersAndGroups.${action}` }}
          />
        ),
        description: (
          <LocalizedMessage
            message={{
              key: "pages.membersAndGroups.actionSucceeded",
              values: {
                target: user.name,
              },
            }}
          />
        ),
      })
      return true
    } catch (reason) {
      showToast({ status: "error", title: (reason as Error).message })
      return false
    } finally {
      setSavingID("")
    }
  }

  const toggleUserStatus = (user: MemberActionUser) => {
    setPendingMemberAction({
      user,
      action: user.status === "disabled" ? "enableMember" : "disableMember",
    })
  }

  const toggleUserRole = (user: MemberActionUser) => {
    setPendingMemberAction({
      user,
      action:
        user.role === "admin" ? "removeAdministrator" : "makeAdministrator",
    })
  }

  const queueMemberDeletion = (user: MemberActionUser) => {
    setPendingMemberAction({ user, action: "deleteMember" })
  }

  const deleteMember = async (user: MemberActionUser) => {
    setSavingID(user.id)
    try {
      await api<void>(`/api/admin/v1/users/${user.id}`, { method: "DELETE" })
      setUsers((current) => current.filter((item) => item.id !== user.id))
      reloadMembersAndGroups()
      setPendingMemberAction(null)
      showToast({
        status: "success",
        title: (
          <LocalizedMessage
            message={{ key: "pages.membersAndGroups.deleteMember" }}
          />
        ),
        description: (
          <LocalizedMessage
            message={{
              key: "pages.membersAndGroups.actionSucceeded",
              values: {
                target: user.name,
              },
            }}
          />
        ),
      })
    } catch (reason) {
      showToast({ status: "error", title: (reason as Error).message })
    } finally {
      setSavingID("")
    }
  }

  const confirmMemberAction = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!pendingMemberAction || savingID) return
    const { user, action } = pendingMemberAction
    if (action === "deleteMember") {
      await deleteMember(user)
      return
    }
    const patch: Parameters<typeof updateUser>[1] =
      action === "makeAdministrator"
        ? { role: "admin" }
        : action === "removeAdministrator"
          ? { role: "user" }
          : { status: action === "enableMember" ? "active" : "disabled" }
    if (await updateUser(user, patch, action)) {
      setPendingMemberAction(null)
    }
  }

  const groupsByID = useMemo(
    () => new Map(groups.map((group) => [group.id, group])),
    [groups]
  )
  const selectedGroup = groupID ? groupsByID.get(groupID) : undefined
  const trail = useMemo(
    () =>
      selectedGroup
        ? groupTrail(selectedGroup, (group) =>
            group.parent_id ? groupsByID.get(group.parent_id) : undefined
          )
        : [],
    [selectedGroup, groupsByID]
  )
  const parents =
    trail.length > 4
      ? [trail[0], null, trail[trail.length - 2]]
      : trail.slice(0, -1)
  const groupUserIDs = useMemo(
    () => (selectedGroup ? groupMemberIDs(groups, selectedGroup.id) : null),
    [groups, selectedGroup]
  )
  const sortedUsers = useMemo(() => [...users].sort(compareMembers), [users])
  const visibleUsers = useMemo(() => {
    const term = query.trim().toLocaleLowerCase()
    return sortedUsers.filter(
      (user) =>
        (!groupUserIDs || groupUserIDs.has(user.id)) &&
        (!term ||
          user.name.toLocaleLowerCase().includes(term) ||
          user.email.toLocaleLowerCase().includes(term))
    )
  }, [groupUserIDs, query, sortedUsers])
  const page = Math.min(
    requestedPage,
    Math.max(1, Math.ceil(visibleUsers.length / pageSize))
  )
  const pageUsers = visibleUsers.slice((page - 1) * pageSize, page * pageSize)
  const busy = moving || batchUpdatingStatus || !!savingID
  const clearSelection = () => {
    setSelectedIDs(new Set())
    setPendingMove(null)
  }
  const changeQuery = (value: string) => {
    setQuery(value)
    setPage(1)
    clearSelection()
  }
  const selectGroup = (id: string | null) => {
    setGroupID(id)
    setGroupSheetOpen(false)
    changeQuery("")
  }
  const selectMembers = (ids: string[], checked: boolean) => {
    const next = new Set(selectedIDs)
    for (const id of ids) {
      if (checked) next.add(id)
      else next.delete(id)
    }
    if (next.size > MAX_MOVE_MEMBERS) {
      showToast({
        status: "error",
        title: t("pages.membersAndGroups.selectionLimit", {
          count: MAX_MOVE_MEMBERS,
        }),
      })
      return
    }
    setPendingMove(null)
    setSelectedIDs(next)
  }
  const reloadMembersAndGroups = () => {
    clearSelection()
    setLoadRevision((value) => value + 1)
  }
  const selectedUsers = selectedIDs.size
    ? users.filter(
        (user) => selectedIDs.has(user.id) && user.id !== currentUser?.id
      )
    : []
  const updateSelectedStatus = async (status: User["status"]) => {
    if (busy || !selectedUsers.length) return

    setBatchUpdatingStatus(true)
    const updatedUsers = new Map<string, User>()
    const failures: string[] = []
    for (const user of selectedUsers) {
      try {
        const updated = await api<User>(`/api/admin/v1/users/${user.id}`, {
          method: "PATCH",
          body: JSON.stringify({ name: user.name, role: user.role, status }),
        })
        updatedUsers.set(updated.id, updated)
      } catch (reason) {
        failures.push(`${user.name}: ${(reason as Error).message}`)
      }
    }
    const succeeded = updatedUsers.size
    setUsers((current) =>
      current.map((user) =>
        updatedUsers.has(user.id)
          ? { ...user, ...updatedUsers.get(user.id) }
          : user
      )
    )
    clearSelection()
    setBatchUpdatingStatus(false)
    setPendingBatchStatus(null)
    if (failures.length) {
      showToast({
        status: "error",
        title: (
          <LocalizedMessage
            message={{
              key: "pages.membersAndGroups.treeSelection.statusFailure",
              values: {
                succeeded,
                failed: failures.length,
              },
            }}
          />
        ),
        description: failures.join("; "),
      })
      return
    }
    showToast({
      status: "success",
      title: (
        <LocalizedMessage
          message={{
            key: "pages.membersAndGroups.treeSelection.statusSuccess",
            values: { count: succeeded },
          }}
          valueKeys={{
            status:
              status === "active"
                ? "pages.membersAndGroups.enableMember"
                : "pages.membersAndGroups.disableMember",
          }}
        />
      ),
    })
  }

  const confirmSelectedStatus = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (!pendingBatchStatus) return
    await updateSelectedStatus(pendingBatchStatus)
  }

  const startDrag = (payload: MovePayload, event: DragEvent) => {
    setDragging(payload)
    setPendingMove(null)
    event.dataTransfer.effectAllowed = "move"
    event.dataTransfer.setData("text/plain", "move-group-members")
  }
  const dragGroup = (group: MemberGroup, event: DragEvent) => {
    startDrag({ kind: "group", ids: [group.id] }, event)
  }
  const dragMember = (id: string, event: DragEvent) => {
    const members = memberMoves(
      selectedIDs.has(id) ? selectedIDs : [id],
      selectedGroup
    )
    startDrag({ kind: "member", members }, event)
  }
  const dropOn = (target: MemberGroup, event: DragEvent) => {
    if (!dragging || !canMoveTo(groups, dragging, target)) return
    event.preventDefault()
    setPendingMove({ payload: dragging, target })
    setDragging(null)
  }
  const saveMove = async (payload: MovePayload, target: MemberGroup) => {
    if (moving || !canMoveTo(groups, payload, target)) return
    setMoving(true)
    try {
      await api<void>("/api/admin/v1/groups/move", {
        method: "POST",
        body: JSON.stringify({
          target_id: target.id,
          group_ids: payload.kind === "group" ? payload.ids : [],
          members: payload.kind === "member" ? payload.members : [],
        }),
      })
      setMoveSelection(null)
      reloadMembersAndGroups()
      showToast({
        status: "success",
        title: (
          <LocalizedMessage
            message={{
              key: "pages.membersAndGroups.actionSucceeded",
              values: {
                target: target.name,
              },
            }}
          />
        ),
      })
    } catch (reason) {
      showToast({ status: "error", title: (reason as Error).message })
    } finally {
      setMoving(false)
    }
  }

  const closeCreateDialog = () => {
    if (creating || batchSaving) return
    setCreateOpen(false)
    setCreatedMembers([])
    setNewUser({ name: "", email: "", role: "user", password: "" })
    setNewMemberGroupIDs([])
  }

  const handleMembersCreated = (
    created: (User & { initial_password: string })[]
  ) => {
    const credentials: CreatedMemberCredentials[] = []
    const members = created.map(({ initial_password, ...member }) => {
      credentials.push({
        id: member.id,
        name: member.name,
        email: member.email,
        initial_password,
      })
      return { ...member, supervised_groups: [] }
    })
    setCreatedMembers((current) => [...current, ...credentials])
    setUsers((current) => [...members, ...current])
    reloadMembersAndGroups()
  }

  const createUser = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    if (creating || createdMembers.length) return
    setCreating(true)
    try {
      const created = await api<User & { initial_password: string }>(
        "/api/admin/v1/users",
        {
          method: "POST",
          body: JSON.stringify({ ...newUser, group_ids: newMemberGroupIDs }),
        }
      )
      handleMembersCreated([created])
      setNewUser({ name: "", email: "", role: "user", password: "" })
      setNewMemberGroupIDs([])
      showToast({
        status: "success",
        title: (
          <LocalizedMessage
            message={{ key: "pages.membersAndGroups.bulk.singleSuccess" }}
          />
        ),
      })
    } catch (reason) {
      showToast({ status: "error", title: (reason as Error).message })
    } finally {
      setCreating(false)
    }
  }

  const nameCollator = useMemo(
    () =>
      new Intl.Collator(i18n.resolvedLanguage ?? i18n.language, {
        sensitivity: "base",
        numeric: true,
      }),
    [i18n.language, i18n.resolvedLanguage]
  )
  const groupsByMember = useMemo(
    () => directGroupsByMember(groups, nameCollator),
    [groups, nameCollator]
  )
  const groupTree = (
    <MemberGroupTree
      inSheet={!wide}
      groups={groups}
      total={users.length}
      loading={loading}
      disabled={busy}
      selected={selectedGroup}
      nameCollator={nameCollator}
      onSelect={selectGroup}
      onAction={(action) => {
        setGroupSheetOpen(false)
        setActiveGroupAction(action)
      }}
      onGroupDragStart={dragGroup}
      onDragEnd={() => setDragging(null)}
      canDropOn={(target) => !!dragging && canMoveTo(groups, dragging, target)}
      onDropOn={dropOn}
    />
  )
  const defaultGroups = selectedGroup?.allow_add_members
    ? [selectedGroup.id]
    : []
  const moveNames = pendingMove
    ? pendingMove.payload.kind === "group"
      ? pendingMove.payload.ids.map(
          (id) => groups.find((group) => group.id === id)?.name ?? id
        )
      : pendingMove.payload.members.map(
          (member) =>
            users.find((user) => user.id === member.id)?.name ?? member.id
        )
    : []
  return (
    <section
      aria-labelledby="members-and-groups-title"
      className="flex min-h-[26rem] min-w-0 flex-1 flex-col gap-4 p-4 pt-px"
    >
      <header className="sr-only">
        <h1 id="members-and-groups-title">
          {t("pages.membersAndGroups.title")}
        </h1>
        <p>{t("pages.membersAndGroups.description")}</p>
      </header>
      {pendingMove && (
        <div
          role="status"
          className="flex flex-wrap items-center gap-2 rounded-lg border border-primary/40 bg-primary/5 p-3 text-sm"
        >
          <span
            className="me-auto min-w-0 truncate"
            title={moveNames.join(", ")}
          >
            {t("pages.membersAndGroups.moveAction")} {moveNames.length}:{" "}
            {moveNames.slice(0, 3).join(", ")}
            {moveNames.length > 3 && ` +${moveNames.length - 3}`} →{" "}
            {pendingMove.target.name}
          </span>
          <Button
            type="button"
            size="sm"
            disabled={moving}
            onClick={() =>
              void saveMove(pendingMove.payload, pendingMove.target)
            }
          >
            {t("pages.membersAndGroups.saveChanges")}
          </Button>
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={moving}
            onClick={clearSelection}
          >
            {t("pages.membersAndGroups.cancelAction")}
          </Button>
        </div>
      )}
      <div
        ref={ref}
        className={cn(
          "grid min-h-0 min-w-0 flex-1 grid-cols-[minmax(0,1fr)] grid-rows-[minmax(0,1fr)] gap-4",
          wide && "grid-cols-[clamp(264px,24%,362px)_minmax(0,1fr)]"
        )}
      >
        {wide && <Card className="min-h-0 min-w-0">{groupTree}</Card>}
        <Card className="min-h-0 min-w-0">
          <CardHeader className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex min-w-0 max-w-full items-center gap-2">
              <BreadcrumbList
                className="min-w-0 flex-nowrap gap-1"
                aria-label={t("pages.membersAndGroups.groupsTitle")}
                title={
                  trail.map((group) => group.name).join(" / ") || undefined
                }
              >
                {parents.map((group) => (
                  <Fragment key={group?.id ?? "ellipsis"}>
                    <BreadcrumbItem className="min-w-0">
                      {group ? (
                        <bdi className="truncate">{group.name}</bdi>
                      ) : (
                        <BreadcrumbEllipsis />
                      )}
                    </BreadcrumbItem>
                    <BreadcrumbSeparator className="shrink-0" />
                  </Fragment>
                ))}
                <BreadcrumbItem
                  className={cn(
                    "min-w-0",
                    parents.length > 0 && "max-w-[55%] shrink-0"
                  )}
                  aria-current="location"
                >
                  <CardTitle className="truncate text-foreground">
                    <bdi>
                      {selectedGroup?.name ??
                        t("pages.membersAndGroups.allMembers")}
                    </bdi>
                  </CardTitle>
                </BreadcrumbItem>
              </BreadcrumbList>
              {!loading && !loadError && (
                <Badge variant="secondary" className="tabular-nums">
                  {visibleUsers.length}
                </Badge>
              )}
              {selectedGroup && (
                <Button
                  type="button"
                  size="icon-xs"
                  variant="ghost"
                  aria-label={t("pages.membersAndGroups.allMembers")}
                  onClick={() => selectGroup(null)}
                >
                  <HugeiconsIcon icon={Cancel01Icon} strokeWidth={2} />
                </Button>
              )}
            </div>
            <div className="flex min-w-0 flex-1 basis-full items-center justify-end gap-2 sm:basis-80">
              {!wide && (
                <Sheet open={groupSheetOpen} onOpenChange={setGroupSheetOpen}>
                  <SheetTrigger
                    render={
                      <Button
                        type="button"
                        variant="outline"
                        size="sm"
                        aria-label={t("pages.membersAndGroups.groupsTitle")}
                      />
                    }
                  >
                    <HugeiconsIcon icon={FolderIcon} strokeWidth={2} />
                    <span className="hidden max-w-16 truncate min-[380px]:block sm:max-w-none">
                      {t("pages.membersAndGroups.groupsTitle")}
                    </span>
                  </SheetTrigger>
                  <SheetContent
                    side={i18n.dir() === "rtl" ? "right" : "left"}
                    className="py-4 [--card-spacing:1rem]"
                  >
                    <SheetTitle className="sr-only">
                      {t("pages.membersAndGroups.groupsTitle")}
                    </SheetTitle>
                    {groupTree}
                  </SheetContent>
                </Sheet>
              )}
              <div className="relative min-w-0 flex-1 sm:max-w-64">
                <HugeiconsIcon
                  icon={Search01Icon}
                  strokeWidth={2}
                  className="pointer-events-none absolute start-3 top-1/2 size-4 -translate-y-1/2 text-muted-foreground"
                />
                <Input
                  type="search"
                  value={query}
                  onChange={(event) => changeQuery(event.target.value)}
                  placeholder={t(
                    "pages.membersAndGroups.searchMembersPlaceholder"
                  )}
                  aria-label={t("pages.membersAndGroups.searchMembers")}
                  className="ps-9"
                />
              </div>
              <Button
                type="button"
                size="sm"
                disabled={busy || loading}
                aria-label={t("pages.membersAndGroups.bulk.addMember")}
                onClick={() => {
                  setCreateMode("single")
                  setNewMemberGroupIDs(defaultGroups)
                  setCreateOpen(true)
                }}
              >
                <HugeiconsIcon icon={Add01Icon} strokeWidth={2} />
                <span className="hidden max-w-14 truncate min-[380px]:block sm:hidden">
                  {t("pages.membersAndGroups.membersTitle")}
                </span>
                <span className="hidden sm:inline">
                  {t("pages.membersAndGroups.bulk.addMember")}
                </span>
              </Button>
            </div>
          </CardHeader>
          {selectedIDs.size > 0 && !pendingMove && (
            <div className="flex flex-wrap items-center gap-2 px-4">
              <span aria-live="polite">
                {t("groupSelect.selectedUsers", { count: selectedIDs.size })}
              </span>
              <Button
                type="button"
                size="sm"
                variant="outline"
                disabled={busy}
                onClick={() =>
                  setMoveSelection(memberMoves(selectedIDs, selectedGroup))
                }
              >
                {t("pages.membersAndGroups.moveToGroup")}
              </Button>
              <DropdownMenu>
                <DropdownMenuTrigger
                  render={
                    <Button
                      type="button"
                      size="sm"
                      variant="outline"
                      disabled={busy || !selectedUsers.length}
                    />
                  }
                >
                  {t("pages.membersAndGroups.moreActions")}
                  <HugeiconsIcon icon={ArrowDown01Icon} strokeWidth={2} />
                </DropdownMenuTrigger>
                <DropdownMenuContent>
                  <DropdownMenuGroup>
                    <DropdownMenuItem
                      onClick={() => setPendingBatchStatus("active")}
                    >
                      <HugeiconsIcon icon={PowerIcon} strokeWidth={2} />
                      {t("pages.membersAndGroups.enableMember")}
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      onClick={() => setPendingBatchStatus("disabled")}
                    >
                      <HugeiconsIcon icon={PowerOffIcon} strokeWidth={2} />
                      {t("pages.membersAndGroups.disableMember")}
                    </DropdownMenuItem>
                  </DropdownMenuGroup>
                </DropdownMenuContent>
              </DropdownMenu>
              <Button
                type="button"
                size="sm"
                variant="ghost"
                className="ms-auto"
                disabled={busy}
                onClick={clearSelection}
              >
                {t("resources.batch.clear")}
              </Button>
            </div>
          )}
          <MemberTable
            key={JSON.stringify([groupID, query, page, pageSize])}
            users={pageUsers}
            groupsByMember={groupsByMember}
            loading={loading}
            error={loadError}
            onRetry={() => {
              setLoading(true)
              reloadMembersAndGroups()
            }}
            selected={selectedIDs}
            onSelect={selectMembers}
            disabled={busy}
            currentUserID={currentUser?.id}
            savingID={savingID}
            onMemberDragStart={dragMember}
            onDragEnd={() => setDragging(null)}
            onViewDetails={setAccountUserID}
            onToggleStatus={toggleUserStatus}
            onToggleRole={toggleUserRole}
            onResetPassword={setPasswordResetUser}
            onDelete={queueMemberDeletion}
          />
          {!loading && (!loadError || users.length > 0) && (
            <TablePagination
              page={page}
              pageSize={pageSize}
              total={visibleUsers.length}
              itemCount={pageUsers.length}
              loading={loading}
              pageSizeOptions={["10", "20", "50", "100"]}
              onPageSizeChange={
                mobile
                  ? undefined
                  : (size) => {
                      setPageSize(size)
                      setPage(1)
                    }
              }
              onPrevious={() => setPage(page - 1)}
              onNext={() => setPage(page + 1)}
            />
          )}
        </Card>
      </div>

      {moveSelection && (
        <MoveMembersDialog
          groups={groups}
          members={moveSelection}
          saving={moving}
          onClose={() => setMoveSelection(null)}
          onMove={(target) =>
            saveMove({ kind: "member", members: moveSelection }, target)
          }
        />
      )}

      {passwordResetUser && (
        <ResetMemberPasswordDialog
          key={passwordResetUser.id}
          user={passwordResetUser}
          onClose={() => setPasswordResetUser(null)}
        />
      )}
      {accountUserID && (
        <AccountDialog
          key={accountUserID}
          userId={accountUserID}
          onClose={() => setAccountUserID(null)}
        />
      )}

      {activeGroupAction && (
        <GroupActionDialog
          key={`${activeGroupAction.action}-${activeGroupAction.group.id}`}
          {...activeGroupAction}
          groups={groups}
          users={users}
          onClose={() => setActiveGroupAction(null)}
          onSaved={(updated) => {
            if (updated) {
              setGroups((current) =>
                current.some((group) => group.id === updated.id)
                  ? current.map((group) =>
                      group.id === updated.id ? updated : group
                    )
                  : [...current, updated]
              )
            } else {
              if (selectedGroup?.id === activeGroupAction.group.id)
                selectGroup(null)
              setGroups((current) =>
                current.filter(
                  (group) => group.id !== activeGroupAction.group.id
                )
              )
            }
            reloadMembersAndGroups()
            setActiveGroupAction(null)
          }}
        />
      )}

      <Dialog
        open={createOpen}
        onOpenChange={(open) => {
          if (open) setCreateOpen(true)
          else closeCreateDialog()
        }}
      >
        <DialogContent
          data-form-layout=""
          className="sm:max-w-2xl"
          showCloseButton={!creating && !batchSaving}
        >
          <DialogHeader>
            <DialogTitle>
              {t(
                createdMembers.length
                  ? "pages.membersAndGroups.creationResult.title"
                  : "pages.membersAndGroups.bulk.addMember"
              )}
            </DialogTitle>
          </DialogHeader>
          {createdMembers.length > 0 && (
            <CreatedMembersResult members={createdMembers} />
          )}
          {createMode === "single" && createdMembers.length > 0 ? (
            <DialogFooter>
              <CopyCreatedMembersButton members={createdMembers} />
              <Button
                type="button"
                variant="outline"
                onClick={closeCreateDialog}
              >
                {t("common.close")}
              </Button>
            </DialogFooter>
          ) : (
            <Tabs
              className={createdMembers.length ? "shrink-0" : "min-h-0"}
              value={createMode}
              onValueChange={(value) => {
                if (!creating && !batchSaving)
                  setCreateMode(value as "single" | "bulk")
              }}
            >
              {createdMembers.length === 0 && (
                <TabsList
                  className="w-full"
                  aria-label={t("pages.membersAndGroups.bulk.addMember")}
                >
                  <TabsTrigger
                    value="single"
                    disabled={creating || batchSaving}
                  >
                    {t("pages.membersAndGroups.bulk.addOne")}
                  </TabsTrigger>
                  <TabsTrigger value="bulk" disabled={creating || batchSaving}>
                    {t("pages.membersAndGroups.bulk.addMany")}
                  </TabsTrigger>
                </TabsList>
              )}
              <TabsContent
                value="single"
                keepMounted
                className="min-h-0 flex-auto pt-3"
              >
                <form
                  className="flex max-h-full min-h-0 flex-col gap-6"
                  onSubmit={createUser}
                >
                  <DialogFormBody>
                    <Field>
                      <FieldLabel htmlFor="new-user-role">
                        {t("pages.membersAndGroups.bulk.role")}
                      </FieldLabel>
                      <Select
                        items={{
                          user: t("pages.membersAndGroups.bulk.member"),
                          admin: t("pages.membersAndGroups.bulk.administrator"),
                        }}
                        value={newUser.role}
                        onValueChange={(value) => {
                          if (value === null) return
                          setNewUser((current) => ({
                            ...current,
                            role: value as User["role"],
                            password: value === "admin" ? current.password : "",
                          }))
                        }}
                      >
                        <SelectTrigger id="new-user-role" className="w-full">
                          <SelectValue />
                        </SelectTrigger>
                        <SelectContent>
                          <SelectItem value="user">
                            {t("pages.membersAndGroups.bulk.member")}
                          </SelectItem>
                          <SelectItem value="admin">
                            {t("pages.membersAndGroups.bulk.administrator")}
                          </SelectItem>
                        </SelectContent>
                      </Select>
                    </Field>
                    <MemberGroupSelect
                      id="new-user-groups"
                      groups={groups}
                      value={newMemberGroupIDs}
                      onValueChange={setNewMemberGroupIDs}
                      disabled={creating || loading}
                    />
                    <Field>
                      <FieldLabel htmlFor="new-user-name">
                        {t("pages.membersAndGroups.bulk.name")}
                      </FieldLabel>
                      <ValidatedControl>
                        <Input
                          id="new-user-name"
                          value={newUser.name}
                          onChange={(event) =>
                            setNewUser((current) => ({
                              ...current,
                              name: event.target.value,
                            }))
                          }
                          required
                        />
                      </ValidatedControl>
                    </Field>
                    <Field>
                      <FieldLabel htmlFor="new-user-email">
                        {t("pages.membersAndGroups.bulk.email")}
                      </FieldLabel>
                      <ValidatedControl>
                        <Input
                          id="new-user-email"
                          type="email"
                          value={newUser.email}
                          onChange={(event) =>
                            setNewUser((current) => ({
                              ...current,
                              email: event.target.value,
                            }))
                          }
                          required
                        />
                      </ValidatedControl>
                    </Field>
                    {newUser.role === "admin" && (
                      <Field>
                        <FieldLabel htmlFor="new-user-password">
                          {t("pages.membersAndGroups.bulk.singlePassword")}
                        </FieldLabel>
                        <ValidatedControl>
                          <Input
                            id="new-user-password"
                            type="password"
                            autoComplete="new-password"
                            minLength={12}
                            value={newUser.password}
                            onChange={(event) =>
                              setNewUser((current) => ({
                                ...current,
                                password: event.target.value,
                              }))
                            }
                            required
                          />
                        </ValidatedControl>
                      </Field>
                    )}
                  </DialogFormBody>
                  <DialogFooter>
                    <Button
                      type="button"
                      variant="outline"
                      disabled={creating}
                      onClick={closeCreateDialog}
                    >
                      {t("pages.membersAndGroups.bulk.cancel")}
                    </Button>
                    <Button
                      type="submit"
                      loading={creating}
                      disabled={
                        creating ||
                        !newUser.name.trim() ||
                        !newUser.email.trim() ||
                        (newUser.role === "admin" &&
                          newUser.password.length < 12)
                      }
                    >
                      {t("pages.membersAndGroups.bulk.createOne")}
                    </Button>
                  </DialogFooter>
                </form>
              </TabsContent>
              <TabsContent
                value="bulk"
                keepMounted
                className="min-h-0 flex-auto pt-3"
              >
                {createOpen && (
                  <BulkAddMembersForm
                    initialGroupIDs={defaultGroups}
                    groups={groups}
                    existingEmails={users.map((user) => user.email)}
                    saving={batchSaving}
                    onSavingChange={setBatchSaving}
                    createdMembers={createdMembers}
                    onCreated={handleMembersCreated}
                    onClose={closeCreateDialog}
                  />
                )}
              </TabsContent>
            </Tabs>
          )}
        </DialogContent>
      </Dialog>

      <AlertDialog
        open={pendingBatchStatus !== null}
        onOpenChange={(open) => {
          if (!open && !batchUpdatingStatus) setPendingBatchStatus(null)
        }}
      >
        <AlertDialogContent>
          <form
            className="flex flex-col gap-6"
            onSubmit={confirmSelectedStatus}
          >
            <AlertDialogHeader>
              <AlertDialogTitle>
                {pendingBatchStatus &&
                  t(
                    pendingBatchStatus === "active"
                      ? "pages.membersAndGroups.enableMember"
                      : "pages.membersAndGroups.disableMember"
                  )}
              </AlertDialogTitle>
            </AlertDialogHeader>
            <AlertDialogDescription>
              {pendingBatchStatus &&
                t("pages.membersAndGroups.treeSelection.statusConfirm", {
                  action: t(
                    pendingBatchStatus === "active"
                      ? "pages.membersAndGroups.enableMember"
                      : "pages.membersAndGroups.disableMember"
                  ),
                  count: selectedUsers.length,
                })}
            </AlertDialogDescription>
            <AlertDialogFooter>
              <AlertDialogCancel type="button" disabled={batchUpdatingStatus}>
                {t("pages.membersAndGroups.cancelAction")}
              </AlertDialogCancel>
              <AlertDialogAction
                type="submit"
                variant={
                  pendingBatchStatus === "disabled" ? "destructive" : "default"
                }
                disabled={batchUpdatingStatus}
                loading={batchUpdatingStatus}
              >
                {t("pages.membersAndGroups.treeSelection.confirm")}
              </AlertDialogAction>
            </AlertDialogFooter>
          </form>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog
        open={pendingMemberAction !== null}
        onOpenChange={(open) => {
          if (!open && !savingID) {
            setPendingMemberAction(null)
          }
        }}
      >
        <AlertDialogContent>
          <form className="flex flex-col gap-6" onSubmit={confirmMemberAction}>
            <AlertDialogHeader>
              <AlertDialogTitle>
                {pendingMemberAction &&
                  t(`pages.membersAndGroups.${pendingMemberAction.action}`)}
              </AlertDialogTitle>
            </AlertDialogHeader>
            <AlertDialogDescription>
              {pendingMemberAction &&
                t(
                  pendingMemberAction.action === "deleteMember"
                    ? "pages.membersAndGroups.confirmDeleteMember"
                    : "pages.membersAndGroups.confirmMemberAction",
                  {
                    action: t(
                      `pages.membersAndGroups.${pendingMemberAction.action}`
                    ),
                    member: pendingMemberAction.user.name,
                    email: pendingMemberAction.user.email,
                  }
                )}
            </AlertDialogDescription>
            <AlertDialogFooter>
              <AlertDialogCancel type="button" disabled={Boolean(savingID)}>
                {t("pages.membersAndGroups.cancelAction")}
              </AlertDialogCancel>
              <AlertDialogAction
                type="submit"
                variant={
                  pendingMemberAction?.action === "disableMember" ||
                  pendingMemberAction?.action === "deleteMember" ||
                  pendingMemberAction?.action === "removeAdministrator"
                    ? "destructive"
                    : "default"
                }
                disabled={!pendingMemberAction || Boolean(savingID)}
                loading={Boolean(savingID)}
              >
                {pendingMemberAction &&
                  t(`pages.membersAndGroups.${pendingMemberAction.action}`)}
              </AlertDialogAction>
            </AlertDialogFooter>
          </form>
        </AlertDialogContent>
      </AlertDialog>
    </section>
  )
}
