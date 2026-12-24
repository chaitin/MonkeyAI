import assert from "node:assert/strict"
import test from "node:test"
import { asrModels, asrPayload } from "../src/lib/asr-models.ts"

function form() {
  const data = new FormData()
  for (const [key, value] of Object.entries({
    seconds: "60",
    perMinute: "0.123456",
    language: "auto",
    timeout: "60",
    workspace: "test",
    region: "cn-beijing",
  }))
    data.set(key, value)
  return data
}

test("五个上游使用固定协议，编辑不回填密钥", () => {
  assert.equal(asrModels.length, 5)
  for (const m of asrModels) {
    const input = asrPayload(m.id, form())
    assert.equal(input.protocol, m.batch ? "asr_batch_http" : "asr_realtime_ws")
    assert.equal(input.api_key, undefined)
    assert.equal(input.asr_pricing.audio_credits_per_minute, "0.123456")
    assert.equal(input.asr_config.max_duration_seconds, 60)
    assert.equal(
      input.provider_options.storage_profile_id,
      m.id === "fun-asr" ? "default" : undefined
    )
  }
})

test("火山旧版两段凭据不可缺失或与新版混用", () => {
  const data = form()
  data.set("appKey", "fixture")
  assert.throws(() => asrPayload("bigmodel", data))
  data.set("accessKey", "fixture")
  assert.equal(asrPayload("bigmodel", data).provider_options.app_key, "fixture")
  data.set("apiKey", "fixture")
  assert.throws(() => asrPayload("bigmodel", data))
})
