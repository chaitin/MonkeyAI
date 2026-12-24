import assert from "node:assert/strict"
import { chromium } from "playwright-core"

// 与 check-host-upgrade.mjs 共用本地环境夹具，拦截签发请求，不创建真实宿主。
const base = process.env.FIXTURE_URL || "http://127.0.0.1:4187"
if (!process.env.CHROME_BIN) throw new Error("请设置 CHROME_BIN 并启动环境测试服务")
const browser = await chromium.launch({ executablePath: process.env.CHROME_BIN, headless: true })
try {
  const page = await browser.newPage({ locale: "zh-CN" })
  page.setDefaultTimeout(8000)
  const add = page.getByRole("button", { name: "添加宿主机", exact: true })
  const dialog = page.getByRole("dialog", { name: "添加宿主机" })
  const ready = { state: "ready", mode: "online", steps: [{ id: "check", state: "done" }] }
  let status = ready
  let issued = 0
  let fail = false
  await page.route("**/api/auth/v1/capabilities", route =>
    route.fulfill({ json: { allow_cloud_computer: true } })
  )
  await page.route("**/api/admin/v1/host-resources", route => route.fulfill({ json: status }))
  await page.route("**/api/admin/v1/host-resources/prepare", route => {
    status = { state: "preparing", mode: "online" }
    return route.fulfill({ json: status })
  })
  const firstCommand = Promise.withResolvers()
  await page.route("**/api/admin/v1/engine-host-enrollments", async route => {
    issued++
    if (issued === 1) await firstCommand.promise
    return route.fulfill(fail
      ? { status: 503, json: { error: { message: "测试签发失败" } } }
      : { json: { host_id: "fixture-" + issued, command: "测试命令 " + issued, expires_at: new Date(Date.now() + 1800000).toISOString() } })
  })
  async function checkCommand(n) {
    await dialog.getByText("测试命令 " + n, { exact: true }).waitFor()
    assert.equal(issued, n)
    assert.equal(await dialog.getByText("生成安装命令", { exact: true }).count(), 0)
    await page.keyboard.press("Escape")
    await dialog.waitFor({ state: "hidden" })
  }
  await page.clock.install()
  await page.goto(base + "/admin/environments/cloud-hosts")
  const requested = page.waitForRequest("**/api/admin/v1/engine-host-enrollments")
  await add.click()
  await requested
  assert.equal(await dialog.count(), 0, "已就绪时等待命令期间不弹出准备窗")
  firstCommand.resolve()
  await checkCommand(1)

  status = { state: "missing", mode: "online" }
  await add.click()
  await dialog.getByRole("button", { name: "下载并准备" }).click()
  await dialog.getByRole("button", { name: "下载并准备" }).waitFor({ state: "hidden" })
  status = ready
  await checkCommand(2)

  status = { state: "preparing", mode: "online" }
  await add.click()
  await dialog.waitFor()
  await page.keyboard.press("Escape")
  await dialog.waitFor({ state: "hidden" })
  status = ready
  await page.clock.fastForward(3000)
  assert.equal(issued, 2, "关闭弹窗后不应继续签发")

  status = {
    state: "missing", mode: "offline", package: "platform-v1.tgz",
    downloads: [{ component: "runtime", version: "26.12.2", arch: "amd64", name: "runtime-x64", url: base + "/runtime-x64", sha256: "a".repeat(64) }],
  }
  await add.click()
  await dialog.getByText(/包内没有下列版本/).waitFor()
  await dialog.getByText(/26.12.2/).waitFor()
  await dialog.getByRole("button", { name: "重新检查" }).waitFor()
  status = { ...ready, mode: "offline" }
  await dialog.getByRole("button", { name: "重新检查" }).click()
  await checkCommand(3)

  fail = true
  await add.click()
  await dialog.getByRole("alert").filter({ hasText: "测试签发失败" }).waitFor()
  await page.clock.fastForward(3000)
  assert.equal(issued, 4, "签发失败不得自动重试")
  fail = false
  await dialog.getByRole("button", { name: "重试" }).click()
  await checkCommand(5)
  const path = "**/api/admin/v1/host-resources"
  const pending = Promise.withResolvers()
  await page.route(path, route => pending.resolve(route), { times: 1 })
  await add.click()
  const route = await pending.promise
  const canceled = page.waitForEvent("requestfailed", req => req === route.request())
  await page.evaluate(() => {
    window.history.pushState(null, "", "/admin/statistics/overview")
    window.dispatchEvent(new PopStateEvent("popstate"))
  })
  await add.waitFor({ state: "hidden" })
  await route.fulfill({ json: ready })
  await canceled
  assert.equal(issued, 5, "离开页面后不能因首次查询就绪而签发")
  console.log("宿主就绪直达命令、准备后签发、离开取消、离线补齐和失败重试通过")
} finally {
  await browser.close()
}
