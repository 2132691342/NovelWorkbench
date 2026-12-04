# 接口契约

通用约定、响应包络、业务码映射、中间件链与白名单、权限码、探针、特殊端点、分页与前端消费规则。
按模块分组的完整接口清单见 [endpoints.md](endpoints.md)。

## 1. 通用约定

| 项 | 约定 | 代码位置 |
| --- | --- | --- |
| 业务前缀 | `/api/v1` | `api/router.go` 的 `v1 := router.Group("/api/v1")` |
| 探针路径 | `/health`、`/ready`，注册在 `/api/v1` 之外 | `NewRouter` |
| 接口数量 | `/api/v1` 下 132 条，另有 2 条探针，共 134 条路由注册 | `router.go` |
| 允许方法 | 仅 `GET` / `POST`；`OPTIONS` 只用于 CORS 预检 | `pkg.MethodWhitelistMiddleware` |
| 请求编码 | `POST` 默认 `application/json`（`ShouldBindJSON`）；`/knowledge/upload` 为 `multipart/form-data` | 各 `*_api.go` |
| 查询参数 | `GET` 用 query（`ShouldBindQuery`），路径变量用 `c.Param` | 各 `*_api.go` |
| 鉴权头 | `Authorization: Bearer <access_token>` | `pkg.AuthMiddleware` |
| 链路头 | 请求 `X-Request-ID` 透传；缺省生成 `REQ_` 前缀 ULID，响应头回写同值 | `pkg.RequestIDMiddleware` |
| 幂等头 | 请求 `Idempotency-Key`；重放时响应带 `Idempotent-Replay: true` | `pkg.IdempotencyMiddleware` |
| 业务码 | 字符串 `SUCCESS` 或 `ERR_*` | `domain/common.go` 的 `RespCode*` |
| ID 形态 | 业务前缀 + 26 位大写 ULID | `domain` 的 `IDPrefix*` |
| 时间 | 视图对象一律 RFC3339 字符串，零值给空串；日期参数为 `YYYY-MM-DD` | `pkg.FormatTime` 与各 VO |
| 数据归属 | 项目域资源经 `mustOwnProject` / `mustOwnChapter` / `mustOwnDoc` / `mustOwnSession` 校验，越权返回 `ERR_FORBIDDEN` | 各 service |

CORS（`router.go`）：`AllowAllOrigins: true`，放行方法 `GET`/`POST`/`OPTIONS`，放行头 `Origin`、`Content-Type`、`Authorization`、`X-Request-ID`、`Idempotency-Key`，暴露头 `X-Request-ID`、`Idempotent-Replay`，预检缓存 12 小时。

HTTP 服务端 `WriteTimeout` 取 `server.write_timeout_sec`（配置为 0 表示不限，SSE 长连接需要），`ReadTimeout` 取 `server.read_timeout_sec`。

## 2. 响应包络

成功（`pkg.Ok`，HTTP 恒为 200）：

```json
{
  "resp_code": "SUCCESS",
  "resp_message": "ok",
  "trace_id": "REQ_01J...",
  "data": { "total": 0, "page_num": 1, "page_size": 20, "items": [] }
}
```

失败（`pkg.Fail` / `pkg.FailErr`）：

```json
{
  "resp_code": "ERR_INVALID_PARAM",
  "resp_message": "参数校验失败: Key: 'ProjectCreateREQ.ProjectName' ...",
  "trace_id": "REQ_01J...",
  "data": null
}
```

包络结构是 `domain.BaseRESP`（`resp_code` / `resp_message` / `trace_id`）加 `domain.DataRESP[T].data`。`pkg.FailErr` 对 `*pkg.BizError` 保留其业务码与文案；其他 `error` 记 `unhandled_error` 日志后统一输出 `ERR_INTERNAL` 与「服务内部错误，请稍后重试」。绑定失败由各处理器的 `bindErr` 转成 `ERR_INVALID_PARAM`，消息前缀固定「参数校验失败: 」。无返回体的写接口 `data` 为 `null`。

## 3. 业务码 → HTTP 状态

映射唯一入口 `pkg.HTTPStatusForCode`（`backend/internal/pkg/response.go`），未知码归 500。

