# 知识库容量统计与个人配额设计

**每位用户的全部个人库共享一个额度，系统库只展示已用量，不设上限。**

## 配置与展示

管理员在「知识库配置 → 并发与容量」统一设置学习并发、图片识别并发和个人知识库容量上限。默认 **0 GB**（表示不做限制），设置上限时允许输入正整数 MB 或 GB，范围 1 MB 至 1 TB。历史容量统计完成后，新设置从下次写入起生效。调低上限不会删除已有数据。

- **我的知识库**。顶部进度条显示「已用 780 MB / 1 GB，可用 220 MB」。汇总本人全部个人库（含停用库），不受筛选和分页影响。
- **单库用量**。管理端列表卡片、管理端详情和客户端详情均只显示本库已用量，不展示上限。管理端卡片和详情均先显示存储占用，最后显示学习情况。协作写入计入库主额度，协作者看不到库主总额度。

### 保存与上传流程

**只统计已提交的文档。** 上传和解析不占额度，并发度沿用现有限制。初检通过后，其他任务仍可能先用完剩余空间。

```mermaid
flowchart TD
    A{上传前初检通过？} -->|否| B[拒绝上传]
    A -->|是| C[保存原件并解析，不持有配额锁]
    C --> D[开启事务，按库主 ID 加锁]
    D --> E{按最新用量校验，本次新增是否超额？}
    E -->|否| F[写入文档及大小字段]
    F --> G[提交事务，自动释放锁]
    E -->|是| H[回滚事务，自动释放锁]
```

手动编辑直接在保存时校验。系统库和不限额的个人库跳过额度判断，保留鉴权和用量统计。空间不足时保留编辑草稿。

## 容量口径

按整数字节校验，十进制展示（1 GB = 1,000 MB）。排除头像、目录、元数据、索引和学习产物。单文件限制不变。

### 文档大小展示

管理端和客户端的文档列表统一展示 `total_size_bytes`，目录不显示大小。

| 内容 | 字段 | 计算方式 |
| --- | --- | --- |
| Markdown 正文 | `size_bytes` | 服务端按最终正文的 UTF-8 字节数写入，忽略客户端声明值 |
| 文件原件 | `file_size_bytes` | RustFS 原件的实际字节数，无原件为 0 |
| 引用图片 | `image_size_bytes` | 按本文档内的对象键去重，累加 RustFS 图片字节数 |
| **文档总大小** | `total_size_bytes` | **以上三项之和** |

仅文档列表新增只读字段 `total_size_bytes`，由 SQL 查询计算。文档详情、创建、编辑的响应结构不变。

**图片仅在单篇文档内去重。** 例如，文档 A 引用同一张 3 MB 图片两次，文档 B 引用一次，两篇各计 3 MB，整库共计 6 MB。删除 A 后释放 3 MB，B 的用量不变。

### SQL 实时汇总

库级和个人 `used_bytes` 直接汇总已提交的文档行，不维护库级计数。个人概况和入库校验共用以下查询，`$1` 为库主 ID，包含停用的个人库。无原件、无图片或尚未回填的大小字段取 0，空库返回 0。

```sql
SELECT COALESCE(SUM(d.size_bytes + d.file_size_bytes + d.image_size_bytes), 0)::bigint AS used_bytes
FROM knowledge_base_documents d
JOIN knowledge_bases k ON k.id = d.kb_id
WHERE k.ownership_type = 'user' AND k.owner_user_id = $1
  AND d.node_type = 'document';
```

单库按 `kb_id` 汇总。管理端复用已有的单库文档数量查询，在同一次聚合中计算用量，空库返回 0。删除文档或整库提交后，下一次查询自然排除已删记录，删除接口不变。

### PDF 导入示例

上传 10 MB 的 PDF，文档显示 **14 MB**，个人用量增加 **14 MB**。21.2 MB 是示例合计，实际磁盘占用还受压缩和副本影响。

