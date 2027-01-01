import test from 'node:test'
import assert from 'node:assert/strict'
import {imageHostIssue, systemImages} from '../src/lib/system-images.ts'

const image = { reference: 'example.com/image@sha256:abc', architectures: ['arm64'] }
const host = { status: 'active', architecture: 'arm64', enabled: true, online: true, report: { prerequisites_met: true } }

test('默认和非默认镜像只需一个架构匹配且通过检查的宿主机', () => {
  for (const is_default of [true, false]) {
    assert.equal(imageHostIssue({ ...image, is_default }, [host]), null)
  }
  const amd = { ...host, architecture: 'amd64' }
  assert.equal(imageHostIssue(image, [amd, { ...host, status: 'revoked' }]), 'noMatchingArch')
  assert.equal(imageHostIssue({ ...image, architectures: ['arm64', 'amd64'] }, [amd]), null)
  assert.equal(imageHostIssue(image, [{ ...host, online: false }, host]), null)
})

test('区分镜像无法解析、无宿主机、离线、暂停调度与自检失败', () => {
  assert.equal(imageHostIssue({ ...image, reference: null }, [host]), 'unresolved')
  assert.equal(imageHostIssue({ ...image, architectures: [] }, [host]), 'unresolved')
  assert.equal(imageHostIssue(image, undefined), 'hostsUnknown')
  assert.equal(imageHostIssue(image, [{ ...host, status: 'pending' }]), 'noHosts')
  assert.equal(imageHostIssue(image, [{ ...host, online: false }]), 'hostsOffline')
  assert.equal(imageHostIssue(image, [{ ...host, enabled: false }]), 'schedulingOff')
  assert.equal(imageHostIssue(image, [{ ...host, report: {} }]), 'hostsUnknown')
  assert.equal(imageHostIssue(image, [{ ...host, report: { prerequisites_met: false } }]), 'checksFailed')
})

test('上传传输完成不等于镜像已入库，等待服务端受理',async t=>{
  let xhr
  const old=globalThis.XMLHttpRequest
  t.after(()=>{if(old===undefined)delete globalThis.XMLHttpRequest;else globalThis.XMLHttpRequest=old})
  globalThis.XMLHttpRequest=class {upload={};constructor(){xhr=this}open(){}setRequestHeader(){}send(form){assert.equal(form.get('display_name'),'开发环境')}}
  const observed=[];let resolved=false
  const done=systemImages.upload('开发环境', new File(['test'],'test.tar'),'one',v=>observed.push(v)).then(value=>{resolved=true;return value})
  for(const loaded of [3,10])xhr.upload.onprogress({loaded,total:10,lengthComputable:true})
  await Promise.resolve();assert.deepEqual(observed,[30,100]);assert.equal(resolved,false)
  xhr.status=202;xhr.response={id:'one',status:'pending'};xhr.onload();assert.equal((await done).status,'pending')
})
test('区别宿主能力、未验证的镜像与各驱动的静态检查', () => {
  const v2 = { ...image, schema_version: 2 }
  const missingInit = { ...host, report: { prerequisites_met: true, supported_schema_versions: [1, 2] } }
  const capable = { ...missingInit, report: { ...missingInit.report, init_digest: 'a'.repeat(64) } }
  assert.equal(imageHostIssue({ ...image, schema_version: 1 }, [host]), null)
  assert.equal(imageHostIssue(v2, [{ ...host, report: { prerequisites_met: true, supported_schema_versions: [1, 3] } }]), 'upgradeEngine')
  assert.equal(imageHostIssue(v2, [host]), 'upgradeEngine')
  assert.equal(imageHostIssue(v2, [capable]), 'notVerified')
  v2.compatibility = { arm64: { gvisor: 'supported', firecracker: 'guest_init_missing' } }
  assert.equal(imageHostIssue(v2, [missingInit]), 'checksFailed')
  const vm = { ...missingInit, report: { ...missingInit.report, driver: 'firecracker' } }
  assert.equal(imageHostIssue(v2, [missingInit, vm]), 'guest_init_missing')
  assert.equal(imageHostIssue(v2, [vm]), 'guest_init_missing')
  assert.equal(imageHostIssue(v2, [vm, capable]), null)
})
