import { compareByName, type MemberGroup } from "./member-groups.ts"

type MemberTree = {
  roots: MemberGroup[]
  children: Map<string, MemberGroup[]>
  counts: Map<string, number>
}

type MemberTreeRow = {
  key: string
  level: number
  group: MemberGroup
  count: number
  expanded: boolean
  hasChildren: boolean
}

// Index memberships once; a row never scans the complete user/group arrays.
export function buildMemberTree(
  groups: MemberGroup[],
  collator: Intl.Collator
): MemberTree {
  const groupsByID = new Map(groups.map((group) => [group.id, group]))
  const children = new Map<string, MemberGroup[]>()
  const memberSets = new Map<string, Set<string>>()
  const counts = new Map<string, number>()
  const remainingChildren = new Map<string, number>()

  for (const group of groups) {
    if (group.parent_id !== null) {
      const siblings = children.get(group.parent_id) ?? []
      siblings.push(group)
      children.set(group.parent_id, siblings)
    }
    memberSets.set(group.id, new Set(group.member_ids))
  }
  for (const siblings of children.values()) {
    siblings.sort((a, b) => compareByName(a, b, collator))
  }

  // Merge smaller sets into larger ones, preserving cross-group deduplication.
  // Store counts before reusing a child's set, and avoid recursive stack limits.
  const ready: MemberGroup[] = []
  for (const group of groups) {
    const size = children.get(group.id)?.length ?? 0
    remainingChildren.set(group.id, size)
    if (!size) ready.push(group)
  }
  for (let index = 0; index < ready.length; index++) {
    const group = ready[index]
    const ids = memberSets.get(group.id)!
    counts.set(group.id, ids.size)
    const parent =
      group.parent_id === null ? undefined : groupsByID.get(group.parent_id)
    if (!parent) continue
    let larger = memberSets.get(parent.id)!
    let smaller = ids
    if (larger.size < smaller.size) [larger, smaller] = [smaller, larger]
    for (const id of smaller) larger.add(id)
    memberSets.set(parent.id, larger)
    memberSets.delete(group.id)
    const remaining = remainingChildren.get(parent.id)! - 1
    remainingChildren.set(parent.id, remaining)
    if (!remaining) ready.push(parent)
  }
  return {
    roots: groups.filter((group) => group.parent_id === null),
    children,
    counts,
  }
}

export function flattenMemberTree(
  tree: MemberTree,
  collapsed: ReadonlySet<string>
): MemberTreeRow[] {
  const rows: MemberTreeRow[] = []
  const visited = new Set<string>()
  const stack = tree.roots.map((group) => ({ group, level: 0 })).reverse()
  while (stack.length) {
    const { group, level } = stack.pop()!
    if (visited.has(group.id)) continue
    visited.add(group.id)
    const children = tree.children.get(group.id) ?? []
    const expanded = children.length > 0 && !collapsed.has(group.id)
    rows.push({
      key: `group:${group.id}`,
      group,
      level,
      expanded,
      hasChildren: children.length > 0,
      count: tree.counts.get(group.id) ?? 0,
    })
    if (!expanded) continue
    for (let index = children.length - 1; index >= 0; index--) {
      stack.push({ group: children[index], level: level + 1 })
    }
  }
  return rows
}
