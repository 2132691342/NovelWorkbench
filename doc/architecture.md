# 系统架构

## 1. 系统定位

NovelWorkbench 是前后端分离的 AI 长篇小说创作工作台。写作主线是「项目 → 卷 → 章节」，同一工作台内并存四类资产：结构化故事资产（大纲、角色、设定、连续性账本）、正文与快照、知识资料与全文索引、提示词与工具资产；之上是自动化工作流与 AI 对话两个生产入口，旁边是一套完整的 SaaS 管理面。

| 关注点 | 结论 |
| --- | --- |
| 权威数据 | 业务主数据在 PostgreSQL，文档原文在 MinIO；Manticore 承载可重建的切片索引，以及只存于此的审计 span（`nw_audit`） |
| 写入时机 | 全部由作者显式触发；AI 产出先进候选态，人工审核后才写回章节正文 |
| 故障姿态 | PostgreSQL 连不上即退出；其余中间件失败只降级（令牌吊销、异步索引、原文存取、全文检索分别退化） |
| 检索方式 | 不接向量模型：双词法通道 + RRF 融合 + 可选对话模型重排，结果可解释、索引可整体重建 |
| 设计优先级 | 稳定性 > 体验 > 性能；查询多一跳、上下文偏长都可接受，数据错乱不可接受 |

## 2. 总体结构

```mermaid
flowchart LR
  B[浏览器 Vue 3 SPA] -->|HTTP/JSON| N[nginx: SPA + /api 反代]
  N -->|SSE / JSON| A[Gin HTTP API]
  A --> S[service 业务层]
  S --> R[repo 数据访问层]
  S --> AI[ai 模型能力域]
  R --> PG[(PostgreSQL 16)]
  R --> RD[(Redis)]
  R --> MQ[(RabbitMQ)]
  R --> MO[(MinIO)]
  S --> MC[(Manticore)]
  AI -->|OpenAI 兼容 / Anthropic| LLM[模型服务]
  MQ -.->|索引任务| W[KnowledgeWorker]
  W --> PG
  W --> MO
  W --> MC
```

两个运行实体：`backend`（Go 静态二进制）与 `frontend`（nginx 托管静态资源并反代 `/api`）。中间件可复用既有实例，也可由 `docker-compose.yml` 的 `infra` profile 本地拉起。

### 2.1 代码地图

```
backend/
├── cmd/server/main.go        装配与启动（505 行）
├── configs/config.yaml       配置模板，凭据留空
└── internal/
    ├── api/        30 个文件：HTTP 处理器 + router.go 路由注册
    ├── service/    60 个文件：业务规则、事务边界、上下文装配
    ├── repo/       33 个文件：SQL 与中间件访问唯一出口（含 tx.go）
    ├── domain/     27 个文件：DO / REQ / RESP / DTO / VO 与枚举
    ├── ai/         20 个文件：网关、提示词装配、内置资产、实体抽取、check 子包
    ├── infra/      6 个文件：配置与五个中间件连接
    └── pkg/        13 个文件：ULID、包络、错误、JWT、中间件、密钥封存
```

## 3. 技术选型与理由

