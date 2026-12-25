import assert from "node:assert/strict"
import { fileURLToPath } from "node:url"
import path from "node:path"
import { chromium } from "playwright-core"
import { CONSOLE_PAGES, CONSOLE_ROUTES as routes } from "../src/lib/routes.ts"

const dist = fileURLToPath(new URL("../dist/", import.meta.url))
const executablePath = process.env.CHROME_BIN
if (!executablePath) throw new Error("请设置 CHROME_BIN；先执行 pnpm build")
const browser = await chromium.launch({
  executablePath,
  args: ["--no-sandbox", "--disable-dev-shm-usage"],
})
const admin = {
  id: "admin",
  name: "管理员",
  role: "admin",
  status: "active",
  email: "admin@example.test",
  joined_at: "2026-01-01T00:00:00Z",
}
const branding = { product_name: "百智办公", workspace_name: "示例团队" }
const member = {
  ...admin,
  id: "member",
  name: "示例成员",
  role: "user",
  email: "member@example.test",
}
const group = {
  id: "root",
  name: branding.workspace_name,
  parent_id: null,
  member_ids: [member.id],
  supervisor_ids: [],
  actions: [],
  allow_add_members: true,
}
const screenshots = process.env.SCREENSHOT_DIR
const shots = new Map([
  [routes.membersAndGroups, "members"],
  [routes.skills, "skills"],
  [routes.otherSettings, "settings"],
  [routes.overview, "overview"],
])
const skeleton =
  '[role="status"][aria-label]:not([aria-label=""]) [data-slot="skeleton"]'

