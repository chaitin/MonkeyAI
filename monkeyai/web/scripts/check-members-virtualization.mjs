import assert from "node:assert/strict"
import { readFile, stat } from "node:fs/promises"
import path from "node:path"
import { fileURLToPath } from "node:url"
import { chromium } from "playwright-core"

const executablePath = process.env.CHROME_BIN
if (!executablePath) throw new Error("请设置 CHROME_BIN；先执行 pnpm build")
const dist = fileURLToPath(new URL("../dist/", import.meta.url))
const browser = await chromium.launch({
  executablePath,
  args: ["--no-sandbox", "--disable-dev-shm-usage"],
})
try {
  const page = await browser.newPage({
    viewport: { width: 1440, height: 1000 },
    locale: "zh-CN",
  })
  page.setDefaultTimeout(10000)
  const errors = []
  page.on("pageerror", (error) => errors.push(error.message))
  const size = 10000
  const id = (index) => `user-${String(index).padStart(5, "0")}`
  const users = Array.from({ length: size }, (_, index) => ({
    id: id(index),
    name: `成员${String(index).padStart(5, "0")}`,
    email: `user${index}@example.com`,
    role: index === 0 ? "admin" : "user",
    status: "active",
    joined_at: "2026-01-01T00:00:00Z",
  }))
  const group = (id, parent_id, name, member_ids = []) => ({
    id,
    parent_id,
    name,
    member_ids,
    supervisor_ids: [],
    actions: ["add-subgroup", "rename", "adjust-members", "move", "delete"],
    allow_add_members: true,
  })
  const groups = [
    group(
      "root",
      null,
      "性能测试团队",
      users
        .filter((_, index) => ![0, 3, 4, 5, 6].includes(index))
        .map((user) => user.id)
    ),
    group("a", "root", "部门 A", [id(3), id(4)]),
    group("b", "root", "部门 B", [id(5)]),
    group("a1", "a", "小组 A1", [id(3), id(6)]),
    ...Array.from({ length: 200 }, (_, index) =>
      group(`empty-${index}`, "b", `空组 ${index}`)
    ),
    ...Array.from({ length: 24 }, (_, index) =>
      group(`badge-${index}`, "b", `用于检查换行的很长的分组名称 ${index}`, [
        id(0),
      ])
    ),
  ]
  groups[0].actions = ["add-subgroup"]
  groups[0].allow_add_members = false
  users[3].supervised_groups = [{ id: "a", name: "部门 A" }]
  users[8].name = "长姓名".repeat(40)
  const writes = []
  await page.route("**/*", async (route) => {
    const request = route.request(),
      url = new URL(request.url()),
      pathname = url.pathname
    const json = (body) =>
      route.fulfill({
        contentType: "application/json",
        body: JSON.stringify(body),
      })
    if (pathname.startsWith("/api/")) {
      if (request.method() !== "GET") {
        const body = request.postData() ? request.postDataJSON() : null
        writes.push({ pathname, method: request.method(), body })
        if (pathname.endsWith("/reset-password"))
          return json({ password: "temporary-test-password" })
        if (request.method() === "PATCH" && pathname.includes("/users/")) {
          const user = users.find(
            (user) => user.id === pathname.split("/").at(-1)
          )
          assert.ok(user)
          Object.assign(user, body)
          return json(user)
        }
        if (request.method() === "DELETE" && pathname.includes("/users/")) {
          const deleted = pathname.split("/").at(-1)
          const index = users.findIndex((user) => user.id === deleted)
          assert.notEqual(index, -1)
          users.splice(index, 1)
          for (const group of groups)
            group.member_ids = group.member_ids.filter(
              (value) => value !== deleted
            )
          return json({})
        }
        if (pathname.endsWith("/groups/move")) {
          assert.equal(body.target_id, "b")
          for (const member of body.members) {
            for (const group of groups) {
              if (
                member.source_group_id === group.id ||
                group.parent_id === null
              )
                group.member_ids = group.member_ids.filter(
                  (id) => id !== member.id
                )
            }
            const target = groups.find((group) => group.id === body.target_id)
            if (!target.member_ids.includes(member.id))
              target.member_ids.push(member.id)
          }
          return json({})
        }
        throw new Error(`Unexpected mutation ${request.method()} ${pathname}`)
      }
      if (pathname.endsWith("/session"))
        return json({ authenticated: true, user: users[0] })
      if (pathname.endsWith("/branding"))
        return json({ product_name: "MonkeyAI" })
      if (pathname.endsWith("/license/status")) return json({ state: "valid" })
      if (pathname.endsWith("/users")) return json({ users })
      if (pathname.endsWith("/groups")) return json({ groups })
      if (pathname.endsWith("/settings")) return json({ settings: [] })
      return json({ items: [] })
    }
    const requested = path.resolve(dist, `.${pathname}`)
    const exists =
      requested.startsWith(dist) &&
      (await stat(requested)
        .then((s) => s.isFile())
        .catch(() => false))
    const file = exists ? requested : path.join(dist, "index.html")
    const types = {
      ".html": "text/html",
      ".js": "text/javascript",
      ".css": "text/css",
      ".png": "image/png",
      ".webp": "image/webp",
      ".woff2": "font/woff2",
    }
    return route.fulfill({
      contentType: types[path.extname(file)] || "application/octet-stream",
      body: await readFile(file),
    })
  })
  const button = (name, scope = page) =>
    scope.getByRole("button", { name, exact: true })
  const menu = (name) => page.getByRole("menuitem", { name, exact: true })
  const tree = page.locator('ul[aria-label="分组"]')
  const branch = (key) => tree.locator('[data-virtual-key="group:' + key + '"]')
  const groupButton = (key) => branch(key).locator("button[aria-pressed]")
  const table = page.getByRole("table", { name: "成员", exact: true })
  const rows = table.locator("tbody tr")
  const row = (index) =>
    rows.filter({ hasText: "user" + index + "@example.com" })
  const check = (index) => row(index).getByRole("checkbox")
  const selectPage = table.getByRole("checkbox", { name: "全选本页成员" })
  const rootButton = groupButton("root")
  const search = page.getByLabel("搜索成员", { exact: true })
  const dialog = page.getByRole("dialog")
  const confirm = page.getByRole("alertdialog")
  const status = page.locator('section > [role="status"]')
  const scrollTree = async (end) =>
    tree.evaluate((node, end) => {
      const viewport = node.closest('[data-slot="scroll-area-viewport"]')
      viewport.scrollTop = end ? viewport.scrollHeight : 0
    }, end)
  const assertBounded = async () => {
    const counts = {
      members: await rows.count(),
      groups: await tree.locator("li").count(),
      dom: await page.locator("*").count(),
    }
    assert.equal(counts.members, 10)
    assert.ok(
      counts.groups > 0 && counts.groups < 80 && counts.dom < 3500,
      JSON.stringify(counts)
    )
    return counts
  }
  await page.goto("http://admin.test/admin/settings/members")
  await row(0).waitFor()
  await groupButton("a1").waitFor()
  const initial = await assertBounded()
  assert.deepEqual((await table.locator("th").allTextContents()).slice(3, 5), [
    "角色",
    "状态",
  ])
  const roleCell = (index) => row(index).locator("td").nth(3)
  const statusCell = (index) => row(index).locator("td").nth(4)
  assert.equal(await roleCell(0).innerText(), "超级管理员")
  assert.equal(await statusCell(0).innerText(), "正常")
  assert.ok((await branch("root").textContent()).includes("10000"))
  assert.equal(await tree.locator('[data-virtual-key^="member:"]').count(), 0)
  const toggleA = button("展开或折叠 部门 A", branch("a"))
  const groupMenu = branch("a").getByRole("button", { name: /分组操作/ })
  const appearance = (locator) =>
    locator.evaluate(async (el) => {
      await Promise.allSettled(
        el.getAnimations().map((animation) => animation.finished)
      )
      const style = getComputedStyle(el)
      return {
        background: style.backgroundColor,
        marker: style.backgroundImage,
        opacity: style.opacity,
        color: style.color,
      }
    })
  await page.evaluate(() => document.fonts.ready)
  const allMembers = page.getByRole("button", { name: /^全部成员/ })
  assert.equal(await allMembers.count(), 0)
  assert.equal(await rootButton.getAttribute("aria-pressed"), "true")
  assert.equal(await tree.locator("li").first().getAttribute("aria-level"), "1")
  const before = await rootButton.boundingBox()
  await rootButton.hover()
  assert.deepEqual(
    await rootButton.boundingBox(),
    before,
    "人数和菜单切换不应改变组名宽度"
  )
  await groupButton("a").hover()
  const branchStyle = await appearance(branch("a").locator(":scope > div"))
  assert.notEqual(
    (await appearance(groupButton("a"))).background,
    branchStyle.background
  )
  assert.equal((await appearance(groupMenu)).opacity, "1")
  await groupMenu.hover()
  assert.notEqual(
    (await appearance(groupMenu)).background,
    branchStyle.background
  )
  await toggleA.click()
  await groupButton("a1").waitFor({ state: "hidden" })
  assert.equal(await rootButton.getAttribute("aria-pressed"), "true")
  await groupButton("a").click()
  await row(6).waitFor()
  assert.equal(await rootButton.getAttribute("aria-pressed"), "false")
  await page.mouse.move(0, 0)
  assert.equal((await appearance(groupMenu)).opacity, "0")
  const selectedGroup = await appearance(branch("a").locator(":scope > div"))
  assert.equal(selectedGroup.marker, "none")
  assert.equal(selectedGroup.background, branchStyle.background)
  assert.equal(await rows.count(), 3)
  assert.equal(await roleCell(3).innerText(), "分组主管")
  assert.equal(await toggleA.getAttribute("aria-expanded"), "false")
  await button("全部展开").click()
  await groupButton("a1").waitFor()
  await button("全部折叠").click()
  await groupButton("a").waitFor({ state: "hidden" })
  await button("全部展开").click()
  await check(3).click()
  await groupButton("a1").click()
  assert.equal(await check(3).getAttribute("aria-checked"), "false")
  const trail = page.locator(
    '[data-slot="card-header"] [data-slot="breadcrumb-list"]'
  )
  assert.deepEqual(
    await trail.locator('[data-slot="breadcrumb-item"]').allTextContents(),
    ["性能测试团队", "部门 A", "小组 A1"]
  )
  assert.equal(
    await trail.locator('button, a, [aria-haspopup], [role="link"]').count(),
    0
  )
  assert.equal(await groupButton("a1").getAttribute("aria-pressed"), "true")
  assert.equal(await rows.count(), 2)
  await rootButton.click()
  assert.equal(await rootButton.getAttribute("aria-pressed"), "true")
  assert.equal(await trail.innerText(), "全部成员")
  await button("管理分组").click()
  assert.equal(await menu("删除分组").isDisabled(), true)
  assert.equal(await menu("创建子分组").isEnabled(), true)
  await page.keyboard.press("Escape")
  await page.getByRole("menu").waitFor({ state: "hidden" })
  await page.mouse.move(0, 0)
  await toggleA.focus()
  await page.keyboard.press("Tab")
  assert.equal((await appearance(groupMenu)).opacity, "1")
  await page.keyboard.press("Tab")
  assert.ok(await groupMenu.evaluate((el) => el.matches(":focus-visible")))
  await page.keyboard.press("Enter")
  await menu("修改名称").waitFor()
  assert.equal((await appearance(groupMenu)).opacity, "1")
  await scrollTree(true)
  await tree
    .locator("li")
    .filter({ hasText: "用于检查换行的很长的分组名称 23" })
    .waitFor()
  assert.equal(await branch("a").count(), 1)
  await assertBounded()
  await page.keyboard.press("Escape")
  await scrollTree(false)
  await groupButton("a").waitFor()
  await row(0)
    .getByRole("button", { name: /所属分组/ })
    .click()
  await page.locator('[data-slot="popover-content"]').waitFor()
  assert.equal(
    await page.locator('[data-slot="popover-content"] li').count(),
    24
  )
  await page.keyboard.press("Escape")
  await selectPage.click()
  assert.equal((await appearance(row(1).locator("td").first())).marker, "none")
  assert.equal(
    await table.locator('tbody [role="checkbox"][aria-checked=true]').count(),
    10
  )
  await check(1).click()
  assert.equal(await selectPage.getAttribute("aria-checked"), "mixed")
  await button("取消选择").click()
  await check(0).click()
  assert.equal(await button("更多操作").isDisabled(), true)
  await button("移动分组").click()
  await dialog.getByText(/只加入目标分组/).waitFor()
  await button("取消", dialog).click()
  await check(1).click()
  await button("下一页").click()
  await check(12).click()
  await button("上一页").click()
  assert.equal(await check(1).getAttribute("aria-checked"), "true")
  await button("更多操作").click()
  await menu("禁用").click()
  assert.match(await confirm.innerText(), /2 位成员/)
  await confirm.locator('button[type="submit"]').click()
  await confirm.waitFor({ state: "hidden" })
  assert.deepEqual(
    writes
      .filter((w) => w.method === "PATCH")
      .map((w) => [w.pathname.split("/").at(-1), w.body.status]),
    [
      [id(1), "disabled"],
      [id(12), "disabled"],
    ]
  )
  assert.equal(await roleCell(1).innerText(), "普通成员")
  assert.equal(await statusCell(1).innerText(), "禁用")
  const rowColor = (index) =>
    row(index).evaluate((el) => getComputedStyle(el).color)
  assert.notEqual(await rowColor(1), await rowColor(2))
  const disabledName = row(1).locator(".account-user-link")
  const muted = await rowColor(1)
  await disabledName.hover()
  assert.equal(await rowColor(1), muted)
  assert.notEqual((await appearance(disabledName)).color, muted)
  const memberMenu = row(1).locator('button[aria-haspopup="menu"]')
  await memberMenu.hover()
  assert.notEqual(
    (await appearance(memberMenu)).background,
    (await appearance(row(1))).background
  )
  await memberMenu.click()
  await menu("启用").click()
  await button("启用", confirm).click()
  await confirm.waitFor({ state: "hidden" })
  assert.equal(await statusCell(1).innerText(), "正常")
  assert.equal(await rowColor(1), await rowColor(2))
  await row(0).locator('button[aria-haspopup="menu"]').click()
  assert.equal(await menu("禁用").isDisabled(), true)
  await menu("重置密码").click()
  await confirm.locator('[data-slot="alert-dialog-action"]').click()
  assert.equal(
    await page.locator("#member-generated-password").inputValue(),
    "temporary-test-password"
  )
  await button("关闭", confirm).click()
  await button("下一页").click()
  await check(11).click()
  await search.fill("成员09999")
  await row(size - 1).waitFor()
  assert.equal(await rows.count(), 1)
  assert.equal(await button("取消选择").count(), 0)
  await search.fill("no-such-member")
  await page.getByText("没有找到成员", { exact: true }).waitFor()
  assert.equal(await rows.locator("td").getAttribute("colspan"), "7")
  await search.fill("USER3@example.com")
  await row(3).waitFor()
  const avatar = row(3).locator('[draggable="true"]')
  await avatar.dragTo(groupButton("b"))
  await button("取消", status).click()
  const moves = () => writes.filter((w) => w.pathname.endsWith("/groups/move"))
  assert.equal(moves().length, 0)
  await avatar.dragTo(groupButton("b"))
  await button("保存", status).click()
  await status.waitFor({ state: "hidden" })
  assert.deepEqual(moves()[0].body.members, [{ id: id(3) }])
  assert.ok(groups.find((g) => g.id === "a").member_ids.includes(id(3)))
  await groupButton("a").click()
  assert.equal(await search.inputValue(), "")
  await check(3).click()
  await check(6).click()
  await button("移动分组").click()
  await dialog.getByText(/仅直属成员/).waitFor()
  await page.locator("#move-members-target").click()
  await page
    .getByText("部门 B", { exact: true })
    .filter({ visible: true })
    .last()
    .click()
  await button("移动", dialog).click()
  await dialog.waitFor({ state: "hidden" })
  assert.deepEqual(moves()[1].body.members, [
    { id: id(3), source_group_id: "a" },
    { id: id(6) },
  ])
  assert.deepEqual(groups.find((g) => g.id === "a").member_ids, [id(4)])
  assert.deepEqual(groups.find((g) => g.id === "a1").member_ids, [id(3), id(6)])
  await groupButton("a").dragTo(groupButton("a1"))
  assert.equal(await status.count(), 0)
  await groupButton("a1").dragTo(groupButton("b"))
  await button("取消", status).click()
  assert.equal(moves().length, 2)
  await rootButton.click()
  await row(9).locator('button[aria-haspopup="menu"]').click()
  await menu("删除成员").click()
  await button("删除成员", confirm).click()
  await row(9).waitFor({ state: "hidden" })
  assert.equal(users.length, size - 1)
  for (const width of [390, 320]) {
    await page.setViewportSize({ width, height: 844 })
    await button("分组").click()
    assert.equal(await rootButton.getAttribute("aria-pressed"), "true")
    assert.equal(await allMembers.count(), 0)
    await groupButton("a1").click()
    await dialog.waitFor({ state: "hidden" })
    assert.equal(await rows.count(), 2)
    assert.equal(await table.locator("th").count(), 3)
    if (width === 390) {
      await button("分组").click()
      await rootButton.click()
      await dialog.waitFor({ state: "hidden" })
    } else {
      await button("全部成员").click()
    }
    await row(8).waitFor()
    assert.ok(
      await page.evaluate(() =>
        [
          document.documentElement,
          document.querySelector('[data-slot="console-content"]'),
          document.querySelector("table"),
        ].every((el) => el.scrollWidth <= el.clientWidth + 1)
      )
    )
  }
  assert.deepEqual(errors, [])
  console.log(
    "通过：一万名成员的分组联动、折叠、权限、跨页勾选、批量操作、移动确认、搜索及窄屏检查。首屏节点：",
    initial
  )
} finally {
  await browser.close()
}