| 层 | 选型 | 理由 | 代价 |
| --- | --- | --- | --- |
| 语言 | Go 1.24，`CGO_ENABLED=0` + `-tags "netgo osusergo"` | 单二进制部署，容器内只需 CA 证书；静态构建在 CI 与镜像中一致 | 不能用依赖 cgo 的库（如部分本地向量库） |
| Web | Gin 1.11 | 中间件链与分组路由足够表达「鉴权 → 幂等 → 审计 → 权限」的分层收口 | 无内置参数强校验，靠 binding tag |
| ORM | GORM 1.31 + pgx | 启动期 `AutoMigrate` 承担建表；自定义 `ULIDNamingStrategy` 把 `_ul_id` 归一为 `_ulid` | 无数据库外键，引用完整性由 service 保证 |
| 配置 | Viper 1.21，前缀 `NW`，`.` → `_` | YAML 模板 + 环境变量覆盖，容器与本地同一份代码 | 需显式 `BindEnv` 全键，否则嵌套键读不到 |
| 日志 | Zap 1.28（生产配置） | 结构化 JSON，单出口 `pkg.SLogger()` | 无采样与轮转，交给容器日志 |
| AI 编排 | eino 0.9.23 + eino-ext（openai / claude 组件） | 一套 `schema.Message` 同时驱动双协议与工具调用 | 组件版本需与 eino 对齐 |
| 关系库 | PostgreSQL 16 | 事务、JSON 列、丰富索引；pgvector 镜像仅为镜像来源，不存向量 | — |
| 全文 | Manticore HTTP SQL API | CJK ngram 召回质量好，HTTP 接口免客户端依赖，表可 `DROP` 重建 | 无事务，写入需与 PG 对账 |
| 缓存 | Redis | 只承担登出令牌黑名单与幂等键，故障时降级 | 无缓存层，热数据直接查库 |
| 队列 | RabbitMQ | 文档索引异步化，失败可重投 | 消费者单进程，水平扩展需额外协调 |
| 对象存储 | MinIO（S3 协议） | 文档原文与切片分离，索引重建不必重新上传 | 需保证桶存在（`infra.NewMinIO` 自动建桶） |
| 前端 | Vue 3.5 + Vite 8.2 + TS | 组合式 API + 快速构建；pnpm workspace 抽出 4 个内部包 | 需 `vue-tsc` 类型检查把关节奏 |
| UI | Element Plus 2.14 | 组件完备，品牌令牌与按钮五态覆盖其变量 | 深度定制需读其 CSS 变量命名 |
| 编辑器 | CodeMirror 6 | 体积小、按需装配，Markdown 语法与行号可控 | 无富文本能力，靠 Markdown 约定 |
| 可视化 | ECharts 6 + AntV X6 2.18 | 趋势图与关系图各用其长 | 两个大包，需分包懒加载 |

## 4. 后端分层

依赖方向严格单向：`api → service → repo → domain`。`ai`、`infra`、`pkg` 是叶子能力层，只能被上层依赖。

| 层 | 职责 | 禁止事项 |
| --- | --- | --- |
| `api` | 绑定与校验请求、调用 service、用 `pkg.Ok` / `pkg.FailErr` 输出包络、SSE 写出（`sseChatWriter`） | 写业务判断、拼 SQL、直接改状态 |
| `service` | 业务规则、归属校验、事务边界（`repo.WithTx`）、上下文装配、审计子 span 记录 | 写 HTTP 状态码、写 SQL 字符串 |
| `repo` | 唯一 SQL 出口；中间件客户端（Redis / RabbitMQ / MinIO / Manticore）封装 | 含业务判断、返回 VO |
| `domain` | `XxxDO` / `XxxREQ` / `XxxRESP` / `XxxDTO` / `XxxVO` 与全部枚举常量 | 依赖上层包、发起 IO |
| `ai` | 模型网关（`Client`）、上下文优先级与收敛（`AssembleContext`）、提示词渲染（`RenderPrompt`）、内置资产（`prompt_assets.go`、`builtin_tools.go`、`check`） | 接触存储、读数据库、写 HTTP |
| `infra` | 配置加载与五个中间件连接构造、启动校验 | 含业务逻辑 |
| `pkg` | ULID、包络、`BizError`、JWT、中间件、AES-256-GCM 密钥封存、审计字段回调、文本与时间工具 | 依赖 `service` 或 `api` |

层间契约的三条硬约束：

1. 请求/响应结构只在 `domain` 定义，前后端契约单一事实源。
2. 业务码到 HTTP 状态的映射只在 `pkg.codeHTTPStatus`（`HTTPStatusForCode`）一处。
3. service 持有 `*gorm.DB` 只为事务入口，跨表写入必须走 `repo.WithTx`。

判定与装配规则下沉为纯函数，可脱离数据库单测：`buildContextBlocks`、`buildChatMessages`、`condenseHistory`、`AssembleContext`、`fuseSearchResults`、`check.Analyze`、`buildPermCatalog`、`parseReviewVerdict`、`normalizePublishText`、`readinessScoreOf`。

