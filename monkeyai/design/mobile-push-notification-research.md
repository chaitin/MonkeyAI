# 移动端消息推送调研（私有化部署场景）

> 调研时间：2026-12。各厂商政策与配额变化频繁（小米 2026 年 7 月新规、华为 2023 年分类配额等），上线前请以官网最新文档为准。

## 1. 背景与目标

MonkeyAI 服务端以**私有化部署**交付：每个客户独立部署自己的实例，没有统一的 SaaS 服务端，也没有平台方持有的厂商推送凭证。手机 App（`../mobile`，Expo 55 + React Native，包名 `com.chaitin.baizhi.monkeycode`，iOS 包名 `com.chaitin.baizhi.monkeycode`）已由官方商店分发（Android APK 走 `release.monkeycode-ai.com`，iOS 在 App Store，鸿蒙尚未提供）。客户端也支持 OEM 换牌/profile（`clientdist` 的 `oem_profile`），说明同一套客户端存在多品牌可能性。

目标：Agent 任务完成时，服务端能推通知到用户手机，覆盖 Android（含国产厂商通道）、iOS、鸿蒙。

## 2. 私有化部署带来的关键约束

推送注册链路里，有两个“归属”决定了架构：

1. **安装包 / 应用凭证的归属**：APNs 证书、FCM Service Account、华为/小米/OPPO/vivo/荣耀的 AppId/Secret，全部绑定在一个具体的应用（包名 + 签名）上。私有化实例必须拿着**该 App 的厂商凭证**才能推。因此：
   - 只要手机 App 是 MonkeyAI 官方安装包，凭证就应当由**官方**持有并配置进每个部署实例，客户不需要自己申请厂商账号；
   - 若客户自己二次打包/换包名上架，或者做 OEM 换牌，则每个包名都需要一套新的厂商凭证，申请门槛（见第 3 节）会落到客户自己头上。
2. **统一聚合服务也没有“公共实例”**：个推/极光/TPNS 的 API 也需要 appKey/appSecret，绑定到你在该平台注册的应用（包名）。所以**聚合服务并不消除私有化部署的凭证配置问题**，只是把厂商凭证的申请和托管集中到聚合平台（聚合平台仍然要你提供各厂商凭证去开通厂商通道，或通过其自有通道下发）。

结论：私有化部署下，**服务端里“配置推送凭证 → 发消息”是必经的一环**，差别在于凭证从哪来、要配几套。

此外还有两个现实约束：
- 私有化实例可能完全在**内网**，没有出公网能力；此时服务端无法直连 FCM/APNs/厂商接口，只能由客户端或出口代发（见 4.4）。
- 服务端只负责“发通知”，客户端负责“收通知”。推送到达后的展示、点击跳转由 App 本地完成，服务端不需要统一收口。

## 3. 各推送服务对比

### 3.1 厂商直连

| 平台 | 协议 / 鉴权 | 费用 | 私有化相关要点 |
|---|---|---|---|
| FCM（Android 海外） | HTTP v1 JSON，OAuth2 Service Account | 免费 | 一个 Firebase 项目对应一个应用包名；凭证是 JSON 文件，适合作为实例配置项 |
| APNs（iOS） | HTTP/2 + JSON，p8 token 或证书 | 免费（Apple 开发者账号 99 美元/年） | p8 key 绑定 Team，可复用于同 Team 的多个 App；证书需按生产/沙盒区分 |
| 华为 Push Kit（Android 华为/鸿蒙 4 及以下）+ HarmonyOS NEXT | REST，OAuth2（AGC 应用凭证） | 免费 | AGC 项目 + 应用，**要求应用在华为应用市场已上架**才能开通推送；HarmonyOS NEXT 用独立 Push Token 与接口 |
| 小米推送 | HTTP/2 JSON，AppSecret + 签名 | 免费 | 2026-07 新规：私信消息需**模板**下发（2026-12-31 前完成模板接入）；公信消息每日每设备 5–8 条；默认通道每日每设备 1 条 |
| OPPO 推送 | HTTP(S)，AppKey + MasterSecret | 免费 | 正式推送要求应用**已在 OPPO 应用商店上架**；未上架只能小量测试 |
| vivo 推送 | HTTP，AppId + AppKey + 签名 | 免费 | 需先定义系统消息/运营消息分类，否则默认按运营消息限流 |
| 荣耀推送 | REST，AppId + AppKey + Secret | 免费 | 消息分类配额，0–6 点管控 |
| 魅族 | REST | 免费 | 份额小，可选 |