| 内容 | 假设大小 | 当前设计计入 |
| --- | --- | --- |
| PDF 原件 | 10 MB | 10 MB |
| 提取图片 | 3 MB | 3 MB |
| Markdown 正文 | 1 MB | 1 MB |
| 文档切片 | 1.2 MB | 0 |
| 向量数据 | 4 MB | 0 |
| 检索数据及索引 | 2 MB | 0 |
| **合计** | **21.2 MB** | **14 MB** |

## 写入、并发与失败恢复

```mermaid
sequenceDiagram
    actor U as 用户
    participant C as 客户端
    participant K as 知识库服务
    participant D as PostgreSQL
    participant S as 对象存储与解析服务
    U->>C: 选择文件上传
    C->>K: 提交文件与 upload_key
    K->>D: 鉴权、查重，按原件大小初检
    K->>S: 初检通过后保存原件并解析
    K-->>C: 返回任务上下文
    C-->>U: 显示处理中，用量不变
    C->>K: 查询解析结果
    K->>S: 获取正文和图片信息
    K->>D: 开启短事务，按库主 ID 加锁后执行 SQL 汇总并校验
    alt 允许写入
        K->>D: 写入文档及大小字段，提交后自动释放锁
        K-->>C: 返回文档 ID
        C-->>U: 刷新文档与用量
    else 超额
        K->>D: 回滚事务，自动释放锁
        K-->>C: 返回空间不足，停止自动重试
        C-->>U: 显示容量不足
    end
```

### 额度校验

1. **初检**。按原件大小检查剩余额度，不加锁、不计量。
2. **入库**。在 READ COMMITTED 事务中依次获取配置共享锁、库主事务级 advisory lock、库和文档行锁。系统库仅锁库和文档，修改配置取独占锁。
3. **校验并提交**。锁后复核归属、权限、版本和上限。新增取文档总大小，编辑取新旧大小之差。仅个人库限额大于 0 且净增量为正时，另发 SQL 汇总最新用量，超过剩余额度则拒绝。校验通过后同事务写入文档及三项大小。

### 失败与回收

- 失败不计量。[导入](knowledge-base-file-parsing.md)结果不明时先查 `imports/result`，已入库则直接返回。
- 上传沿用文件大小和并发限制。原件和新上传的临时图片保留至少 48 小时，超过导入凭证的有效期。每小时清理时先锁库，复核上传时间与文档引用。图片引用与容量统计共用 Markdown 和 HTML 解析逻辑。已引用图片只移除临时标记，未引用图片连同标记一起删除。解析失败时保留该批图片和标记，后续重试。历史图片不追溯清理。
- 删除知识库时先清理图片目录，成功后再清理临时标记目录。定时任务发现已删除知识库的过期标记时，删除对应图片和标记。
- 无法读取配置时暂停个人增量写入。已配置限额时，无法读取回填进度或用量也暂停个人增量写入。允许删除和不增加用量的编辑。

## 接口设计

超额业务码统一为 `KB_STORAGE_QUOTA_EXCEEDED`。仅库主可见 `available_bytes` 和本次净增量 `required_bytes`。客户端停止自动重试，保留已有的 `import_context`，有效期内可手动重试。

| 超额场景 | HTTP 状态码 | 响应 |
| --- | --- | --- |
| REST 普通保存、REST 或 MCP 直传初检 | 409 | 沿用 HTTP 错误结构，返回业务码 |
| REST 导入最终校验（上传或轮询） | 200 | `status=failed`、`code`、`error`、`retryable=false` |
| MCP multipart 直传时同步入库 | 201 | 同上，201 仅表示已接收原件，按 `status` 判断导入结果 |
| MCP 工具调用（含异步结果查询） | 200 | `result.isError=true`，`structuredContent` 包含 `code`、`message`、`references`，不使用 JSON-RPC 协议错误 |

### 管理端

仅管理员可读写并发与容量配置。GET 和 PUT 成功时均返回当前生效的三项设置，例如

```json
{"learning_concurrency": 1, "image_concurrency": 1, "per_user_storage_limit_bytes": 1000000000}
```