## 5. 请求生命周期

中间件顺序由 `api.NewRouter` 固定：

```
Recovery → RequestID → Logger → CORS → MethodWhitelist → [/health /ready]
/api/v1: Auth → Idempotency → Audit → RequirePerm（按分组挂载）
```

| 中间件 | 关键行为 |
| --- | --- |
| `RecoveryMiddleware` | 捕获 panic，记录堆栈，输出 `ERR_INTERNAL` |
| `RequestIDMiddleware` | 透传或生成 `REQ_` 前缀 ULID，写响应头 `X-Request-ID`，并放进 request context 供后台链路复用 |
| `LoggerMiddleware` | 出口记录 method / path / status / latency_ms / request_id |
| CORS | 允许 GET / POST / OPTIONS，暴露 `X-Request-ID` 与 `Idempotent-Replay`，预检不进业务 |
| `MethodWhitelistMiddleware` | 非 GET / POST 直接 `ERR_INVALID_PARAM` |
| `AuthMiddleware` | 解析 Bearer → 查 Redis 黑名单 → 校验用户状态与 `PwdEpoch` → 注入 `user_ulid` 与 `pkg.WithActor` |
| `IdempotencyMiddleware` | 仅 POST + 末段命中 `idempotentActionVerbs`（create/save/update/delete/…）+ 带 `Idempotency-Key` 时生效；同键同体重放首响应（`Idempotent-Replay: true`），同键异体拒绝，非 2xx 释放键 |
| `AuditMiddleware` | POST 且不在跳过名单时落 `http` span；请求体与响应体各采样 32KB，凭据字段脱敏 |
| `RequirePermMiddleware` | 校验权限码，失败 `ERR_FORBIDDEN`；无权限码的路由为「登录即可访问」，数据范围由归属校验收窄 |

白名单：免鉴权仅 `/api/v1/auth/login`；免审计为登录、登出与 `/api/v1/chat/send`（会话正文不入审计）；免幂等同为登录与登出。`/health` 与 `/ready` 挂在根引擎，不经鉴权、幂等与审计；`/ready` 探测 PostgreSQL，失败返回 `ERR_STORAGE`（HTTP 503）。

统一包络（`pkg.Ok` / `pkg.Fail`）：

```json
{ "resp_code": "SUCCESS", "resp_message": "ok", "trace_id": "REQ_01H…", "data": {} }
```

| 业务码 | HTTP | 语义 |
| --- | --- | --- |
| `SUCCESS` | 200 | 成功 |
| `ERR_INVALID_PARAM` | 400 | 参数校验失败 |
| `ERR_UNAUTHORIZED` | 401 | 未登录或登录失效 |
| `ERR_FORBIDDEN` | 403 | 无权限 |
| `ERR_NOT_FOUND` | 404 | 资源不存在 |
| `ERR_CONFLICT` | 409 | 资源冲突 |
| `ERR_BIZ_FAILED` | 400 | 通用业务失败 |
| `ERR_AI_PROVIDER` | 502 | 模型调用失败 |
| `ERR_STORAGE` | 503 | 存储 / 检索 / 队列异常 |
| `ERR_INTERNAL` | 500 | 服务内部错误 |

两个端点不走包络：`POST /api/v1/chat/send` 返回 `text/event-stream`（`data: {json}` 行 + `: ping` 心跳，响应头带 `X-Accel-Buffering: no`），`GET /api/v1/knowledge/content/{DocULID}` 返回文件字节流。

## 6. 启动装配顺序

`cmd/server/main.go` 的 `main()` 顺序不可交换：