直连的私有化要点：
- **每厂商一套凭证**，且多数要求应用已上架自家应用商店。对官方 MonkeyAI App，这些工作由官方一次性完成、把凭证作为实例配置交付；对客户自建包名，需要客户自己去申请。
- 服务端需要能访问厂商外网接口；内网隔离环境不行。
- 国产厂商的消息分类/模板/配额规则变化频繁，需要持续维护代码里的分类映射。

### 3.2 聚合推送服务

| 服务 | 覆盖 | 计费 | 私有化适配 |
|---|---|---|---|
| 个推 / uni-push | Android 厂商 + iOS + 鸿蒙 | SDK 免费，VIP 增值 | 需要一个在个推注册的应用（绑定包名）及 appKey/appSecret，配置进实例；厂商通道需在个推后台逐个开 |
| 极光 JPush | 同上 | 免费额度 + 按 DAU | 同上，提供 REST API，适合服务端调用 |
| 腾讯 TPNS | 同上 | 按平台 DAU | 同上 |
| 阿里云移动推送 | 同上 | 按量 | 同上 |

聚合服务的要点在私有化场景下被放大：
- 它需要服务端实例配置聚合平台的 appKey/appSecret，并为每个厂商通道配置凭证——**凭证管理和申请量并没有消失，只是集中了**；
- 聚合平台是所有私有化实例共享的外部依赖，需要每个部署都能出公网；
- 对私有化客户来说，数据会经过第三方平台（虽然只含推送内容），有安全/合规顾虑；
- 好处是客户端 SDK 已经封装好了“设备在哪个厂商、用哪个通道、厂商限额”等逻辑，一家客户上线成本低。

### 3.3 私有化部署下的选项对比

| 方案 | 客户需配置 | 服务端出公网 | 覆盖 | 维护成本 | 适用 |
|---|---|---|---|---|---|
| A. 官方 App + 官方厂商凭证直连 | 实例填入官方下发的凭证 | 需要 | iOS + Android 厂商 + 鸿蒙 | 高（逐厂商适配） | 客户主要是官方 App |
| B. 官方 App + 聚合服务 | 实例填入聚合 appKey/secret | 需要 | 全部 | 低 | 快速交付 |
| B'. 官方 App + 统一推送服务器 + 聚合服务（推荐） | 实例只填 license/实例密钥 | 需要（只访问官方统一推送服务） | 全部 | 低（凭证与厂商适配集中在官方） | 私有化交付且希望客户零凭证配置 |
| C. 客户端自带/自建通道 | 无 | 不需要 | Android（长连）| 中 | 纯内网 |
| D. 无推送 | 无 | 不需要 | — | 低 | 不需要该能力的客户；推送作为可选项 |

## 4. 推荐方案

### 4.1 总体定位

**推送是可选能力**：未配置凭证的实例不发送任何推送，UI 不提示；配置后启用。凭证属于实例级配置（类似 `docker-compose` 的 `.env` 或后台设置），不要写死进镜像。

### 4.2 推荐：官方 App + 统一推送网关（Provider 抽象）

服务端内部定义统一 `Provider` 接口与设备表，具体后端可切换：

```
push_notifier.Send(ctx, device, notification)
   ├─ 设备平台 + 实例配置 → 选择 Provider（聚合 SDK / FCM / APNs / 华为 Push Kit）
   └─ Provider 实现内部处理各厂商协议、鉴权、分类、模板、配额与降级
```

- 实例配置里只保存**一种**后端类型及其凭证（例如“个推 appKey/secret”或“FCM service account JSON + APNs p8”）。
- 官方 App 的厂商凭证由官方统一申请并作为**部署交付物**下发，客户粘贴进实例配置即可，不要求客户自己有开发者账号。
- 客户端（`mobile`）用 `expo-notifications` 注册 token 并上报到**当前连接的实例**（`POST /api/.../push/devices`），与现有设备/登录态绑定。
- 服务端事件产生：在会话状态结束处（`monkeyai/backend/internal/session`）发起异步推送事件，不阻塞任务流程；用 outbox/队列表保证不丢，按 `session_id + turn_id + event_type` 幂等去重。

### 4.3 凭证与配置建议

