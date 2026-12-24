import assert from "node:assert/strict"
import test from "node:test"
import {
  loadEngineHosts,
  loadHostResources,
  prepareHostResources,
  hostImportCommand,
} from "../src/lib/engine-hosts.ts"

test("分项导入只使用固定目录，不拼接远端文件名，兼容旧完整包", () => {
  const base = "sudo ./install.sh --action prepare-host-resources"
  assert.equal(hostImportCommand({ mode: "offline", package: "old.tgz" }), base)
  assert.equal(hostImportCommand({ mode: "online" }), "")
  const downloads = [{ component: "runtime", name: "x64; echo bad" }]
  assert.equal(
    hostImportCommand({ mode: "offline", downloads }),
    base + " --resource-package ."
  )
})

test("只查询资源状态不签发凭据，准备请求不传入下载地址", async (t) => {
  const calls = []
  const { signal } = new AbortController()
  t.mock.method(globalThis, "fetch", async (path, init) => {
    assert.equal(init.signal, signal)
    calls.push([path, init.method ?? "GET", init.body])
    return Response.json({ state: "preparing" })
  })
  await loadHostResources(signal)
  await prepareHostResources(signal)
  assert.deepEqual(calls, [
    ["/api/admin/v1/host-resources", "GET", undefined],
    ["/api/admin/v1/host-resources/prepare", "POST", undefined],
  ])
})

test("只在旧版接口不存在时兼容原流程，授权错误不得绕过", async (t) => {
  let status = 404
  t.mock.method(globalThis, "fetch", async () =>
    Response.json({ error: { message: "未授权" } }, { status })
  )
  assert.equal((await loadHostResources()).state, "legacy")
  status = 403
  await assert.rejects(loadHostResources(), /未授权/)
})

test("宿主机超过接口单页上限时加载全部记录，并传递取消信号", async (t) => {
  const hosts = Array.from({ length: 205 }, (_, id) => ({ id }))
  const pages = []
  const controller = new AbortController()
  t.mock.method(globalThis, "fetch", async (path, init) => {
    assert.equal(init.signal, controller.signal)
    const query = new URL(path, "http://localhost").searchParams
    const page = Number(query.get("page"))
    assert.equal(query.get("page_size"), "100")
    pages.push(page)
    return Response.json({
      items: hosts.slice((page - 1) * 100, page * 100),
      total: hosts.length,
    })
  })
  assert.deepEqual(
    await loadEngineHosts("/api/admin/v1/engine-hosts", {
      signal: controller.signal,
    }),
    { items: hosts, total: 205 }
  )
  assert.deepEqual(pages, [1, 2, 3])
})

test("后续页失败时不将不完整列表作为成功结果", async (t) => {
  let page = 0
  t.mock.method(globalThis, "fetch", async () => {
    page++
    return page === 1
      ? Response.json({
          items: Array.from({ length: 100 }, (_, id) => ({ id })),
          total: 101,
        })
      : Response.json({ error: { message: "加载失败" } }, { status: 503 })
  })
  await assert.rejects(
    loadEngineHosts("/api/admin/v1/engine-hosts"),
    /加载失败/
  )
})