| 业务码 | HTTP | 语义 | 典型触发 |
| --- | --- | --- | --- |
| `SUCCESS` | 200 | 成功 | 正常返回 |
| `ERR_INVALID_PARAM` | 400 | 参数校验失败 | `binding` 校验失败、非 GET/POST 请求、幂等键同键异体、配置值越界 |
| `ERR_UNAUTHORIZED` | 401 | 未登录或登录失效 | 缺令牌、JWT 解析失败、令牌已吊销、账号禁用、密码版本落后、旧密码不符 |
| `ERR_FORBIDDEN` | 403 | 无权限 | 缺权限码、非资源归属人、模型未授权 |
| `ERR_NOT_FOUND` | 404 | 资源不存在 | 按 ULID 查不到（查询类接口；删除类接口幂等返回成功） |
| `ERR_CONFLICT` | 409 | 资源冲突 | 重名、邮箱重复、角色仍有用户挂载、同键请求正在处理中 |
| `ERR_BIZ_FAILED` | 400 | 通用业务失败 | 删除默认模型、删除含模型的供应商、内置项删除、仅失败任务可重试 |
| `ERR_AI_PROVIDER` | 502 | AI 调用失败 | 无可用模型、供应商停用、上游报错 |
| `ERR_STORAGE` | 503 | 基础设施异常 | MinIO / Manticore / RabbitMQ 失败、`/ready` 依赖未就绪 |
| `ERR_INTERNAL` | 500 | 服务内部错误 | 未归类 error、panic 恢复、权限判定报错、用户状态校验报错 |

`ERR_BIZ_FAILED` 与 `ERR_INVALID_PARAM` 同为 400，客户端必须以 `resp_code` 而非 HTTP 状态区分。

## 4. 中间件链与白名单

`api.NewRouter` 的装配顺序：

```mermaid
flowchart LR
  A[Recovery] --> B[RequestID] --> C[Logger] --> D[CORS] --> E[MethodWhitelist]
  E --> P["探针 /health /ready"]
  E --> G[Auth] --> G2[Idempotency] --> H[Audit] --> I[RequirePerm] --> J[Handler]
```

| 序 | 中间件 | 作用域 | 作用 | 失败输出 |
| --- | --- | --- | --- | --- |
| 1 | `pkg.RecoveryMiddleware` | 全局 | 捕获 panic，记 `http_panic` 与堆栈后中止链 | `ERR_INTERNAL` / 500 |
| 2 | `pkg.RequestIDMiddleware` | 全局 | 分配或透传 `X-Request-ID`，写 gin 上下文键 `request_id` 与 request context | 无 |
| 3 | `pkg.LoggerMiddleware` | 全局 | 出口记 method / path / status / latency_ms | 无 |
| 4 | `cors.New(...)` | 全局 | 处理预检 | 无 |
| 5 | `pkg.MethodWhitelistMiddleware` | 全局 | 仅放行 GET / POST | `ERR_INVALID_PARAM` / 400「仅支持 GET/POST」 |
| 6 | `pkg.AuthMiddleware` | 仅 `/api/v1` 组 | 校验令牌、吊销名单、用户状态、密码版本，注入 `user_ulid` 与 actor context | `ERR_UNAUTHORIZED` / 401；状态校验报错 `ERR_INTERNAL` / 500 |
| 7 | `pkg.IdempotencyMiddleware` | 仅 `/api/v1` 组（可空） | 写动作按 `Idempotency-Key` 只执行一次；必须排在鉴权之后（键按用户隔离） | `ERR_INVALID_PARAM` / `ERR_CONFLICT` |
| 8 | `pkg.AuditMiddleware` | 仅 `/api/v1` 组 | 记录 POST 审计（请求体 + 响应体） | 不阻断业务，落库失败只告警 |
| 9 | `pkg.RequirePermMiddleware` | 分组级 | 校验权限码 | `ERR_FORBIDDEN` / 403；判定报错 `ERR_INTERNAL` / 500 |

`/health`、`/ready` 注册在 `/api/v1` 组之前，只经过 1–5，不鉴权、不审计。

鉴权内部顺序：命中跳过名单直接放行 → 取 `Authorization`（缺省 401「未登录」）→ `JWTSigner.ParseClaims`（失败 401「登录已失效」）→ `TokenStore.IsRevoked` 命中 401「登录已失效」→ `UserStateChecker` 返回 `active` 与当前 `pwd_epoch`（用户不存在或禁用 401「账号不存在或已被禁用」，判定报错 500）→ 令牌内 `pwd_epoch` 落后于库内版本时 401「密码已变更，请重新登录」。

### 4.1 免鉴权白名单