1. `pkg.SetLogger(zap.NewProduction())`；`infra.LoadConfig("")` 读 `configs/config.yaml` 并施加 `NW_*` 覆盖，校验 `jwt.secret`、`postgres.host/dbname`（缺失即 `os.Exit(1)`）。
2. `signal.NotifyContext`（SIGINT / SIGTERM）。
3. `infra.NewPostgres` → `pkg.RegisterActorCallbacks`（审计字段回调）。
4. `dedupeModelEcosystem(ctx, db, "迁移前")` → `db.AutoMigrate(31 张表)` → 模型生态 5 张表单独迁移（唯一索引冲突时去重后重试一次）→ `dedupeModelEcosystem(…, "迁移后")`。
5. 自愈清理：删 `audit_logs` 表、删会话列 `summary_text` / `compact_at`、删下线表（`skills` / `skill_references` / `prompt_profiles` / `slash_commands`）与下线列（`chat_messages.skill_code` 等）。
6. `infra.NewRedis`（未配置即退出；Ping 失败告警降级）→ `NewRabbitMQ` → `NewMinIO`（自动建桶）→ `NewManticore`（Ping 失败告警降级）。
7. `pkg.NewJWTSigner(cfg.JWT.Secret, cfg.JWTExpireTTL())`，构造 27 个仓储与 28 个服务 / worker 实例（含 `ai.NewClient` 与 `SetUsageRecorder`）。
8. 出厂供应商播种：配置了 `NW_AI_BASE_URL` 与 `NW_AI_CHAT_MODEL` 且按名称或 BaseURL 查不到时，建供应商 + 默认模型并授权内置角色（`SeedDefault`），随后 `MigrateLegacyModels`。
9. 内置资产播种，顺序固定：`toolService.SeedDefaults` → `promptService.SeedDefaults` → `workflowService.SeedDefaults` → `settingService.SeedDefaults` → `menuService.SeedDefaults` → `roleService.SeedDefaults`（依赖菜单已登记权限码）→ `userAdminService.BootstrapAdmin("admin", …, cfg.App.AdminPassword)`。失败一律 `os.Exit(1)`。
10. 后台任务：`auditService.EnsureSchema` + `go RunRetentionJob`（启动先清一次，之后每日配置时刻）、`go workflowService.RecoverInterrupted`、`go knowledgeWorker.Run`。
11. 构造三个中间件（`pkg.AuthMiddleware` / `pkg.AuditMiddleware` / `pkg.IdempotencyMiddleware`）、`SystemStatusService`（五个依赖探针闭包 + 模型能力探测）、`BootstrapService`，注入 `api.RouterDeps`。
12. `http.Server`（`WriteTimeout=0` 支持 SSE）监听 `cfg.ServerAddr()`；收到信号后 5 秒内关 HTTP、等 worker、关连接池。

播种幂等：按业务编码查缺补插，已存在内容按内容指纹升级（提示词与工具带 `customized_flag`，作者改过即不再覆盖）。模型生态去重是 `service.DedupeModelCatalogs`，失败只告警。

## 7. 核心链路

### 7.1 AI 对话

```mermaid
sequenceDiagram
  participant FE as 前端 AiPanel
  participant API as chat_api.Send
  participant SVC as ChatService.Send
  participant CTX as chat_loader+chat_context
  participant KB as KnowledgeService.Search
  participant AI as ai.Client.StreamWithTools
  FE->>API: POST /chat/send
  API->>SVC: Send(ctx, userULID, req, writer)
  SVC->>SVC: resolvePrompt（prompt_code 或首 token /code）
  SVC->>SVC: resolveSession + condenseHistory（历史全量，仅收敛单条超长）
  SVC->>CTX: loadContextInput（@引用校验 + 全量角色 / 设定）
  CTX->>KB: Search(hybrid) 召回切片
  SVC->>SVC: buildContextBlocks → AssembleContext（按优先级）
  SVC->>SVC: 落库用户消息；buildChatMessages（系统 ×3 + 历史原生角色 + 用户）
  SVC->>AI: 流式生成（带工具声明）
  AI-->>SVC: thinking / chunk / tool_calls
  SVC->>SVC: executeToolCalls → tool 消息回填（≤4 轮）
  SVC-->>API: SSE chunk（seq 递增，15s 心跳）
  SVC->>SVC: WithTx 落库 assistant 消息 + AI 字数
  SVC-->>API: SSE done（引用依据 + 工具编码 + 完整思考）
```