`per_user_storage_limit_bytes` 是每位用户全部个人库共享的字节上限。PUT 省略该字段时保留原值，显式传 0 取消限制，正值须为范围内的整 MB。传入 `null` 或其他无效值返回 400，整次保存不生效。管理端仅在用户修改容量时提交该字段。

#### 修改接口

| path | method | name | desc |
| --- | --- | --- | --- |
| `/api/admin/v1/kb-concurrency` | GET | 查询并发与容量 | 保留两项并发，新增 `per_user_storage_limit_bytes`，未配置时返回 0 |
| `/api/admin/v1/kb-concurrency` | PUT | 保存并发与容量 | `learning_concurrency`、`image_concurrency` 仍必填，均为 1～20 的整数。容量可选，兼容仅提交两项并发的请求，无需版本条件 |
| `/api/admin/v1/kb`、`/api/admin/v1/kb/{id}` | GET | 列表与详情 | 每个可见库增加 `used_bytes`，不返回库主个人总量或上限 |
| `/api/admin/v1/kb/{id}/documents` | GET | 文档列表 | 新增 `total_size_bytes` |
| `/api/admin/v1/kb/{id}/documents` | POST | 创建文档 | 保存大小字段，响应不变 |
| `/api/admin/v1/kb/{id}/documents/{documentId}` | PUT | 编辑文档 | 保存大小字段，响应不变 |
| `/api/admin/v1/kb/{id}/imports/upload`、`/api/admin/v1/kb/{id}/imports/query` | POST | 上传与解析入库 | 系统库入库时保存大小字段，不校验上限 |
| `/api/admin/v1/resource-imports` | POST | 资源包导入 | 逐篇保存大小字段，不校验个人额度 |

### 客户端

#### 新增接口

| path | method | name | desc |
| --- | --- | --- | --- |
| `/api/v1/kb/info` | GET | 查询知识库概况 | 根据登录身份返回本人的 `storage_usage`，不接受用户 ID |

```json
{
  "storage_usage": {
    "backfill_complete": true,
    "used_bytes": 780000000,
    "per_user_storage_limit_bytes": 1000000000,
    "available_bytes": 220000000
  }
}
```

进入「我的知识库」时并行请求概况和列表。容量变化后单独刷新概况，`GET /api/v1/kb` 的请求和响应保持不变。

`backfill_complete=false` 时显示「统计中」，隐藏进度条，不根据剩余额度阻止上传。容量字段均返回非负整数。客户端先判断 `per_user_storage_limit_bytes`，为 0 时表示不限，`available_bytes` 返回 0，隐藏进度条并显示「不限」。有限额时可用量为 `max(0, 上限 - 已用量)`。

#### 修改接口

| path | method | name | desc |
| --- | --- | --- | --- |
| `/api/v1/kb/{id}` | GET | 知识库详情 | 仅增加本库 `used_bytes`，不返回库主个人用量或上限 |
| `/api/v1/kb/{id}/documents` | GET | 文档列表 | 新增 `total_size_bytes` |
| `/api/v1/kb/{id}/documents` | POST | 创建文档 | 校验额度并保存大小字段，响应不变 |
| `/api/v1/kb/{id}/documents/{documentId}` | PUT | 编辑文档 | 校验额度并保存大小字段，响应不变 |
| `/api/v1/kb/{id}/imports/upload`、`/api/v1/kb/{id}/imports/query` | POST | 上传与解析入库 | 上传前初检，最终入库时校验并计量 |

图片上传与 AnyDoc 图片回调接口保持不变，图片随文档保存计量。

### MCP 客户端

#### 修改接口

| path | method | name | desc |
| --- | --- | --- | --- |
| `/mcp/kb/{id}/files/upload` | POST | 文件直传 | 初检超额返回 409，已接收原件后沿用 201。异步任务返回 `pending` |
| `/mcp/kb` | POST | 工具调用 | 创建、编辑、`kb_upload_file` 及 `kb_get_file_import_status` 的超额结果统一转为工具业务错误 |

## 数据库迁移

复用 `settings` 中 `kb_concurrency` 的 JSON 值，保留[原并发配置及回退规则](knowledge-base-models.md)。无需新增配置表、版本字段或修改配置键约束。