`cmd/server/main.go` 传给 `pkg.AuthMiddleware` 的 `skipPaths` 只有 `/api/v1/auth/login`。其余 `/api/v1` 路径一律要求登录；系统不开放注册，账号只能由管理员经 `/admin/user/create` 创建。

### 4.2 幂等跳过名单

传给 `pkg.IdempotencyMiddleware` 的 `skipPaths` 为 `/api/v1/auth/login`、`/api/v1/auth/logout`：这两个动作本身「重放即重做」，缓存首响应会把旧令牌再发一次。

### 4.3 审计跳过名单

传给 `pkg.AuditMiddleware` 的 `skipPaths`：

| 路径 | 原因 |
| --- | --- |
| `/api/v1/auth/login` | 尚无登录用户可归属 |
| `/api/v1/auth/logout` | 不落审计 |
| `/api/v1/chat/send` | 高频流式调用，响应体不可采样 |

审计规则（`pkg/access_middleware.go`）：只记录 `POST`；`action_code` 取路径去掉 `/api/v1/` 前缀；所有 POST 都会读 body 提取目标（`auditTargetKeys` 白名单覆盖 user / role / menu / project / chapter / document / prompt / tool / model / provider / chat_session / notification），body 采样上限 32KB、`multipart` 不采样且读后还原，凭据字段（`password_text`、`new_password_text`、`old_password_text`、`api_key_text`、`access_token`）脱敏为 `***`；响应体同样采样 32KB（超限追加截断标记，非 JSON 流式响应记占位说明），从包络解析 `resp_code` / `resp_message`，按 HTTP 状态推导 `log_level_code`（`info` / `warn` / `error`）；落库失败只记 `audit_record_failed` 告警。

### 4.4 审计 span 模型与动作名

一条审计行是链路里的一个 span，`span_type_code` 固定五种：

| span_type_code | 写入点 | 说明 |
| --- | --- | --- |
| `http` | `pkg.AuditMiddleware` | 入口 POST，链路根 span，`parent_span_code` 为空 |
| `workflow_step` | `service/workflow_steps.go` | 工作流每一步，`parent_span_code=workflow/run/create` |
| `ai_call` | `service/audit_ai.go`（对话 / 工作流 / 开书共用） | 一次模型调用，带 `model_name` / `token_count`，不落 prompt 全文 |
| `job` | 预留，当前无写入点 | 异步任务 |
| `system` | `service/audit_service.go` | 系统维护动作（如 `system/audit.purge`） |

`action_name` 由 `pkg/audit_names.go` 的 `auditActionNameMap` 提供，键是动作码，未登记时回落动作码本身；`AuditActionLabel` 供中间件使用，`AuditActionNameOf` 额外按前缀归类后台与 AI 动作（如 `ai/workflow/<步骤类型>` 映射为「AI 出稿 / 修订 / 复审 / 摘要」）。`AuditService.Record` 在 `ActionName` 为空时自动补齐。

列名转义与结构退化自愈见 [storage.md](storage.md) 1.2。

### 4.5 写请求幂等

`pkg.IdempotencyMiddleware`（`backend/internal/pkg/idempotency.go`）：

- 键来自请求头 `Idempotency-Key`，缓存键 `nw:idempotency:<sha256(用户 + 路径 + 键)>`，按用户隔离；
- 仅路径末段命中白名单（`create`/`save`/`update`/`delete`/`restore`/`upload`/`reindex`/`review`/`invoke`/`set_default`/`grant`/`test`/`read`/`read_all`/`apply`/`retry`/`change`/`reset_password`）才生效；列表、详情等查询类 POST 不缓存，否则会读到写前快照；
- 首请求 `SET NX` 抢占并写 `processing`，成功后 `SET XX` 覆盖为 `done` 并保留 24 小时；重放直接返回首响应并带 `Idempotent-Replay: true`；
- 同键不同请求体返回 `ERR_INVALID_PARAM`「同一 Idempotency-Key 不能用于不同的请求内容」，同键仍在处理中返回 `ERR_CONFLICT`「相同请求正在处理中，请稍候」并带 `Retry-After: 1`；
- 只有 2xx 才缓存：非 2xx 会 `DEL` 释放键，允许客户端改正后重试；
- 请求体与响应体缓存上限均为 1MB，超限放弃缓存；Redis 不可用时降级为普通请求。

### 4.6 删除幂等