要点：上下文块优先级为当前章 100 / 显式引用 90 / 召回 70 / 章节梗概 60 / 全量角色设定 50，单块超长保留首尾（显式引用 20000 rune、其余 6000），不按总预算丢弃。提示词、上下文与任务指令都以系统级消息下发，用户输入始终是用户级消息；历史以原生 role 追加，两处不重复注入。模型不可用时在流开始前返回 JSON 包络（`ERR_AI_PROVIDER` / `ERR_FORBIDDEN`），流开始后只能经 SSE `error` 事件告知。客户端断开则 `completed=false`，不落 assistant 消息但保留用户消息。

### 7.2 自动化工作流

```mermaid
flowchart LR
  QS[QuickStart / CreateRun] --> RUN[(workflow_runs queued)]
  RUN --> EX[workflowRunner.start goroutine]
  EX --> CH[executeRun 逐章]
  CH --> D[draft 写候选正文]
  D --> K[check 量化体检]
  K -->|分数 < gate_score| R[revise 按问题修订]
  K -->|达标| R2[revise 跳过]
  R --> V[review AI 复审严格 JSON]
  R2 --> V
  V --> G{人工审核门禁}
  G -->|Approve| AP[apply 写回 + 快照]
  G -->|Reject 带意见| D
  AP --> S[summary 写章节摘要]
  S --> NX{还有章节}
  NX -->|是| CH
  NX -->|否| DONE[succeeded]
```

执行约束：`workflowRunner` 用 `activeSet` 保证同一运行不并发；总超时 = 60 分钟 + 20 分钟 × 章节数，单 AI 步骤 10 分钟；步骤边界检查 `PauseRequestedFlag` / `CancelRequestedFlag`；`current_index` 与 `current_step_index` 落库，审核通过后从门禁下一步继续。候选正文存 `workflow_runs.candidate_text`，`applyCandidate` 写回前先 `CreateSnapshot` 留档（`ChangeNote="工作流定稿前留档"`）并按差值维护项目字数。`RecoverInterrupted` 把 `running` 退回 `queued` 并重新调度，避免停机后永久卡住。步骤是后台链路、不经 HTTP 中间件，因此 `SetAuditRecorder` 显式注入审计写入器。

### 7.3 知识库索引与检索

写入链路：`KnowledgeService.Upload` 校验扩展名（txt / md / docx / pdf）与大小上限 → `ObjectRepo.PutObject` 存原文 → 建 `knowledge_documents` 行（`doc_status_code=pending`）→ `enqueueIndexJob` 投 RabbitMQ 与 `jobs` 行（投递失败置 `failed`）。`KnowledgeWorker.handleIndexJob` 取任务，`indexDocument` 依次：读原文 → `extractDocumentText` 提取文本 → `chunkText` 按 `chunk_size` / `chunk_overlap` 切片 → 按 `content_hash` 复用既有切片 ID → `repo.WithTx` 内删旧切片并批量插入 → `syncManticoreChunks` 全量覆盖全文（失败只告警，keyword 通道降级）→ 置 `indexed` 并写 `chunk_count` / `total_token_count`。失败按 `maxIndexRetryCount=3` 重试并置 `failed`，完成或失败都发站内通知。

读取链路（`SearchWithTrace`）：

1. `extractQueryTerms`：CJK 连续串切 2-gram，拉丁按字母数字切词去重。
2. 两个词法通道：`searchKeywordChannel(…, "term")` 用 `term1 | term2`，`"phrase"` 用整串，均对 `@chunk_text` 做 MATCH 并限定 `project_ulid`。
3. `fuseSearchResults` 以 RRF 融合，`score = Σ 1/(60 + rank)`，取 `topK+8` 进入重排。
4. `maybeRerank`：取 `DefaultChatSpec`，8 秒超时让对话模型输出 ID 序列（`ai.ParseRerankIDs` 只接受候选集内 ID），失败则按检索得分排序并把原因写进 `trace.rerank_note`。
5. 返回 `ResultList` 与 `Trace`（`query_terms` / `query_expr` / `candidate_count` / `selected_ids` / `rerank_note`）。`topK` 由 `resolveRAGTopK` 解析：应用配置 `rag_top_k` 有效则用它，否则回落 `app.rag_top_k`（默认 6）。

