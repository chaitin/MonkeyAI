import { api } from "./api.ts"
import {
  directGroupsByMember,
  ROOT_GROUP_ID,
  type MemberGroup,
} from "./member-groups.ts"
import type { GroupSelectionValue } from "./group-selection.ts"
import type { NotificationContent } from "./notification-content.ts"

export const notificationsPath = "/api/admin/v1/notifications"
export const notificationPageSizes = ["10", "20", "50", "100"] as const
export const notificationKinds = [
  "announcement",
  "approval",
  "feedback",
] as const

export type NotificationSummary = {
  id: string
  kind: (typeof notificationKinds)[number]
  source_id: string | null
  title: string
  actor_id: string
  actor_name: string
  recipient_count: number
  read_count: number
  created_at: string
}

export type NotificationPage<T> = {
  items: T[]
  total: number
  page: number
  page_size: number
}

export type NotificationDetail = NotificationSummary & {
  body: string
}

export type NotificationRecipient = {
  user_id: string
  user_name: string
  user_email: string
  read_at: string | null
}

type Member = {
  id: string
  name: string
  email: string
  avatar_url?: string | null
  status: "active" | "disabled"
}

export async function loadAudience(signal: AbortSignal) {
  const [{ users }, { groups }] = await Promise.all([
    api<{ users: Member[] }>("/api/admin/v1/users", { signal }),
    api<{ groups: MemberGroup[] }>("/api/admin/v1/groups", { signal }),
  ])
  const memberships = directGroupsByMember(groups, new Intl.Collator())
  return {
    groups: groups.map(({ id, name, parent_id }) => ({
      id,
      name,
      parentId: parent_id,
    })),
    users: users
      .filter((user) => user.status === "active")
      .map((user) => ({
        id: user.id,
        name: user.name || user.email || user.id,
        email: user.email,
        avatarUrl: user.avatar_url,
        groupIds: memberships.get(user.id)?.map((group) => group.id) ?? [
          ROOT_GROUP_ID,
        ],
      })),
  }
}

export type NotificationAudience = Awaited<ReturnType<typeof loadAudience>>

// Track the original request across ambiguous failures and returns to the editor.
export function announcementAttempt(
  draft: NotificationContent,
  selection: GroupSelectionValue,
  previous?: { payload: string; id: string }
) {
  const content = {
    title: draft.title.trim(),
    body: draft.body.trim(),
    group_ids: [...new Set(selection.groupIds)].sort(),
    user_ids: [...new Set(selection.userIds)].sort(),
  }
  const payload = JSON.stringify(content)
  const id = previous?.payload === payload ? previous.id : crypto.randomUUID()
  return { payload, id, body: JSON.stringify({ request_id: id, ...content }) }
}
