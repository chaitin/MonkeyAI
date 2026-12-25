import assert from "node:assert/strict"
import test from "node:test"
import { buildMemberTree, flattenMemberTree } from "../src/lib/member-tree.ts"
import { groupMemberIDs } from "../src/lib/member-groups.ts"

const collator = new Intl.Collator("en-US", {
  sensitivity: "base",
  numeric: true,
})
const group = (id, parent_id, member_ids = [], name = id) => ({
  id,
  parent_id,
  member_ids,
  name,
  actions: ["rename", "move"],
  allow_add_members: true,
})
const groups = [
  group("root", null, ["d", "d"]),
  group("g10", "root", ["c"], "Group 10"),
  group("g2", "root", ["b", "a", "a"], "Group 2"),
  group("child", "g2", ["a", "missing"]),
]

test("分组树只显示分组，保留自然排序，成员按子树去重", () => {
  const tree = buildMemberTree(groups, collator)
  assert.deepEqual(
    tree.children.get("root").map((g) => g.id),
    ["g2", "g10"]
  )
  assert.deepEqual(
    flattenMemberTree(tree, new Set()).map((row) => row.group.id),
    ["root", "g2", "child", "g10"]
  )
  assert.deepEqual(
    flattenMemberTree(tree, new Set(["g2"])).map((row) => row.group.id),
    ["root", "g2", "g10"]
  )
  assert.deepEqual(groupMemberIDs(groups, "g2"), new Set(["a", "b", "missing"]))
  assert.equal(tree.counts.get("child"), 2)
  assert.equal(tree.counts.get("g2"), 3)
  assert.equal(tree.counts.get("root"), 5)
  assert.deepEqual(groups[2].member_ids, ["b", "a", "a"])
})

test("deep trees compute and flatten without recursive stack growth", () => {
  const depth = 10000
  const deep = Array.from({ length: depth }, (_, index) =>
    group(
      String(index),
      index === 0 ? null : String(index - 1),
      index === depth - 1 ? ["a"] : []
    )
  )
  const tree = buildMemberTree(deep, collator)
  assert.equal(tree.counts.get("0"), 1)
  assert.equal(tree.counts.get(String(depth - 1)), 1)
  const rows = flattenMemberTree(tree, new Set())
  assert.equal(rows.length, depth)
  assert.equal(rows.at(-1).level, depth - 1)
  assert.equal(rows.at(-1).key, `group:${depth - 1}`)
  assert.equal(rows.at(-1).hasChildren, false)
})
