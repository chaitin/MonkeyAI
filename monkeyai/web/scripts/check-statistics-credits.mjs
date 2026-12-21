import assert from "node:assert/strict"
import { stat } from "node:fs/promises"
import path from "node:path"
import { fileURLToPath } from "node:url"
import { chromium } from "playwright-core"

const dist = fileURLToPath(new URL("../dist/", import.meta.url))
const browser = await chromium.launch({
  executablePath: process.env.CHROME_BIN,
})
try {
  const page = await browser.newPage({
    locale: "zh-CN",
    viewport: { width: 1680, height: 980 },
  })
  page.setDefaultTimeout(6000)
  const errors = []
  page.on("pageerror", (error) => errors.push(error.message))
  await page.addInitScript(() =>
    localStorage.setItem("monkeyai-admin-language", "zh-CN")
  )
  const point = { model_calls: 1, input_tokens: 2, output_tokens: 3 }
  const model = {
    days: ["0.100000", "0.2"].map((credits, i) => ({
      ...point,
      date: "2026-12-1" + i,
      credits,
    })),
    previous_usage: { 30: { ...point, credits: "0.300000" } },
    message_distributions: { 30: { total_messages: 0, models: [] } },
    last_30m: { rpm: 0, tpm: 0 },
  }
  const rates = {
    input_credits_per_million_tokens: "100",
    cached_input_credits_per_million_tokens: "20",
    output_credits_per_million_tokens: "500",
    environment: {
      cpu_credits_per_core_hour: "100",
      memory_credits_per_gib_hour: "50",
    },
  }
  const priceChanges = []
  await page.route("**/*", async (route) => {
    const p = new URL(route.request().url()).pathname
    const json = (body) => route.fulfill({ json: body })
    if (p.endsWith("/session"))
      return json({
        authenticated: true,
        user: { id: "admin", name: "管理员", role: "admin", status: "active" },
      })
    if (p.endsWith("/license/status")) return json({ state: "valid" })
    if (p.endsWith("/models/overview")) return json(model)
    if (p.endsWith("/members/overview")) {
      const active = { active_members: 1 }
      return json({
        total_members: 1,
        selected_active: 1,
        days: [],
        last_7d: active,
        previous_7d: active,
        last_24h: active,
        previous_24h: active,
      })
    }
    if (p.endsWith("/members/member-1"))
      return json({
        member: { id: "member-1", name: "测试成员", groups: [] },
        summary: { tasks: 1, conversations: 20, credits: "1" },
        created_resources: {
          models: 0,
          knowledge_bases: null,
          skills: 0,
          experts: 0,
          connectors: 0,
          rules: 0,
        },
        recent_tasks: [],
        activity: { until: "2026-12-17", days: [] },
        token_trend: [],
      })
    if (p.endsWith("/users")) return json({ items: [], has_next: false })
    if (p === "/api/admin/v1/statistics/overview") {
      const days = Number(
        new URL(route.request().url()).searchParams.get("days")
      )
      const date = days === 30 ? "2026-12-16" : "2026-12-17"
      return json({
        models: {
          days: [
            {
              date: "2026-12-15",
              model_calls: 1,
              input_tokens: 300_000,
              output_tokens: 1,
            },
            {
              ...point,
              date,
              model_calls: days - 1,
              input_tokens: 600_000,
              output_tokens: 2,
            },
          ],
          previous_usage: { 30: { model_calls: 40 } },
        },
        members: {
          days: [{ date, active_members: 4, new_members: 2 }],
          total_members: 100,
          selected_active: days + 1,
        },
        sessions: {
          days: [
            {
              date,
              messages: days === 30 ? 1_000_000 : days + 2,
              active_sessions: 12_345,
              new_sessions: 1,
            },
          ],
          active_by_range: { [days]: 12_345 },
        },
      })
    }
    if (p.endsWith("/billing/quotas"))
      return json({ groups: [], users: [], revision: 1 })
    const base = "/api/admin/v1/billing/settings"
    if (p === base || p === base + "/pricing" || p === base + "/environment") {
      if (route.request().method() === "PATCH") {
        const { revision, ...values } = route.request().postDataJSON()
        priceChanges.push({ path: p, revision, values })
        Object.assign(
          p === base + "/pricing" ? rates : rates.environment,
          values
        )
      }
      return json({
        next_refresh_at: "2026-12-18T00:00:00+08:00",
        timezone: "Asia/Shanghai",
        wallet: { configured: false },
        policy: {
          charging_mode: "local",
          enabled: true,
          revision: 1 + priceChanges.length,
          quota_refresh_cycle: "daily",
          ...rates,
        },
      })
    }
    if (p.startsWith("/api/")) return json({})
    const file = path.resolve(dist, "." + p)
    return route.fulfill({
      path:
        file.startsWith(dist) && (await stat(file).catch(() => null))?.isFile()
          ? file
          : path.join(dist, "index.html"),
    })
  })
  await page.goto("http://admin.test/admin/statistics/models")
  await page
    .getByRole("region", { name: "模型运行质量" })
    .getByText("近 30 分钟暂无已完成的模型调用", { exact: true })
    .waitFor()
  const credits = page.getByRole("group", { name: "积分消耗量", exact: true })
  await credits.getByText("持平", { exact: true }).waitFor()
  const amount = credits.locator("strong")
  assert.equal(await amount.innerText(), "0")
  assert.equal(await amount.getAttribute("title"), "0")
  model.days[0].model_calls = 999_999
  model.days[0].input_tokens = 1_500_000_000
  model.days[0].output_tokens = 2_500_000
  model.last_30m = { tpm: 288_373.3, rpm: 1_200 }
  model.days[0].credits = "12165.62262"
  model.previous_usage[30].credits = "25011.256992"
  await page.reload()
  assert.equal(await amount.innerText(), "12,165")
  assert.equal(await amount.getAttribute("title"), "12,165")
  for (const [name, expected] of [
    ["模型调用次数", "1,000,000"],
    ["输入 Token", "1.5B"],
    ["输出 Token", "2.5M"],
    ["吞吐量", "288.4K"],
  ]) {
    const card = page.getByRole("group", { name, exact: true })
    assert.equal(await card.locator("strong").innerText(), expected, name)
  }
  await page
    .getByRole("group", { name: "吞吐量" })
    .getByText("1,200", { exact: true })
    .waitFor()
  for (const [name, value] of [
    ["模型调用趋势", "999,999"],
    ["积分消耗趋势", "12,165"],
    ["输入 Token 趋势", "1.5B"],
    ["输出 Token 趋势", "2.5M"],
  ]) {
    const trend = page.getByRole("region", { name, exact: true })
    await trend.locator(".recharts-bar-rectangle").first().hover()
    await trend.getByText(value, { exact: true }).waitFor()
  }
  const creditChange = credits.locator('[data-slot="badge"]')
  assert.ok((await creditChange.innerText()).includes("51.4%"))
  assert.doesNotMatch(await credits.innerText(), /上期/)
  assert.equal(await credits.locator('[title^="上期"]').count(), 0)
  model.days[0].credits = "999999999999.000001"
  model.days[1].credits = "-0.000001"
  model.previous_usage[30].credits = "999999999998.999999"
  await page.reload()
  await credits
    .getByText("上升", { exact: true })
    .waitFor({ state: "attached" })
  assert.equal(
    await credits.locator("strong").getAttribute("title"),
    "999,999,999,999"
  )
  const chart = page.getByRole("region", { name: "积分消耗趋势" })
  await chart.locator(".recharts-bar-rectangle").first().hover()
  await chart.getByText("999,999,999,999", { exact: true }).waitFor()
  model.days[0].credits = "0.01"
  model.days[1].credits = "-0.000001"
  await page.reload()
  assert.equal(await amount.innerText(), "0")
  await chart.locator(".recharts-bar-rectangle").first().hover()
  await chart.getByText("0", { exact: true }).waitFor()
  await page.goto("http://admin.test/admin/statistics/overview")
  await page.getByRole("heading", { level: 1, name: "总览" }).waitFor()
  const cards = page.locator(".overview-metrics")
  await cards.getByRole("group", { name: "成员总数" }).waitFor()
  assert.equal(await cards.getByRole("group").count(), 5)
  for (const card of await cards.getByRole("group").all()) {
    const heading = card.locator('[data-slot="card-description"]').first()
    assert.equal(await heading.locator('svg[aria-hidden="true"]').count(), 1)
    assert.equal(
      await heading.innerText(),
      await card.getAttribute("aria-label")
    )
  }
  assert.equal(await page.getByText("本期积分消耗").count(), 0)
  const calls = cards.getByRole("group", { name: "模型调用次数" })
  await calls.getByText("30", { exact: true }).waitFor()
  assert.equal(
    await cards
      .getByRole("group", { name: "消息数" })
      .locator("strong")
      .innerText(),
    "1,000,000"
  )
  assert.doesNotMatch(await cards.innerText(), /上期|当前/)
  assert.equal(await cards.locator('[data-slot="chart"]').count(), 0)
  const change = calls.locator('[data-slot="badge"]')
  assert.ok((await change.innerText()).includes("25%"))
  assert.equal(await change.getAttribute("data-variant"), "destructive")
  const layout = await calls.evaluate((card) => {
    const rect = (selector) =>
      card.querySelector(selector).getBoundingClientRect()
    const label = rect('[data-slot="card-description"]')
    const amount = rect("strong")
    const badge = rect('[data-slot="badge"]')
    return {
      rowGap: amount.top - label.bottom,
      columnGap: badge.left - amount.right,
      centerOffset:
        amount.top + amount.height / 2 - (badge.top + badge.height / 2),
      rightInset: card.getBoundingClientRect().right - badge.right,
    }
  })
  assert.equal(layout.rowGap, 16)
  assert.ok(layout.columnGap > 0)
  assert.ok(Math.abs(layout.centerOffset) <= 1, "环比应与主数值垂直居中")
  assert.ok(Math.abs(layout.rightInset - 16) <= 1, "环比应靠右并保留卡片内边距")
  for (const [name, values] of [
    ["模型用量", ["900,000", "3"]],
    ["成员活动", ["31", "2"]],
    ["会话活动", ["12,345", "1"]],
  ]) {
    const trend = page.getByRole("region", { name, exact: true })
    await trend.locator('[data-slot="chart"]').waitFor()
    await trend.locator(".recharts-bar-rectangle").first().waitFor()
    assert.equal(
      await trend
        .locator(".recharts-xAxis .recharts-cartesian-axis-tick")
        .count(),
      0
    )
    assert.equal(await trend.locator(".recharts-cartesian-grid").count(), 0)
    assert.equal(await trend.getByRole("link").count(), 1)
    const summary = trend.locator('[data-slot="separator"] + dl dd')
    assert.deepEqual(
      await summary.evaluateAll((cells) => cells.map((cell) => cell.title)),
      values
    )
  }
  const usage = page.getByRole("region", { name: "模型用量", exact: true })
  await usage.getByText("（柱高 ×50）", { exact: true }).waitFor()
  await usage.locator(".recharts-bar-rectangle").first().hover()
  await usage.getByText("2026-12-15", { exact: true }).waitFor()
  await usage.getByText("300K", { exact: true }).waitFor()
  const sessions = page.getByRole("region", { name: "会话活动", exact: true })
  await sessions.locator(".recharts-bar-rectangle").first().hover()
  await sessions
    .locator(".recharts-tooltip-wrapper")
    .getByText("12,345", { exact: true })
    .waitFor()
  for (const [trend, digits, unit] of [
    [usage, "900", "K"],
    [sessions, "12,345", ""],
  ]) {
    const visible = trend.locator("dd").first().locator('[aria-hidden="true"]')
    await visible.first().filter({ hasText: digits }).waitFor()
    assert.deepEqual(await visible.allTextContents(), [digits, unit])
  }
  const gaps = await cards.evaluate((grid) => {
    const layout = grid.parentElement
    return [grid, layout, layout.lastElementChild].map(
      (el) => getComputedStyle(el).gap
    )
  })
  assert.deepEqual(gaps, ["16px", "16px", "16px"])
  const insets = await page
    .locator('.usage-overview [data-slot="card"]')
    .evaluateAll((cards) =>
      cards.map((card) => {
        const { paddingTop, paddingBottom } = getComputedStyle(card)
        const header = card.querySelector('[data-slot="card-header"]')
        const { paddingLeft, paddingRight } = getComputedStyle(header)
        return [paddingTop, paddingRight, paddingBottom, paddingLeft]
      })
    )
  for (const padding of insets) assert.deepEqual(padding, Array(4).fill("16px"))
  const viewport = page.viewportSize()
  const plots = page.locator('.usage-overview [data-slot="chart"]')
  const heights = () =>
    plots.evaluateAll((items) => items.map((el) => el.clientHeight))
  const initial = await heights()
  assert.equal(initial.length, 3)
  await page.setViewportSize({ ...viewport, height: viewport.height + 300 })
  assert.ok((await heights()).every((height, i) => height > initial[i]))
  await page.setViewportSize(viewport)
  await page.getByLabel("时间范围", { exact: true }).click()
  await page.getByRole("option", { name: "近 7 天" }).click()
  for (const [name, value] of [
    ["模型调用次数", "7"],
    ["活跃用户", "8"],
    ["消息数", "9"],
  ])
    await cards
      .getByRole("group", { name })
      .getByText(value, { exact: true })
      .waitFor()
  await calls.getByText("无可比数据", { exact: true }).waitFor()
  assert.equal(await change.count(), 0)
  assert.doesNotMatch(await calls.innerText(), /上期/)
  await page
    .getByRole("region", { name: "成员活动", exact: true })
    .locator('dd[title="8"]')
    .waitFor()
  await page.goto("http://admin.test/admin/statistics/members?user_id=member-1")
  await page.getByLabel("时间范围", { exact: true }).click()
  await page.getByRole("option", { name: "近 7 天" }).click()
  const details = page.locator("#member-details")
  await details.getByText("近 7 天", { exact: true }).first().waitFor()
  for (const label of ["会话数", "消息数", "消耗积分"]) {
    const summary = details.getByRole("group", { name: label + " · 近 30 天" })
    await summary.getByText("近 30 天", { exact: true }).waitFor()
  }
  await page.goto("http://admin.test/admin/billing/settings")
  const pricing = page.getByRole("region", { name: "云电脑扣费规则" })
  const models = page.getByRole("region", { name: "大模型扣费规则" })
  const cpu = pricing.getByRole("button", { name: "配置CPU扣费规则" })
  const memory = pricing.getByRole("button", { name: "配置内存扣费规则" })
  await cpu.waitFor()
  for (const [name, count] of [
    ["计费方式", 3],
    ["大模型扣费规则", 3],
    ["工具扣费规则", 1],
    ["云电脑扣费规则", 2],
  ]) {
    const group = page.getByRole("region", { name, exact: true })
    assert.equal(await group.locator('[data-slot="card"]').count(), 1)
    const rows = group.getByRole("list")
    assert.equal(await rows.getByRole("listitem").count(), count)
    assert.equal(
      await rows.locator('[data-slot="item-separator"]').count(),
      count - 1
    )
    assert.equal(
      await rows.locator('[data-slot="item"][data-variant="outline"]').count(),
      0
    )
  }
  for (const [group, count] of [
    [models, 3],
    [pricing, 2],
  ]) {
    assert.equal(await group.getByText("配置", { exact: true }).count(), count)
    assert.equal(await group.getByRole("textbox").count(), 0)
  }
  const dialog = page.getByRole("dialog")
  const input = dialog.getByRole("textbox")
  const confirm = dialog.getByRole("button", { name: "确定" })
  const cached = models.getByRole("button", { name: /配置输入（命中缓存）/ })
  await cached.click()
  assert.equal(await input.inputValue(), "20")
  assert.ok(await confirm.isDisabled())
  await input.fill("1.0000001")
  assert.ok(await confirm.isDisabled())
  await input.fill("25")
  await dialog.getByRole("button", { name: "取消" }).click()
  await dialog.waitFor({ state: "hidden" })
  assert.equal(priceChanges.length, 0)
  await cached.click()
  assert.equal(await input.inputValue(), "20")
  await input.fill("25.5")
  await confirm.click()
  await dialog.waitFor({ state: "hidden" })
  await models.getByText(/消耗 25.5 积分/).waitFor()
  await cpu.click()
  assert.equal(await input.inputValue(), "100")
  await input.fill("1000001")
  assert.ok(await confirm.isDisabled())
  await input.fill("101")
  await input.press("Enter")
  await dialog.waitFor({ state: "hidden" })
  await pricing.getByText("每核每小时 101 积分").waitFor()
  assert.deepEqual(priceChanges, [
    {
      path: "/api/admin/v1/billing/settings/pricing",
      revision: 1,
      values: {
        input_credits_per_million_tokens: "100",
        cached_input_credits_per_million_tokens: "25.5",
        output_credits_per_million_tokens: "500",
      },
    },
    {
      path: "/api/admin/v1/billing/settings/environment",
      revision: 2,
      values: {
        cpu_credits_per_core_hour: "101",
        memory_credits_per_gib_hour: "50",
      },
    },
  ])
  const modePicker = page.getByRole("combobox", { name: "计费方式" })
  for (const mode of ["不计费", "直接计费"]) {
    await modePicker.click()
    const selected = page.getByRole("option", { selected: true })
    await selected.waitFor()
    const trigger = await modePicker.boundingBox()
    const item = await selected.boundingBox()
    assert.ok(
      Math.abs(item.y + item.height / 2 - (trigger.y + trigger.height / 2)) <=
        1,
      "展开计费方式时，选中项应与选择框垂直对齐"
    )
    await page.getByRole("option", { name: mode, exact: true }).click()
    for (const control of [cpu, memory, cached])
      assert.equal(await control.isDisabled(), mode === "不计费")
  }
  assert.deepEqual(errors, [])
  console.log(
    "积分金额与环比、总览时间联动、成员汇总周期和费率弹窗的取消、校验、保存及禁用联动通过"
  )
} finally {
  await browser.close()
}
