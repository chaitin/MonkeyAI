import assert from "node:assert/strict"
import test from "node:test"

import { ROOT_GROUP_ID } from "../src/lib/member-groups.ts"
import {
  announcementAttempt,
  loadAudience,
  notificationPageSizes,
} from "../src/lib/notifications.ts"
import { pageNumbers } from "../src/lib/pagination.ts"
import { tableQueryState } from "../src/lib/table-query.ts"

test("announcement retries reuse a request ID for the same content and audience only", () => {
  const draft = { title: " 标题 ", body: " **正文** " }
  const recipients = { userIds: ["b", "a", "b"], groupIds: ["c", "d"] }
  const first = announcementAttempt(draft, recipients)
  const payload = JSON.parse(first.body)
  assert.ok(payload.request_id)
  assert.deepEqual(payload, {
    request_id: first.id,
    title: "标题",
    body: "**正文**",
    user_ids: ["a", "b"],
    group_ids: ["c", "d"],
  })
  const retry = announcementAttempt(
    { title: "标题", body: "**正文**" },
    { userIds: ["a", "b"], groupIds: ["d", "c"] },
    first
  )
  assert.deepEqual(retry, first)
  assert.notEqual(
    announcementAttempt({ ...draft, body: "new" }, recipients, first).id,
    first.id
  )
  assert.notEqual(
    announcementAttempt({ ...draft, title: "new" }, recipients, first).id,
    first.id
  )
  assert.notEqual(
    announcementAttempt(draft, { ...recipients, userIds: [] }, first).id,
    first.id
  )
  const all = announcementAttempt(
    draft,
    { groupIds: [ROOT_GROUP_ID], userIds: [] },
    first
  )
  assert.notEqual(first.id, all.id)
  assert.deepEqual(JSON.parse(all.body).user_ids, [])
  assert.deepEqual(JSON.parse(all.body).group_ids, [ROOT_GROUP_ID])
})

test("the announcement picker preserves all memberships, the root and active members only", async (t) => {
  t.mock.method(globalThis, "fetch", async (path) => {
    if (path === "/api/admin/v1/users")
      return Response.json({
        users: [
          { id: "a", name: "Member", status: "active" },
          { id: "b", status: "disabled" },
          { id: "c", email: "c@example.com", status: "active" },
        ],
      })
    assert.equal(path, "/api/admin/v1/groups")
    return Response.json({
      groups: [
        { id: ROOT_GROUP_ID, name: "Root", member_ids: ["c"] },
        {
          id: "p",
          name: "Parent",
          parent_id: ROOT_GROUP_ID,
          member_ids: ["a", "b"],
        },
        { id: "s", name: "Subgroup", parent_id: "p", member_ids: ["a"] },
      ],
    })
  })
  const { groups, users } = await loadAudience(new AbortController().signal)
  assert.equal(groups[0].id, ROOT_GROUP_ID)
  assert.equal(groups[2].parentId, "p")
  assert.deepEqual(
    users.map((user) => user.id),
    ["a", "c"]
  )
  assert.deepEqual(users[0].groupIds, ["p", "s"])
  assert.deepEqual(users[1].groupIds, [ROOT_GROUP_ID])
})

test("notification paging keeps endpoints and neighbours with its own page size choices", () => {
  assert.deepEqual(pageNumbers(1, 1), [1])
  assert.deepEqual(pageNumbers(2, 5), [1, 2, 3, 5])
  assert.deepEqual(pageNumbers(5, 12), [1, 4, 5, 6, 12])
  assert.deepEqual(pageNumbers(12, 12), [1, 11, 12])
  const parse = (size) =>
    tableQueryState("page_size=" + size, [], 20, notificationPageSizes).pageSize
  for (const size of [10, 20, 50, 100]) assert.equal(parse(size), size)
  for (const size of ["", 1, 200, 500]) assert.equal(parse(size), 20)
  assert.equal(tableQueryState("page_size=10", []).pageSize, 50)
})