索引可重建：`ensureManticoreSchema` 建表并校验 `ngram_len`，表结构退化时 `DROP` 重建后由 `rebuildManticoreIndex` 从 PG 切片回灌；`knowledge_reconcile.go` 在 worker 启动时对账孤儿切片与孤儿对象。

## 8. 前端架构

```
frontend/src/
├── main.ts        装配顺序：setupStore → setupPermission → setupI18n → setupGlobCom → ElementPlus → setupRouter → mount
├── permission.ts  唯一全局守卫：登录态、动态路由注册、项目作用域补全、meta.permCode 兜底
├── router/        常量路由（登录 / 重定向 / 404 / 业务壳），业务页由导航树动态 addRoute
├── store/         user / permission / project / app / locale / tagsView / notification
├── api/           23 个文件（19 个业务模块 + contracts.ts 契约类型 + http.ts 薄封装 + login/ 目录 2 个）
├── request/       请求实例：注入令牌、解包包络、401 清会话
├── composables/   usePageQuery（分页列表状态）、useSSE（parseSseBuffer / streamSsePost）、useRowAction
├── layout/        Layout.vue 四种布局 + 顶栏、导航、项目切换、通知铃铛
├── components/    全局组件（Breadcrumb / TagsView / Echart / ConfigGlobal 等）
└── views/         85 个 .vue：写作台、工作流、创作规划、连续性、素材库、管理端、系统设置…
frontend/packages/  @novelworkbench/{components,hooks,request,styles}
```

数据流：`GET /menu/nav` 一次返回 `menu_tree_list` 与 `perm_code_list`，`userStore.loadNav` 缓存两者，`permissionStore.generateRoutes` 调 `buildRoutes` 生成路由记录，`permission.ts` 逐个 `router.addRoute('Root', …)`；`hasPerm` 支持 `*` 通配。因此新增页面只需后端登记菜单 + 前端存在对应组件文件，改菜单不用前端发版。项目作用域页面路由带 `:project_ulid`，守卫在导航时用 `projectStore` 的当前项目替换，直接输 URL 也能补齐。

流式：`/chat/send` 用 `fetch` + `ReadableStream`（axios 不支持流式），`parseSseBuffer` 只消费完整行、把半行留在 `restText`，`applyStreamEvent` 归并 `thinking` / `chunk` / `done` / `error`，思考在正文出现后自动收起。

## 9. 部署架构

| 形态 | 组成 | 入口 |
| --- | --- | --- |
| 本地全栈 | `docker compose --profile infra`：backend、frontend + postgres、redis、rabbitmq、minio、manticore | `http://<host>:14399`（nginx） |
| 仅应用 | `docker compose up -d`：backend + frontend，中间件指向 `.env` 中的既有实例 | 同上 |
| 云主机 | `deploy/podman/deploy.sh`：组装预构建二进制与 `dist` → `podman build` → `podman-compose up -d --force-recreate` → `/health` `/ready` `/healthz` 三重自检 | 同上 |

镜像：`backend/Dockerfile` 多阶段，构建阶段 `GOTOOLCHAIN=local`、`CGO_ENABLED=0`、`-tags "netgo osusergo" -ldflags="-s -w"`，运行阶段 alpine + CA 证书 + 非 root 用户 10001；`frontend/Dockerfile` 用 corepack 固定 pnpm 10.34.9 构建，nginx 1.27-alpine 托管。`frontend/nginx.conf.template` 关键点：`resolver` 按请求重解析上游（容器重建不残留旧 IP）、`client_max_body_size` 与 `NW_APP_UPLOAD_MAX_MB` 对齐、`/api/` 关闭 `proxy_buffering` 且 `proxy_read_timeout 3600s`、`index.html` 强制回源校验。