- **实例配置项命名**（建议）：`MONKEYAI_PUSH_PROVIDER=geTui|jpush|fcm|apns|...`，配套字段拆分或用一个 JSON 配置文件，按现有 `setting` 模块存库（便于后台修改，参考 `backend/internal/setting`）。
- **官方凭证的交付**：官方可下发一份“推送配置片段”，实例管理员导入。注意 p8 私钥、FCM JSON 属于敏感信息，通过后台设置保存并加密存储，不写入日志。
- **客户自建包名**：文档里明确说明——需客户自己在各平台申请凭证，且需完成应用上架（OPPO/vivo/华为尤为严格）后才能开通正式推送。
- **OEM 换牌**：若存在多品牌包名，需要为每个包名单独申请一套凭证（或统一走一个多 App 的聚合账号），服务端按包名/渠道选择凭证。

### 4.4 无法出公网的私有化实例

如果实例完全内网隔离，服务端无法直连厂商/聚合接口，可选：
- **客户端代发（不推荐）**：客户端订阅 WebSocket/长连接，收到事件后本地弹通知——只能在 App 活着的时生效，不能替代系统推送；
- **出口代理**：服务端通过可出网的代理访问推送接口（现有 `HTTPS_PROXY` 配置已支持部分模块，需要明确推送模块是否走代理）；
- **内网网关**：在 DMZ 部署一个轻量“推送中继”，接收实例的推送事件并出公网调用厂商接口，凭证留在中继或实例中；
- **降级为“无推送”**：该实例关闭推送，App 内轮询/长连兜底。

建议在 README 的私有化部署章节写明：推送需要实例具备出公网能力，否则请使用内网网关或关闭该能力。

### 4.5 iOS / 原子化鸿蒙的补充

- iOS：APNs 需要 `apns-topic` 与 bundle id 一致；p8 可按 Team 复用；App 需在 Xcode 打开 Push Notifications capability。若使用 Expo Push Service，官方托管凭证的方式不适合私有化（凭证属于 Expo 账号），**私有化场景应直连 APNs 或自建/自管聚合账号**。
- 鸿蒙：当前官方客户端 `official.json` 中 `harmony` 为空，尚未提供鸿蒙客户端。若未来提供，需独立开发 HarmonyOS 应用集成华为 Push Kit，并按 HarmonyOS NEXT 的接口（独立 Push Token）单独接入，不能复用 Android 的接入方式。

### 4.6 其他设计要点（与上一版一致）

- 设备表：`user_id, device_id, platform, vendor_channel, push_token, provider, app_version, locale, enabled, last_seen_at`。
  - `platform` 规范为操作系统：`android` / `ios` / `harmony`，不要细到厂家，便于列表过滤、按平台批量查询与统计。
  - `vendor_channel` 单独记录**实际承载推送的厂商通道**：Android 上为 `fcm` / `huawei` / `xiaomi` / `oppo` / `vivo` / `honor` / `meizu`（无 Google 服务的设备走原厂通道）；`ios` 固定 `apns`；`harmony` 固定 `huawei`。由客户端上报（SDK 决定）或服务端按 token 形态/DeviceInfo 推断。
  - 两者职责不同：`platform` 决定“要不要给这台设备推 / 走哪类通知权限与渠道”，`vendor_channel` 决定“用哪个 Provider 与厂商凭证（appKey、消息分类、模板）发”。直连方案下 Provider 必须看 `vendor_channel`；聚合方案下虽然由聚合云识别厂商，服务端仍保留该字段用于限流、统计与告警。
- 触发点：会话结束/失败落库后的异步事件，不阻塞主流程。
- 幂等与合并：`session_id + turn_id + event_type` 去重；短时间内连续完成可合并（APNs/Android 支持 collapseId）。
- 重试与清理：5xx/429 退避重试；token 无效（卸载、重装）则删除设备。
- 限流：每用户/设备每分钟上限；同一会话完成事件一小时内只推一次。
- 内容：标题固定产品名，正文「任务已完成：{会话标题}」，点击 Deep Link 打开对应会话。
- 合规：国内应用商店要求隐私政策列明第三方推送 SDK，并延后初始化；消息分类必须如实申报，否则被厂商降级或限制。

### 4.7 消息流向时序

