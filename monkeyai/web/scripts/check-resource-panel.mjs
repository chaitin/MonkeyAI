import assert from "node:assert/strict"
import { readFile, stat } from "node:fs/promises"
import path from "node:path"
import { fileURLToPath } from "node:url"
import { chromium } from "playwright-core"
const dist = fileURLToPath(new URL("../dist/", import.meta.url))
const browser = await chromium.launch({
  executablePath: process.env.CHROME_BIN,
})
try {
  const page = await browser.newPage({ locale: "zh-CN" })
  await page.clock.setFixedTime(new Date("2026-11-11T12:00:00+08:00"))
  const errors = []
  const queries = []
  const details = Promise.withResolvers()
  const calls = (urls = queries) => urls.map((u) => u.pathname.split("/").pop()).sort()
  let failRanking = true
  const expertID = "10000000-0000-4000-8000-000000000001"
  page.on("pageerror", (e) => errors.push(e.message))
  await page.addInitScript(() =>
    localStorage.setItem("monkeyai-admin-language", "zh-CN")
  )
  await page.route("**/*", async (route) => {
    const u = new URL(route.request().url())
    if (u.pathname.endsWith("/statistics/groups"))
      return route.fulfill({ json: { items: [{ id: "team", name: "研发部" }] } })
    if (u.pathname === `/api/admin/v1/experts/${expertID}/avatar`)
      return route.fulfill({ path: path.join(dist, "logo-light.png") })
    if (
      u.pathname.startsWith(
        "/api/admin/v1/statistics/session-reporting/resources/"
      )
    ) {
      queries.push(u)
      const kind = u.searchParams.get("kind")
      const days = u.searchParams.get("days")
      const skill = kind === "skill"
      const expert = kind === "expert" && days === "7"
      const counts = { users: 1, tasks: 2, uses: 3 }
      const row = {
        key: "id",
        name: "验收技能",
        observed: true,
        source: "builtin",
        users: 1,
        tasks: 9,
        uses: 12,
        failed: 1,
        known: 12,
        p95: null,
      }
      const items = skill ? [row] : []
      if (skill && days === "1") {
        for (let i = 1; i <= 10; i++)
          items.push({
            ...row,
            ...counts,
            key: "other-" + i,
            name: "其他技能" + i,
            failed: i === 10 ? 3 : 0,
            known: 3,
          })
      }
      if (expert)
        items.push({
          key: expertID,
          name: "验收专家",
          source: "local",
          observed: true,
          ...counts,
        })
      if (kind === "rule")
        items.push({
          key: "missing",
          name: "未覆盖规则",
          observed: false,
          users: null,
          tasks: null,
          uses: null,
        })
      if (u.pathname.endsWith("/items")) {
        if (queries.filter((q) => q.pathname === u.pathname).length === 1) {
          await details.promise
          return route.fulfill({ status: 503, json: {} })
        }
        return route.fulfill({ json: { enabled: true, items } })
      }
      if (u.pathname.endsWith("/ranking")) {
        if (days === "1" && failRanking) {
          failRanking = false
          return route.fulfill({ status: 503, json: {} })
        }
        return route.fulfill({
          json: {
            enabled: true,
            items: items
              .filter((r) => r.uses > 0)
              .slice(0, 10)
              .map(({ key, name, source, uses }) => ({
                key,
                name,
                source,
                uses,
              })),
          },
        })
      }
      return route.fulfill({
        json: {
          enabled: true,
          summary_observed: skill || expert,
          summary: skill
            ? { resources: 1, users: 1, tasks: 9, uses: 12 }
            : expert
              ? { resources: 1, ...counts }
              : { resources: null, users: null, tasks: null, uses: null },
          coverage_from: null,
          usage_from: null,
          card_trend: skill
            ? [
                { day: "2026-10-31", resources: 1, users: 1, tasks: 4, uses: 5 },
                { day: "2026-11-01", resources: 1, users: 1, tasks: 5, uses: 7 },
              ]
            : [],
          trend: skill
            ? [{ day: "2026-11-01", tasks: 9, users: 1, uses: 12 }]
            : [],
          tools: [],
        },
      })
    }
    if (u.pathname.startsWith("/api/"))
      return route.fulfill({
        json: u.pathname.endsWith("/session")
          ? {
              authenticated: true,
              user: {
                id: "admin",
                name: "管理员",
                role: "admin",
                status: "active",
              },
            }
          : u.pathname.endsWith("/license/status")
            ? { state: "valid" }
            : {},
      })
    const p = path.resolve(dist, "." + u.pathname)
    const f =
      p.startsWith(dist) && (await stat(p).catch(() => null))?.isFile()
        ? p
        : path.join(dist, "index.html")
    return route.fulfill({
      body: await readFile(f),
      contentType:
        {
          ".js": "text/javascript",
          ".html": "text/html",
          ".css": "text/css",
          ".svg": "image/svg+xml",
          ".woff2": "font/woff2",
        }[path.extname(f)] || "application/octet-stream",
    })
  })
  await page.goto("http://task-preview.test/admin/statistics/ai-behavior")
  await page
    .getByRole("heading", { name: "资源", exact: true, level: 1 })
    .waitFor()
  const ranking = page.getByRole("list", { name: "技能 TOP 10" })
  const summary = page.getByRole("group", { name: "活跃技能数" })
  await summary.locator("strong").waitFor()
  assert.equal(await summary.locator('[data-slot="chart"]').count(), 0)
  const skillRow = ranking.getByRole("button", { name: /验收技能/ })
  await skillRow.waitFor()
  const trend = page.locator('[data-slot="chart"]')
  const bar = trend.locator(".recharts-bar-rectangle path")
  await bar.waitFor()
  const position = await bar.evaluate((el) => {
    const { x, width } = el.getBBox()
    return {
      width,
      center: (x + width / 2) / el.ownerSVGElement.viewBox.baseVal.width,
    }
  })
  assert.ok(position.width > 0 && position.width <= 32)
  assert.ok(Math.abs(position.center - 19.5 / 30) < 0.01)
  await trend.getByText("11-01", { exact: true }).waitFor()
  await bar.hover()
  await trend.getByText("2026-11-01", { exact: true }).waitFor()
  await page.mouse.move(0, 0)
  assert.equal(await ranking.locator("li").count(), 10)
  assert.equal(
    await skillRow.locator('[data-slot="avatar"]:first-child').textContent(),
    "验"
  )
  assert.equal(
    await skillRow.locator(":scope > span:last-child").innerText(),
    "12"
  )
  const vacancies = ranking.locator('li[aria-hidden="true"]')
  assert.equal(
    await vacancies.getByText("虚位以待", { exact: true }).count(),
    9
  )
  assert.equal(await vacancies.locator("a, button").count(), 0)
  const viewport = page.viewportSize()
  await page.setViewportSize({ width: 390, height: 844 })
  const heights = await ranking.locator("li").evaluateAll((rows) =>
    rows.map((row) => row.getBoundingClientRect().height)
  )
  assert.ok(Math.max(...heights) - Math.min(...heights) <= 1)
  await page.setViewportSize(viewport)
  const table = page.getByRole("table", { name: "资源明细" })
  assert.deepEqual(calls(), ["items", "panel", "ranking"])
  assert.equal(await table.count(), 0, "明细未返回时排行应已可用")
  await skillRow.click()
  await page.getByRole("heading", { name: "每日使用趋势 · 验收技能" }).waitFor()
  assert.equal(await skillRow.getAttribute("aria-pressed"), "true")
  await summary.locator("strong").waitFor()
  assert.equal(await summary.locator('[data-slot="chart"]').count(), 0)
  assert.deepEqual(calls(), ["items", "panel", "panel", "ranking"])
  assert.equal(queries.at(-1).searchParams.get("resource"), "id")
  details.resolve()
  const retry = (label) =>
    page
      .getByRole("alert")
      .filter({ hasText: label })
      .getByRole("button", { name: "重试" })
  await retry("资源明细").waitFor()
  assert.equal(await skillRow.getAttribute("aria-pressed"), "true")
  await retry("资源明细").click()
  await table.waitFor()
  assert.deepEqual(calls(), ["items", "items", "panel", "panel", "ranking"])
  assert.equal(
    await page
      .getByRole("columnheader", { name: /^(可用任务|已采用|采用率)$/ })
      .count(),
    0
  )
  await page
    .getByRole("row")
    .filter({ hasText: "验收技能" })
    .getByRole("button")
    .click()
  await page.getByRole("heading", { name: "每日使用趋势 · 验收技能" }).waitFor()
  const nextActivity = page.waitForRequest((request) => {
    const url = new URL(request.url())
    return (
      url.pathname.endsWith("/resources/panel") &&
      url.searchParams.get("block") === "activity" &&
      url.searchParams.get("days") === "1"
    )
  })
  await page.getByLabel("时间范围", { exact: true }).click()
  await page.getByRole("option", { name: "近 24 小时" }).click()
  const query = new URL((await nextActivity).url()).searchParams
  assert.ok(!query.get("resource"), "切换时间范围后不应保留资源筛选")
  await page
    .getByRole("heading", { name: "每小时使用趋势", exact: true })
    .waitFor()
  assert.equal(await page.getByRole("button", { name: "查看全部" }).count(), 0)
  await retry("资源排行").waitFor()
  await table.getByText("验收技能", { exact: true }).waitFor()
  const before = queries.length
  await page.getByRole("button", { name: "下一页" }).click()
  await table.getByText("其他技能10", { exact: true }).waitFor()
  await page.getByLabel("明细排序", { exact: true }).click()
  await page.getByRole("option", { name: "按失败次数" }).click()
  await table.locator("tbody tr").first().getByText("其他技能10").waitFor()
  await retry("资源排行").click()
  await skillRow.waitFor()
  assert.deepEqual(calls(queries.slice(before)), ["ranking"])
  await table.locator("tbody tr").first().getByText("其他技能10").waitFor()
  await page.getByLabel("时间范围", { exact: true }).click()
  await page.getByRole("option", { name: "近 30 天" }).click()
  await page.getByRole("tab", { name: "连接器", exact: true }).click()
  await page.getByRole("heading", { name: "连接器 TOP 10" }).waitFor()
  const connectors = page.getByRole("list", { name: "连接器 TOP 10" })
  await connectors.waitFor()
  assert.equal(
    await connectors.getByText("虚位以待", { exact: true }).count(),
    10
  )
  assert.equal(
    await page.getByRole("heading", { name: "可用与已采用任务" }).count(),
    0
  )
  for (const kind of ["专家", "知识库", "规则"]) {
    await page.getByRole("tab", { name: kind, exact: true }).click()
    await page.getByRole("heading", { name: kind + " TOP 10" }).waitFor()
    const metric = page.getByRole("group", { name: "活跃" + kind + "数" })
    await metric.getByText("未采集", { exact: true }).waitFor()
    assert.equal(await metric.locator('[data-slot="chart"]').count(), 0)
    assert.equal(await metric.locator('[data-slot="badge"]').count(), 0)
    assert.equal(await metric.getByText("0", { exact: true }).count(), 0)
  }
  const missing = page.getByRole("row").filter({ hasText: "未覆盖规则" })
  await missing.getByText("未采集", { exact: true }).waitFor()
  assert.equal(await missing.getByText("0", { exact: true }).count(), 0)
  await missing.getByRole("button").click()
  await page
    .getByRole("heading", { name: "每日使用趋势 · 未覆盖规则" })
    .waitFor()
  await page.getByLabel("时间范围", { exact: true }).click()
  await page.getByRole("option", { name: "近 7 天" }).click()
  const metric = page.getByLabel("趋势指标", { exact: true })
  await metric.click()
  const trigger = await metric.boundingBox()
  const menu = await page.locator('[data-slot="select-content"][data-open]').boundingBox()
  assert.ok(Math.abs(menu.x - trigger.x) <= 1, "菜单应与选择框左侧对齐")
  assert.ok(Math.abs(menu.width - trigger.width) <= 1, "菜单应与选择框等宽")
  await page.getByRole("option", { name: "应用轮数" }).click()
  assert.equal((await metric.boundingBox()).width, trigger.width)
  await missing.getByRole("button").click()
  await page.getByRole("heading", { name: "每日使用趋势 · 未覆盖规则" }).waitFor()
  await page.getByLabel("统计分组").click()
  await page.getByRole("option", { name: "研发部" }).click()
  await page.getByRole("heading", { name: "每日使用趋势", exact: true }).waitFor()
  await missing.getByText("未采集", { exact: true }).waitFor()
  assert.equal(await page.getByRole("button", { name: "查看全部" }).count(), 0)
  await page.getByLabel("趋势指标", { exact: true }).getByText("应用轮数").waitFor()
  await page.getByRole("list", { name: "规则 TOP 10" }).waitFor()
  const groupQueries = queries.filter((u) =>
    u.searchParams.has("scope_group_id")
  )
  assert.deepEqual(calls(groupQueries), ["items", "panel", "ranking"])
  for (const { searchParams: q } of groupQueries) {
    assert.equal(q.get("scope_group_id"), "team")
    assert.equal(q.get("kind"), "rule")
    assert.equal(q.get("days"), "7")
    assert.ok(!q.get("resource"))
  }
  await page.getByRole("tab", { name: "专家", exact: true }).click()
  const experts = page.getByRole("list", { name: "专家 TOP 10" })
  const expert = experts.getByRole("button", { name: /验收专家/ })
  await expert.locator('[data-slot="avatar-image"]').waitFor({ timeout: 5000 })
  assert.equal(await expert.locator('[data-slot="avatar-fallback"]').count(), 0)
  await expert.click()
  await page.getByRole("heading", { name: "每日使用趋势 · 验收专家" }).waitFor()
  for (const { pathname, searchParams } of queries) {
    if (pathname.endsWith("/panel")) {
      assert.equal(searchParams.get("block"), "activity")
    } else {
      assert.ok(!searchParams.has("block") && !searchParams.has("resource"))
    }
  }
  assert.deepEqual(errors, [])
  console.log("资源排行和明细独立加载、重试、分页排序、分组及趋势下钻验证通过")
} finally {
  await browser.close()
}