所有删除接口遵循「目标已不存在 = 删除成功」：项目、卷、章节、角色、角色关系、设定、大纲节点、场景卡、知识文档、会话、提示词、工具、角色、菜单、模型供应商、模型目录、用户在查不到目标时直接返回 `SUCCESS`。越权（目标存在但不归属当前用户）仍返回 `ERR_FORBIDDEN`。

## 5. 权限码

权限码定义在 `backend/internal/domain/role.go`，共 14 个常量。`RequirePermMiddleware` 通过 `pkg.PermChecker`（由 `service.RoleService` 实现）判定，`HasPerm` 遍历用户全部角色的 `perm_codes_json`，命中 `*` 视为全部权限。

| 权限码 | 常量 | 校验路由 |
| --- | --- | --- |
| `*` | `PermAdminAll` | 通配，内置 `admin` 角色持有；不绑定单点路由 |
| `system:user:manage` | `PermUserManage` | `/admin/user/*`（5 条） |
| `system:role:manage` | `PermRoleManage` | `/admin/role/*`（3 条） |
| `system:menu:manage` | `PermMenuManage` | `/menu/list`、`/menu/detail/:MenuULID`、`/menu/save`、`/menu/delete` |
| `system:perm:read` | `PermPermissionRead` | `/menu/permission/catalog` |
| `system:audit:read` | `PermAuditRead` | `/admin/audit/*`（8 条） |
| `system:loginlog:read` | `PermLoginLogRead` | `/admin/login_log/list` |
| `system:model:manage` | `PermModelManage` | `/model/provider/*`（4 条）、`/model/catalog/*`（6 条） |
| `system:usage:read` | `PermUsageRead` | `/model/usage/overview` |
| `system:status:read` | `PermSystemRead` | `/system/status` |
| `system:setting:manage` | `PermSettingManage` | `/setting/update` |
| `system:job:manage` | `PermJobManage` | `/admin/job/*`（3 条） |
| `prompt:manage` | `PermPromptManage` | `/prompt/save`、`/prompt/delete` |
| `tool:manage` | `PermToolManage` | `/tool/save`、`/tool/delete` |

未列入上表的其余 `/api/v1` 路由都是「登录用户即可访问」，数据范围由归属校验收窄。

权限目录（`GET /menu/permission/catalog`）由菜单表汇总：`buildPermCatalog` 先登记 `*`，再按菜单行的 `perm_code` 逐条登记（同码只登记一次），按权限码首段分组并升序返回。新增权限码只需在菜单管理里登记一行，无需改代码。

角色授权规则（`service/role_service.go`）：提交的 `perm_codes` 先经权限目录校验，未登记编码返回 `ERR_INVALID_PARAM`；`*` 只允许 `admin` 持有；`perm_codes` 缺省表示「不修改」，传 `[]` 才清空；内置角色启动时自动修复（`admin` 固定 `*`，其他剔除 `*` 与未登记编码）；菜单删除或停用后 `PrunePermCode` 从所有角色剔除悬挂权限码。

### 5.1 密码版本与强度

`users.pwd_epoch` 记录密码版本，签发 JWT 时写入 `pwd_epoch` 声明；鉴权每次比对，落后即 401「密码已变更，请重新登录」。本人改密与管理员重置都会 `pwd_epoch + 1`，旧令牌立刻失效。本人改密接口返回新令牌（`UserPasswordChangeDTO`），前端收到后立即替换本地令牌。

三条设置新密码的入口共用 `service/password_rule.go` 的 `validatePasswordStrength`：`/admin/user/create` 的 `password_text`、`/admin/user/reset_password` 的 `new_password_text`、`/profile/password/change` 的 `new_password_text`，规则为「长度 ≥ 8 且同时包含字母与数字」，不满足返回 `ERR_INVALID_PARAM`；改密时新旧密码相同也拒绝。登录比对不经过该校验，历史短密码仍可登录。

## 6. 探针

| 方法 | 路径 | 鉴权 | 成功 data | 失败 |
| --- | --- | --- | --- | --- |
| GET | `/health` | 免鉴权 | `{"status":"up"}` | 不会失败（`healthCheck` 不检查依赖） |
| GET | `/ready` | 免鉴权 | `{"status":"ready"}` | 依赖 Ping 失败返回 `ERR_STORAGE` / 503「依赖未就绪」 |

两者都走 `pkg.Ok` 包络。`/ready` 的检查函数由 `main.go` 注入（`RouterDeps.ReadyCheck`，带 2s 超时的 Postgres Ping）。

## 7. 特殊端点