```mermaid
sequenceDiagram
    autonumber
    participant App as 手机 App (mobile)
    participant Inst as MonkeyAI 私有化实例
    participant Cloud as 聚合云 / 厂商云
    participant OS as 手机系统

    %% 1. 设备注册：App 向实例上报推送 token
    App->>App: 启动/登录后向推送 SDK 获取 token
    App->>Inst: POST /api/push/devices (device_id, platform, push_token)
    Inst-->>Inst: 写入设备表 user_id + push_token + platform

    %% 2. 业务事件：任务完成
    Inst-->>Inst: Agent 一轮结束 → 写入 outbox/队列表 (session_id, turn_id, event_type)

    %% 3. 分发与路由
    Note over Inst: 异步分发：查设备 → 去重(幂等)/限流/开关过滤
    Inst->>Inst: 按 platform + vendor_channel + 实例配置选择 Provider
    Inst->>Cloud: HTTPS 发送(token, 标题, 正文, deep link, 分类/collapse 键)

    %% 4. 云端转发
    Note over Cloud: 校验凭证、消息分类/模板/配额
    Cloud->>OS: 系统长连接下发到设备

    %% 5. 展示与点击
    OS-->>OS: 展示通知（渠道设置 / iOS 专注模式可能延迟）
    OS->>App: 用户点击 → Deep Link 打开对应会话

    %% 6. 失败回执
    alt 5xx / 429
        Cloud-->>Inst: 失败回执
        Inst->>Inst: 退避重试（超配额则停止）
    else token 无效
        Cloud-->>Inst: token 失效
        Inst->>Inst: 删除该设备记录
    end
```

> 私有化边界：唯一跨边界的出向连接是「实例 → 聚合云/厂商云」的 HTTPS 调用，携带实例配置的凭证；跨线时只传设备 token、通知内容与业务字段，不传用户隐私数据。内网隔离实例需改为经 DMZ 推送中继出公网，或关闭推送。

### 4.8 方案二：统一推送服务器（实例 → 官方统一推送服务 → 聚合 SDK → 厂商 → 手机）

私有化实例不再直接持有聚合平台或厂商凭证，而是把推送请求发给一个由官方（MonkeyAI 平台）托管的**统一推送服务器**，由它鉴权后转发给聚合 SDK（如极光）再下发厂商。

```
私有化实例 ──HTTPS + license/签名──▶ 统一推送服务器 ──REST──▶ 聚合平台(极光) ──▶ 厂商通道 ──▶ 手机
                                      │ 鉴权 / 配额 / 审计 / 凭证托管
```

#### 为什么这样可行且有价值

- **凭证只在官方手里**：极光 appKey/secret、各厂商 AppId/Secret 都配置在统一推送服务器，不写入每个私有化实例，也不随安装包分发；客户不需要自己有厂商账号或完成应用上架。
- **客户配置极简**：实例只需要一个 license（或实例密钥/证书）和统一推送服务器的地址，类似现有 `BAIZHIYUN_*` 远程计费的“服务地址 + 应用 ID + 证书由平台分配”的模式。
- **厂商政策集中维护**：小米 2026 新规、华为/荣耀分类配额等变化，只需改统一推送服务器，不必逐个客户升级。
- **私有化场景下的必要前提**：实例必须能访问统一推送服务器（公网或专线/代理）；完全内网的实例仍走 4.4 的 DMZ 中继。

#### 请求与鉴权设计

实例 → 统一推送服务器只有一个接口，例如 `POST /v1/push/send`：

```json
{
  "license": "<实例 license 或实例 ID>",
  "device_id": "...",
  "platform": "android|ios|harmony",
  "vendor_channel": "apns|fcm|huawei|xiaomi|oppo|vivo|honor|meizu",
  "push_token": "<客户端上报的 token>",
  "payload": { "title": "MonkeyAI", "body": "任务已完成：{会话标题}", "deeplink": "monkeyai://session/{id}" },
  "event_id": "<幂等键 session_id+turn_id+event_type>",
  "auth": { "instance_id": "...", "timestamp": 0, "signature": "HMAC/签名(license+body+timestamp)" }
}
```

鉴权建议：
- **license 不是明文 bearer token**：用实例密钥/证书对请求签名（HMAC 或 mTLS），license 只做实例标识与订阅校验；防重放校验 `timestamp` 与 `event_id`。
- **license 绑定实例**：一个 license 只对应一个部署实例（或一个客户），服务端记录该实例的设备数、每日推送量、可推平台，用于配额与计费；吊销 license 即停止服务。
- **最小化数据**：统一推送服务器只看到 token、通知内容、事件字段，不接触用户会话正文；如担心隐私，payload 可只带 `session_id`，完整内容由 App 拉起后从实例拉取（和微信“推送只做唤醒”一致）。
- **审计与告警**：按 instance_id 记录推送量、失败率、厂商限流返回，便于定位是厂商配额还是实例问题。

