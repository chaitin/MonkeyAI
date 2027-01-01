import assert from "node:assert/strict"
import test from "node:test"
import { cloudCatalog, cloudImageOption } from "../src/lib/workspace-cloud.ts"

const image = { id: "a", display_name: "开发环境", architectures: ["arm64"] }
const arm = { id: "arm", architecture: "arm64", available: true }
const amd = { id: "amd", architecture: "amd64", available: true }

test("自动调度使用匹配且可用的宿主机；指定宿主机时不回退到其他架构", () => {
  const hosts = [amd, arm]
  const automatic = cloudImageOption(image, hosts, "")
  assert.equal(automatic.label, "开发环境 · ARM64")
  assert.equal(automatic.host, arm)
  assert.equal(automatic.disabled, false)
  assert.equal(automatic.reason, "")
  const fixed = cloudImageOption(image, hosts, amd.id)
  assert.match(fixed.reason, /AMD64.*架构不匹配.*自动调度/)
  assert.equal(fixed.disabled, true)
  assert.equal(fixed.host, undefined)
  const multi = { ...image, is_default: true, architectures: ["amd64", "arm64"] }
  assert.equal(cloudImageOption(multi, hosts, amd.id).host, amd)
  assert.match(cloudImageOption(multi, hosts, arm.id).label, /默认.*AMD64 \/ ARM64/)
})

test("区分成员无匹配架构、宿主机不可用、默认镜像缺失和指定宿主机失效", () => {
  const offline = { ...arm, available: false }
  assert.match(cloudImageOption(image, [], "").reason, /当前账号暂无/)
  assert.match(cloudImageOption(image, [amd], "").reason, /没有架构匹配/)
  assert.match(cloudImageOption(image, [amd], amd.id).reason, /没有架构匹配/)
  assert.doesNotMatch(cloudImageOption(image, [amd, offline], amd.id).reason, /自动调度/)
  assert.match(cloudImageOption(image, [offline, amd], "").reason, /暂不可用/)
  assert.match(cloudImageOption(image, [{ ...offline, reason: "image_unavailable" }], "").reason, /默认镜像/)
  assert.match(cloudImageOption(image, [arm], "removed").reason, /已不可用/)
})

test("目录返回的架构缺失条目展示原因而不是静默过滤", async t => {
  t.mock.method(globalThis, "fetch", async path => Response.json({
    page: 1, items: path.endsWith("system-images") ? [{ ...image, architectures: [] }] : [arm],
  }))
  const { images, hosts } = await cloudCatalog("test", new AbortController().signal)
  const option = cloudImageOption(images[0], hosts, "")
  assert.equal(option.disabled, true)
  assert.match(option.reason, /架构未知/)
})
test("只对新建规格禁用不兼容驱动，允许同架构容器并保留旧协议", () => {
  const checked = { ...image, compatibility: { arm64: { gvisor: "supported", firecracker: "guest_init_missing" } } }
  const vm = { ...arm, driver: "firecracker", schema_version: 2 }
  const container = { ...vm, id: "container", driver: "gvisor" }
  assert.equal(cloudImageOption(checked, [vm, container], "").host, container)
  assert.match(cloudImageOption(checked, [vm, container], vm.id).reason, /init.*自动调度/)
  assert.equal(cloudImageOption(checked, [{ ...vm, schema_version: undefined }], "").disabled, false)
  assert.equal(cloudImageOption(checked, [{ ...vm, schema_version: 1 }], "").disabled, false)
  assert.match(cloudImageOption(image, [{ ...vm, available: false, reason: "runtime_package_unavailable" }], "").reason, /Runtime/)
})