### 7.1 `POST /chat/send`（SSE）

流开始前的失败（绑定校验、鉴权、模型不可用）仍返回普通 JSON 包络；流开始后（响应头已提交）的失败只能经 SSE `error` 事件下发，服务端只记日志。

响应头在首条事件写出时提交（`sseChatWriter.begin`）：

| 头 | 值 |
| --- | --- |
| `Content-Type` | `text/event-stream; charset=utf-8` |
| `Cache-Control` | `no-cache` |
| `X-Accel-Buffering` | `no` |

事件行格式 `data: {json}\n\n`，每写一条即 `Flush`；无输出时每 `chatPingInterval = 15s` 发注释行 `: ping\n\n`。每条数据是 `domain.ChatStreamEventDTO`：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `seq` | int64 | 单调递增事件序号 |
| `event_type` | string | `thinking` / `chunk` / `done` / `error` |
| `session_ulid` | string | 会话 ULID |
| `message_ulid` | string | 助手消息 ULID |
| `content_text` | string | 增量思考（`thinking`）、增量文本（`chunk`）或完整文本（`done`） |
| `reasoning_text` | string | 完整思考过程（`done` 时给出，模型未返回推理内容时为空串） |
| `reference_list` | `[]KnowledgeChunkVO` | RAG 召回依据（`done` 时给出） |
| `tool_code_list` | `[]string` | 本轮模型实际调用的工具编码（`done` 时给出） |
| `error_message` | string | 错误信息（`error` 时给出） |

```mermaid
stateDiagram-v2
  [*] --> 请求校验
  请求校验 --> JSON错误: 绑定/鉴权/模型不可用
  请求校验 --> 流式生成: 通过
  流式生成 --> thinking: 推理增量
  thinking --> 流式生成
  流式生成 --> chunk: 正文增量
  chunk --> 流式生成
  流式生成 --> done: 完整文本 + 思考 + 引用依据
  流式生成 --> error: 上游失败
  done --> [*]
  error --> [*]
```

客户端断开连接会取消上游模型调用；生成失败不落库助手消息，只保留用户消息。`thinking` 只在模型返回推理内容（OpenAI 兼容的 `reasoning_content` / Anthropic 的 thinking block）时出现。

### 7.2 `GET /knowledge/content/:DocULID`（原始字节）

成功时不返回业务包络，直接 `c.Data` 输出原文；失败路径仍由 `respondErr` 输出 JSON 包络。

| 项 | 行为 |
| --- | --- |
| `Content-Type` | `txt` → `text/plain; charset=utf-8`；`md` → `text/markdown; charset=utf-8`；`docx` → `application/vnd.openxmlformats-officedocument.wordprocessingml.document`；`pdf` → `application/pdf`；其他 → `application/octet-stream` |
| `Content-Disposition` | `inline; filename*=UTF-8''<url-escaped doc_name>` |

### 7.3 `POST /knowledge/upload`（multipart）

表单字段：`project_ulid`（必填）、`doc_name`（必填，≤128）、`file`（文件字段名固定）。扩展名白名单 `txt`/`md`/`docx`/`pdf`，其他返回 `ERR_INVALID_PARAM`；超过 `app.upload_max_mb`（`NW_APP_UPLOAD_MAX_MB`）同样返回 `ERR_INVALID_PARAM`。成功返回 `KnowledgeDocumentVO`（`doc_status_code='pending'`），索引在后台完成。

### 7.4 `POST /publish/export`（大对象导出）

一次返回 `PublishExportVO`：发布要素（书名、署名、分类、频道、状态、简介、字数、卷章数）、`full_text`（全本 TXT：要素头 + 逐章标题与正文）、`chapter_list`（逐章规整后的标题与正文）、`issue_list`（发布体检清单，级别 `error`/`warn`/`info`）。`chapter_ulid_list` 为空表示全书，最多 500 章。该接口不分页，响应体可能达数 MB。

### 7.5 有副作用的管理端点

`POST /admin/audit/purge` 立即执行一次留存清理（Manticore 审计 + `login_logs`），返回 `AuditRetentionVO`（两类删除条数与当前条数），清理动作本身落一条 `system/audit.purge` 审计。`POST /admin/job/retry` 只接受 `failed` 任务，重投后把任务置 `queued`、`retry_count=0` 并把文档置 `pending`。

## 8. 分页约定