保存时在配置独占锁内用 PostgreSQL 的 JSONB 合并操作原子更新请求中明确提交的字段，并返回合并后的配置。同一字段以最后成功提交的值为准。旧管理端只提交并发时，已保存的容量上限不变。

### 结构迁移

在 `backend/migrations` 新增配对的 `000080_kb_document_storage.up.sql` 和 `.down.sql`。升级脚本仅增加以下两列和非负约束，不访问 RustFS。降级脚本只移除这两列及其约束，保留原有正文大小。

表 `knowledge_base_documents`

| 字段名 | 字段类型 | 变更类型 | 是否必须变更 | 字段用途 |
| --- | --- | --- | --- | --- |
| size_bytes | bigint | 修改 | 必须 | 复用原列，修正历史正文大小，避免客户端传值影响汇总 |
| file_size_bytes | bigint NOT NULL DEFAULT 0 | 新增 | 必须 | 独立记录原件大小，避免正文编辑影响计量，无原件为 0 |
| image_size_bytes | bigint NOT NULL DEFAULT 0 | 新增 | 必须 | 保存单篇文档去重后的图片总字节数，无图为 0，供列表与配额查询直接汇总 |

### 服务升级后自动回填

所有写入实例升级后，由后端 `internal/kb.Service.Run` 异步回填历史容量，不阻塞应用启动。代理实例不执行。每批最多 16 篇，批次间隔 200 毫秒，失败后等待 15 秒重试。新版本从首次写入起就保存三项大小。回填覆盖全部个人库和系统库，含停用库，跳过目录。

1. **领取任务**。通过 PostgreSQL advisory lock 保证同一时间只有一个实例执行。以数据库名、schema 和文档表 OID 的组合摘要为键，在共享对象存储的 internal/maintenance/kb/80/ 下保存游标或完成标记，与用户资源隔离，不计入配额。已完成则跳过，中断后从最后成功批次的下一条继续。
2. **计算大小**。按文档 ID 分批读取，正文取 `octet_length(content)`。按 `storage_key` 查询原件长度，解析正文中的本库图片引用，单篇内按对象键去重后累加对象长度。使用对象元数据，无需下载文件。无原件或无图片填 0。
3. **安全写回**。对象查询在事务外完成。按文档 ID 和读取时的版本条件更新三项大小，不修改正文、版本或学习状态。版本变化则重读重算，已删除则跳过。整批提交后推进游标，重复执行直接覆盖计算值。
4. **异常处理**。历史原件或图片读不到大小时，仅该对象按 0 字节计算，记录告警并继续回填。图片引用解析失败时，该文档的图片大小按 0 计算。正文和其他已读取的大小照常计入。回填完成后不会自动重算，统计值可能偏低。新建和编辑文档仍按正常规则校验。
5. **进度恢复**。数据库或进度读写失败时重试，不使用大小字段判断进度。仅在进度对象不存在时从头回填。

## 兼容性与发布

- **升级**。沿用 Compose 的 `migrate` → `backend` 顺序更新迁移镜像和后端镜像，随新版后端发布 OpenAPI。先停旧写入实例再启动新版后端，避免遗漏文档大小。旧后端会整项覆盖配置，须等所有后端升级后再开放容量设置。管理端和客户端可随后分批升级。后端须能读写 RustFS 的内部维护目录，各独立数据库环境使用独立存储桶。无需新增容器、端口、环境变量或挂载。
- **启用**。回填期间允许正常读写，容量按已写入的数值展示并标注「统计中」，暂不执行配额拦截。完成后各实例按统一配置启用限制，上限为 0 时仍不限额。空库部署直接完成。
- **回滚**。仅回退管理端时，已设上限仍生效。回退后端前先备份设置，停用拦截并停止回填，回退依赖容量功能的前端，清除本次回填进度及完成标记。需要撤销表结构时再执行降级脚本。再次升级时恢复容量配置并全量重算，覆盖旧版本运行期间的新增和修改。