CI（`.github/workflows/ci.yml`）：后端 `go vet ./...` → `CGO_ENABLED=0 go build -tags "netgo osusergo" ./...` → `go test -count=1 -shuffle=on ./...`；前端 `pnpm install --frozen-lockfile` → `pnpm test` → `pnpm build`（含 `vue-tsc --noEmit`）；两个镜像构建通过后 job 才绿。`release.yml` 在 `v*` tag 上推 GHCR 的 `backend` / `frontend` 镜像（`:tag` 与 `:latest`）。

## 10. 设计取舍

| 选择 | 代价 | 为什么值 |
| --- | --- | --- |
| 全部生成走单链路 `/chat/send` + 提示词编码 | 一键生成需前端两步（发问 + 插入正文） | 上下文装配、容错、用量与审计只有一处实现，行为可预测 |
| 不接入向量模型 | 同义改写召回弱于语义检索 | 部署轻、成本可控、召回依据可展示；用 2-gram 查询扩展 + 对话模型重排补偿 |
| 切片索引放 Manticore、切片正文以 PG 为准 | 需要异步任务、状态机与对账 | 检索表可整体 `DROP` 重建而不丢数据；写入失败只降级 keyword 通道 |
| 审计同步写入 Manticore | 高写入量时表是热点；Manticore 无事务 | 一次请求一行、调用瀑布可还原；当前规模下延迟可接受，失败只告警 |
| 权限逐请求查库（`RoleService.HasPerm`） | 每个受管接口多一跳 | 改角色立即生效，不需要缓存失效逻辑；管理接口流量极低 |
| 菜单即权限登记（`menus.perm_code`） | 菜单表承担导航与权限两重语义 | 新增权限零代码改动，角色页自动可见，避免权限码表与角色-菜单表 |
| 无数据库外键、硬删除 | 引用完整性只能由 service 保证 | 迁移与批量写入不受约束拖累，唯一索引不被软删除占位 |
| 历史全量注入，只收敛单条超长 | 上下文变长、token 消耗上升 | 作者要的是完整脉络；截断整段对话会丢失关键约束 |
| 候选正文与章节正文分离 | 多一张运行表字段、多一次写回 | 审核前不污染权威正文，退回可无限重跑，写回前自动留快照 |
| 就绪度只提示不拦截 | 作者可能带着缺口开跑 | 素材缺口是创作判断而非系统错误，硬拦会把主路径变成配置作业 |
| 前端静态路由 + 后端菜单 | 新增页面必须同时改前端组件 | 改菜单、调顺序、改权限码都不用发版 |
| 幂等键按「用户 + 路径 + 键」缓存首响应 24 小时 | 需 Redis，键值占空间 | 弱网重发与重复点击不会产生两章正文；同键异体明确拒绝而非猜测 |

## 11. 质量约束

- 源文件 ≤500 行：后端最长 `service/workflow_steps.go` 495 行，前端最长 474 行；超限按同域拆分（写作台拆成 `Workspace/` 下 17 个文件）。
- 导出符号必须有注释；文件头一句话说明职责（如 `// 本文件实现…`）。
- 命名：主键 `xxx_ulid`，编码 `xxx_code`，名称 `xxx_name`，布尔 `xxx_flag`，时间 `xxx_at`；JSON 与列名一致。
- ID：`pkg.NewULID(domain.IDPrefixXxx)`，格式 `PREFIX_26位ULID` 大写，前缀必须来自 `domain` 常量。
- 时间出参一律 RFC3339 字符串（`pkg.FormatTime`，零值空串）；不用毫秒整数。
- 业务码是字符串常量，HTTP 状态码只在 `pkg` 映射；service 不写状态码。
- 业务规则优先纯函数，测试直接驱动，不引入数据库与 mock 框架。
- 错误用 `pkg.NewBizError` / `pkg.WrapBizError`，`pkg.AsBizError` 把非业务错误归为 `ERR_INTERNAL`。
- 不引入 cgo、不引入向量模型、不为几行不可复用代码抽函数。
- 文档只描述当前设计与实现。