| 项 | 规则 |
| --- | --- |
| 请求字段 | `page_num`、`page_size`（`domain.PageREQ`，JSON body 与 query 同名） |
| `page_num` | 从 1 开始；`<= 0` 归一为 1 |
| `page_size` | 缺省 20；`<= 0` 或 `> 100` 归一为 20 |
| 归一入口 | `PageREQ.Normalize()`，各 service 查询前调用 |
| 响应结构 | `PageDTO<T>`：`total`、`page_num`、`page_size`、`items` |

返回 `PageDTO` 的端点：

| 端点 | 分页字段来源 | 备注 |
| --- | --- | --- |
| `POST /project/list` | JSON body | |
| `POST /knowledge/list` | JSON body | |
| `GET /knowledge/chunk/list/:DocULID` | query | |
| `POST /chat/history` | JSON body | 伪分页：`created_at ASC` 全量返回，`page_num=1`、`page_size=items.length`、`total=items.length`，请求里的分页字段不生效 |
| `POST /notification/list` | JSON body | |
| `POST /workflow/run/list` | JSON body | |
| `POST /admin/user/list` | JSON body | |
| `POST /admin/role/list` | JSON body | |
| `POST /admin/audit/list` | JSON body | 记录视图，一行一个 span |
| `POST /admin/audit/trace/list` | JSON body | 链路视图，一行一次入口请求 |
| `POST /admin/login_log/list` | JSON body | |
| `POST /admin/job/list` | JSON body | |

返回普通数组、全量不翻页的端点：`/chapter/snapshot/list/:ChapterULID`、`/character/list`、`/lore/list`、`/prompt/list`、`/tool/list`、`/outline/list`、`/outline/scene/list`、`/continuity/fact/list`、`/continuity/hook/list`、`/continuity/summary/list`、`/chat/session/list`、`/workflow/template/list`、`/workflow/run/pending`、`/model/provider/list`、`/model/catalog/list`、`/menu/list`、`/menu/permission/catalog`、`/setting/list`、`/publish/genre/list`。

## 9. 前端消费规则

实现位于 `frontend/src/request/index.ts`、`frontend/src/api/http.ts`、`frontend/src/composables/useSSE.ts`、`frontend/src/utils/idempotency.ts`。

| 规则 | 实现 |
| --- | --- |
| 基础路径与超时 | Axios 实例 `baseURL: API_BASE_PATH`（`/api/v1`），`timeout: REQUEST_TIMEOUT`（120000 ms） |
| 令牌注入 | `beforeRequest` 从本地存储读 token 写 `Authorization: Bearer <token>`；`FormData` 不写 `Content-Type`，交给 axios 生成 boundary |
| 包络解包 | `transformResponse` 校验 `resp_code === 'SUCCESS'`，成功时直接返回 `envelope.data`；`get<T>` / `post<T>` 的 `T` 即 `data` 类型 |
| 失败归一 | 非成功包络或无响应体统一构造 `ApiError`（`resp_code` / `resp_message` / `trace_id` / `http_status`）；无响应体归为 `ERR_INTERNAL`、`http_status = 0` |
| 未授权 | `ERR_UNAUTHORIZED` 且非 `/auth/login` 时清会话并跳 `/login`，登录接口自身 401 视为凭据错误 |
| 静默失败 | `NWRequestConfig.silent_error` 落到请求层 `silent`，跳过统一 `ElMessage` 提示 |
| 幂等键 | 每个 POST 由 `withIdempotencyKey` 注入 26 位 ULID 的 `Idempotency-Key`；调用方显式传入时尊重调用方（重试复用同键） |
| 单飞合并 | `WRITE_ACTION_FLAGS` 与后端写动作白名单一致；相同 URL + 相同请求体的在途写请求复用同一 Promise，`FormData` 不参与合并 |
| 不存在判定 | `isApiNotReadyError` 对 `ERR_NOT_FOUND` 或 HTTP 404 返回 true |
| 二进制端点 | `/knowledge/content` 用 `fetch` 手动带 `Authorization` 取 Blob，不走包络解包 |
| SSE 不走 Axios | `/chat/send` 用 `fetch` + `ReadableStream`（`streamSsePost`）；`parseSseBuffer` 只消费以 `\n` 结尾的完整行，末尾半行留缓冲，跨 chunk 断行与多事件粘包都能解析，非法 JSON 行跳过 |
| 流取消 | `useSSE.startStream` 先中止上一条流；`stopStream` 触发 `AbortController.abort`，`AbortError` 静默结束、不触发 `onError` |