async function check(url, mobile = false) {
  const page = await browser.newPage({
    locale: mobile ? "ar" : "zh-CN",
    viewport: mobile
      ? { width: 390, height: 844 }
      : { width: 1440, height: 900 },
    reducedMotion: mobile ? "reduce" : "no-preference",
    serviceWorkers: "block",
  })
  page.setDefaultTimeout(20000)
  await page.addInitScript((mobile) => {
    localStorage.setItem("monkeyai-admin-language", mobile ? "ar" : "zh-CN")
    localStorage.setItem("theme", mobile ? "dark" : "light")
  }, mobile)
  const errors = [],
    requests = new Set()
  page.on("pageerror", (e) => errors.push(e.message))
  const gate = Promise.withResolvers()
  const secondGate = Promise.withResolvers()
  let failing = url === routes.otherSettings
  const adminPage = url.startsWith("/admin/")
  await page.route("**/*", async (route) => {
    const req = route.request()
    const { origin, pathname: p } = new URL(req.url())
    if (origin !== "http://admin.test" || req.method() !== "GET")
      return route.abort()
    if (req.isNavigationRequest())
      return route.fulfill({ path: path.join(dist, "index.html") })
    if (!p.startsWith("/api/")) {
      if (p.startsWith("/.well-known/"))
        return route.fulfill({ json: { issuer: origin } })
      const file = path.resolve(dist, "." + p)
      if (!file.startsWith(dist)) return route.abort()
      return route.fulfill({ path: file }).catch(() => route.abort())
    }
    const json = (body) => route.fulfill({ json: body })
    if (p.endsWith("/branding")) return json(branding)
    if (p.endsWith("/session") && url !== "/login")
      return json({ authenticated: true, user: admin })
    if (p.endsWith("/license/status") || p.endsWith("/capabilities"))
      return json({
        state: "valid",
        allow_custom_branding: true,
        allow_cloud_computer: true,
      })
    if (p.endsWith("/version") || p.endsWith("/version/release"))
      return json({ version: "1" })
    if (p.endsWith("/tags") && url !== routes.otherSettings)
      return json({ items: [] })
    requests.add(p)
    const fail = failing && p === "/api/admin/v1/settings"
    await gate.promise
    if (page.isClosed()) return
    if (p.endsWith("/session"))
      return json({ authenticated: false, user: null })
    if (p.endsWith("/methods"))
      return json({
        password_enabled: false,
        email_code_enabled: false,
        ldap_enabled: false,
      })
    if (p.endsWith("/providers")) {
      await secondGate.promise
      return json({
        providers: [{ id: "sso", name: "企业登录", provider: "oidc" }],
      })
    }
    if (url === routes.billingDetails && p.endsWith("/users")) {
      await secondGate.promise
      return json({ items: [member], has_next: false })
    }
    if (p.endsWith("/ldap"))
      return json({ enabled: false, revision: 0, config: {} })
    if (p.endsWith("/client-distribution/"))
      return json({ mode: "online", releases: [] })
    if (p.endsWith("/license/machine-code"))
      return json({ machine_code: "TEST" })
    if (fail)
      return route.fulfill({
        status: 503,
        json: { error: { message: "模拟配置读取失败" } },
      })
    if (p === "/api/admin/v1/settings") {
      await secondGate.promise
      if (!page.isClosed())
        return json({ settings: [{ key: "branding", value: branding }] })
    }
    if (p.endsWith("/users")) return json({ users: [member] })
    if (p.endsWith("/groups")) return json({ groups: [group] })
    return json({ items: [], next_cursor: null })
  })
  try {
    const firstRequest = page.waitForRequest((request) => {
      const p = new URL(request.url()).pathname
      if (url === "/login") return p.endsWith("/session")
      if (!adminPage) return p.includes("/client-requests/")
      if (url.startsWith(routes.kb + "/")) return p.includes("/kb/kb1")
      return (
        p.startsWith("/api/admin/") &&
        !p.endsWith("/license/status") &&
        !p.endsWith("/tags") &&
        !p.includes("/version")
      )
    })
    await page.goto("http://admin.test" + url)
    await firstRequest
    const area = page.locator(
      adminPage ? '[data-slot="console-content"]' : "main"
    )
    const target =
      url === routes.membersAndGroups
        ? area.locator("tbody")
        : url === routes.otherSettings
          ? area.locator("#branding")
          : area
    const loading = target.locator(skeleton).first()
    await loading.waitFor()
    await page.evaluate(() => document.fonts.ready)
    assert.ok(requests.size, "未发出业务请求")
    assert.ok(await loading.isVisible())
    assert.equal(await area.locator("svg.animate-spin").count(), 0)
    assert.doesNotMatch(
      await target.innerText(),
      /当前筛选范围内暂无数据|显示 0[–-]0 条|还没有配置标签|暂无记录/
    )
    assert.ok(
      await page.evaluate(
        () => document.documentElement.scrollWidth <= innerWidth + 1
      )
    )
    if (mobile) {
      assert.ok(await page.locator("html.dark[dir=rtl]").count())
      assert.equal(
        await loading.evaluate(
          (el) =>
            el.closest('[role="status"]').getAnimations({ subtree: true })
              .length
        ),
        0
      )
    }
    const shot = shots.get(url)
    if (screenshots && shot)
      await page.screenshot({
        path: path.join(screenshots, shot + (mobile ? "-mobile" : "") + ".png"),
        animations: "disabled",
      })
    if (url === "/login") {
      const methods = page.waitForResponse((res) =>
        res.url().endsWith("/methods")
      )
      gate.resolve()
      await methods
      await area.getByRole("status", { name: "正在加载登录方式…" }).waitFor()
      assert.doesNotMatch(await area.innerText(), /没有可用的登录方式/)
      secondGate.resolve()
      await area.getByText("企业登录", { exact: true }).waitFor()
      await loading.waitFor({ state: "detached" })
    } else if (url === routes.billingDetails) {
      gate.resolve()
      await loading.waitFor({ state: "detached" })
      const lookup = page.waitForRequest(
        (req) => new URL(req.url()).searchParams.get("q") === "示例"
      )
      await page.locator("#billing-user").fill("示例")
      await lookup
      const pending = page
        .getByRole("status", { name: "正在加载", exact: true })
        .locator('[data-slot="skeleton"]')
      await pending.waitFor()
      secondGate.resolve()
      await page.getByRole("option", { name: member.name }).waitFor()
      await pending.waitFor({ state: "detached" })
    } else if (url === routes.membersAndGroups) {
      gate.resolve()
      await target.getByText(member.name, { exact: true }).first().waitFor()
      await loading.waitFor({ state: "detached" })
    } else if (url === routes.skills) {
      assert.equal(
        await target.locator('[role="status"] [data-slot="card"]').count(),
        6
      )
      gate.resolve()
      await loading.waitFor({ state: "detached" })
      if (!mobile) await target.getByText("当前筛选范围内暂无数据。").waitFor()
    } else if (url === routes.otherSettings) {
      assert.equal(
        await area
          .locator("#team-name, #authentication [role=switch], #email button")
          .count(),
        0
      )
      await area.locator("#skill-tags").locator(skeleton).first().waitFor()
      gate.resolve()
      const alert = area
        .getByRole("alert")
        .filter({ hasText: "模拟配置读取失败" })
        .first()
      await alert.waitFor()
      failing = false
      await alert.getByRole("button", { name: "重试" }).click()
      await loading.waitFor()
      secondGate.resolve()
      await target.locator("#team-name").waitFor()
      assert.equal(
        await target.locator("#team-name").inputValue(),
        branding.workspace_name
      )
      await loading.waitFor({ state: "detached" })
    }
    assert.deepEqual(errors, [])
    console.log("通过", url, mobile ? "移动端深色 RTL、减少动画" : "")
  } catch (e) {
    console.error(
      url,
      [...requests],
      errors,
      (await page.locator("body").innerText()).slice(0, 580)
    )
    throw e
  } finally {
    await page.close()
    gate.resolve()
    secondGate.resolve()
  }
}

try {
  const id = "00000000-0000-4000-8000-000000000001"
  for (const url of [
    ...CONSOLE_PAGES.map(({ path }) => path),
    routes.kb + "/kb1",
    routes.kb + "/kb1/documents/doc1",
    routes.sessionDetail.replace(":sessionId", id),
    "/login",
    "/client-login?request_id=review",
    "/device?user_code=ABCD-EFGH",
  ])
    if (url.includes(process.env.SCENARIO_FILTER ?? "")) await check(url)
  if (!process.env.SCENARIO_FILTER) {
    await check(routes.skills, true)
    await check(routes.membersAndGroups, true)
  }
} finally {
  await browser.close()
}