#### 与直连/聚合方案的取舍

| 维度 | 统一推送服务器 | 实例直连聚合 | 实例直连厂商 |
|---|---|---|---|
| 客户配置 | 仅 license + 地址 | 聚合 appKey/secret | 每厂商凭证 |
| 凭证归属 | 官方 | 客户/实例 | 客户/实例 |
| 厂商政策升级 | 官方统一改 | 逐实例改 | 逐实例改 |
| 官方运营成本 | 高（需长期运维一个公网服务、SLA、计费） | 低 | 低 |
| 数据经过第三方 | 官方统一服务 + 聚合 | 聚合 | 仅厂商 |
| 纯内网可用 | 否（除非中继） | 否 | 否 |

**建议**：把统一推送服务器作为**默认推荐**（客户零凭证配置、厂商适配集中），同时保留“实例直连聚合/直连厂商”作为高级选项（客户有自有厂商账号或对数据出域敏感时）。服务端内部仍用 4.2 的 Provider 抽象，是否经过统一推送服务器只是多一个 Provider 实现。

#### 统一推送服务器的额外职责（可选）

- 设备 token 校验/格式归一化，按 `platform`+`vendor_channel` 路由到聚合或直连；
- 额度控制（按 license 的每日/每月上限）、限流与退避；
- 失败回执回传实例（token 失效、厂商配额、5xx），由实例清理设备表；
- 与现有计费体系（`BAIZHIYUN_*`）打通：推送量可作为计费项或配额。

#### 风险

- **单点依赖**：统一推送服务器不可用则所有实例推送中断，需要多副本、降级与告警；实例侧必须异步、失败不阻塞任务。
- **合规与数据出境**：推送内容会经过官方服务与聚合平台，需要客户知悉（产品文档写明）；私有化客户往往在意“数据不出域”，这正是要保留“实例直连”选项的原因。
- **license 泄露**：license 只能标识实例，必须配合签名/mTLS，不能单独作为凭证；被吊销后应立即拒绝。

## 5. 风险
- 各厂商政策变动频繁（小米 2026 新规、华为/荣耀配额），需要持续跟进并预留分类/模板字段。
- 私有化客户若无法出公网，系统推送不可用，需要提前沟通。
- 客户二次打包/换包名后凭证独立，官方无法代为兜底。
- 推送失败不应影响任务本身，必须异步、可丢弃、可重试。

## 6. 参考资料

- Expo 推送文档：https://docs.expo.dev/push-notifications/sending-notifications/
- Expo FCM v1 迁移：https://expo.dev/blog/expo-push-notifications-migrating-to-fcm-v1
- 华为 Push Kit 指南：https://developer.huawei.com/consumer/cn/doc/harmonyos-guides/push-kit-guide
- 小米推送消息限制说明：https://dev.mi.com/xiaomihyperos/documentation/detail?pId=1656
- 个推厂商通道限额：https://docs.getui.com/getui/mobile/vendor/qps/
- vivo 消息分类：https://dev.vivo.com.cn/documentCenter/doc/695
- APNs 发送文档：https://developer.apple.com/documentation/usernotifications/sending-notification-requests-to-apns

## 7. 结论

私有化部署下，推送方案的重心从“选哪个服务”变成“**凭证归属与实例配置**”：
- 默认提供**可选的推送能力**，实例不配置则关闭；
- **推荐架构（4.8）**：实例 → 官方统一推送服务器（license 签名鉴权、凭证托管）→ 聚合 SDK（极光等）→ 厂商 → 手机。客户实例只配 license/地址即可，凭证不落客户环境，厂商政策升级集中维护。
- 服务端内部仍用 Provider 抽象按 platform + vendor_channel 路由：是否经过统一推送服务器、聚合还是直连厂商，都只是不同的 Provider 实现。
- 保留“实例直连聚合/直连厂商”作为高级选项：客户有自有厂商凭证，或对推送内容经过官方/聚合平台（数据出域）有顾虑时使用。
- 明确内网实例的限制与替代方案（DMZ 推送中继或关闭推送）。
