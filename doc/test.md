# 测试

测试只保留**长链路**用例：一条用例走完一条真实业务链路，用「环节N」分隔环节，失败时能直接指出断在哪一环。后端 11 个文件 15 条用例，前端 1 个文件 3 条用例。

## 1. 策略

判据是「配错才在生产暴露」。鉴权绕过、密钥解不开、上下文装配偏移、检索召回失真、导航路由拼错、模型输出污染正文——这些静默出错、影响面大且日志里看不出来的问题值得一条用例；CRUD 字段透传、常量查表、JSON 回显、组件渲染、样式存在性由类型检查、编译与集成验证兜住。

| 层 | 测什么 | 不测什么 |
| --- | --- | --- |
| Go 用例 | 跨环节因果：请求管线与幂等、密钥封存、审计表结构与筛选、链路摘要与用量记账、权限变更与导航装配、对话装配与历史注入、检索融合与索引迁移、提示词资产与身份兜底、模型网关与用量上报、体检门禁、工作流模板/参数/就绪度/上下文/门禁收口、模型目录去重、发布导出 | CRUD 透传、JSON 回显、查表、SQL 细节 |
| 前端用例 | 路由装配、SSE 报文解析与事件归并、斜杠命令注册表 | 组件渲染、样式、路由跳转 |
| 类型检查与构建 | TypeScript 类型、生产构建 | — |
| 集成验证 | 需要中间件与模型网关的完整业务链路 | 逐控件机械点击 |

原则：

- **一条用例一条链路**：同域环节串在同一个 `Test*` 内，按「环节N」推进。
- **能力归属决定文件**：同一能力的断言放在同一文件，改一处逻辑只开一个文件就能确认没坏。
- **断言跨环节因果**，不重复断言代码自身保证的约束。例：断言「项目提示词覆盖全局后全局提示词被标记为已覆盖」，而不是逐字段核对枚举表。
- **静态数据不单开用例**：内置资产数量、编码唯一性用一次遍历顺带校验。
- **不测确定性与接线**：纯函数同输入同输出、字段是否透传、路由是否注册由语言、类型检查与集成验证兜住。
- 外部 HTTP 依赖用 `httptest.NewServer`（`pkg/security_chain_test.go`、`service/knowledge_chain_test.go`），数据库用 gorm `DryRun` 捕获 SQL（`service/access_chain_test.go`、`service/ai_chain_test.go`、`service/workflow_chain_test.go`），都不连真实服务；不使用 `time.Sleep`，顺序由确定的输入顺序表达。

## 2. 后端用例清单

| 文件 | 用例 | 守什么 |
| --- | --- | --- |
| `internal/pkg/security_chain_test.go` | `TestRequestPipelineChain` | 守请求管线的顺序与拒绝语义：请求 ID 透传 → 鉴权注入用户 → 权限判定 → 审计同时落请求体与响应体 → 响应包络；无令牌/已吊销/账号停用回 401、权限不足回 403；幂等键同键同体重放首响应、同键异体拒绝、5xx 不缓存可重试、未带键不受影响 |
| `internal/pkg/security_chain_test.go` | `TestSecretSealChain` | 守封存材料边界：封存→解封还原、同明文两次密文不同（nonce 随机）、篡改与材料变更一律解不开且不 panic、材料为空报错——供应商 API Key 的保密性只靠这一条 |
| `internal/repo/audit_chain_test.go` | `TestAuditQueryChain` | 守审计表结构与查询同源：DDL/补列全部反引号转义（`model_name` 是保留字）、INSERT 列清单与 `auditColumnSpecList` 不漂移、SELECT 是子集且排除大字段、text 列集合与类型一致、派生标记列必须是 int、退化判定只认过滤核心列、多条件只允许一次 `MATCH`、空条件回落恒真 |
| `internal/ai/chain_test.go` | `TestBuiltinAssetChain` | 守内置提示词与开书解析：流程/任务编码顺序、数量、唯一性与归属可反查，下线集合与现行清单同源；每份任务块必须含 `【输入】` 与 `【输出格式】` 段落、占位符全部已登记；`BaseSystemPrompt` 非空且含「不写定性/对称排比/万能词/章末/能力边界」五条规则，无身份提示词时 `ComposeSystemPrompt` 回退到它；开书方案能从代码围栏与前后缀文字中取出完整结构，缺字段一律报错 |
| `internal/ai/chain_test.go` | `TestModelGatewayChain` | 守网关复用与记账：实例缓存键随密钥/协议/地址/模型/参数/超时变化；流式客户端不设整体超时（否则长流被拦腰切断）；流式成功只记一条用量、取流阶段不记；流式失败记失败且用量未知；非流式成功一条；分片用量取最大值汇总 |
| `internal/ai/check/check_chain_test.go` | `TestChapterGateChain` | 守体检结论的因果：空正文直接 `block`、零容忍词计数与分级、缺钩子 `warn`、综合分扣分、干净正文不误判——结论错了会放行污染稿或拦下干净稿 |
| `internal/service/access_chain_test.go` | `TestAccessControlChain` | 守权限与导航同源：权限码去重保序/空白剔除/非管理员禁用 `*`/未登记报错；内置角色脏权限修复与下线权限剔除；菜单种子组件路径必须在前端存在且编码与路由唯一；可见性过滤与菜单树装配；权限目录去重；用户列表带角色编码走关联查询、未知编码返回空页、不带编码不 JOIN（否则多角色用户重复出行） |
| `internal/service/ai_chain_test.go` | `TestChatAssemblyChain` | 守一次对话从解析到归档：斜杠命令解析 → 提示词作用域覆盖与停用回退 → 占位符校验 → 上下文块优先级与私人笔记排除 → 装配不丢块 → 消息序列（身份/上下文/提示词为系统级，历史按原生角色）→ `@` 素材来源 → 工具声明与参数解码 → 流式工具调用归并 → 事件契约与 seq → 历史全量注入与单条超长首尾收敛 → 归档逐条编号 |
| `internal/service/ai_chain_test.go` | `TestPromptAssetChain` | 守提示词播种与身份兜底：现行 8 条一律保留；旧身份提示词即使与任务同名（种类不同）也清理；清单外旧编码同样清理；库内无、查询失败、正文空白三种情况都回退 `BaseSystemPrompt`，且经真实服务入口验证 |
| `internal/service/knowledge_chain_test.go` | `TestKnowledgeRetrievalChain` | 守检索链路：切片重叠窗口与非法 overlap 收敛 → 查询词抽取（CJK 2-gram、拉丁去重去标点）→ RRF 双通道融合与 TopK → 重排解析 fail-open → 中文 ngram 索引结构迁移（识别旧表、重建、回灌只执行一次，新结构不重建） |
| `internal/service/model_catalog_chain_test.go` | `TestModelCatalogDedupeChain` | 守「删哪一行」：分组键与唯一索引维度一致；保留行优先级（被引用 > 手工创建 > 更新更晚 > ULID 升序）；授权迁移只补缺键；默认标记收敛；供应商合并优先级；跨供应商同名模型并入同一组、空名供应商同样合并——唯一索引建不起来的直接回归 |
| `internal/service/observability_chain_test.go` | `TestObservabilityChain` | 守排障方向：链路级别取最严重 span、根 span 提供根动作、耗时取根耗时与首末跨度较大者、最慢一步可定位、无根 span 按区间兜底；步骤级别映射（`skipped` 不算异常）；用量缓冲三种口径同一累加器、token 只累加真实值、平均延迟按每日调用数加权 |
| `internal/service/publish_chain_test.go` | `TestPublishExportChain` | 守导出物整体可发：番茄分类 23 个（男频 14 + 女频 9）编码唯一频道合法；章节标题剥旧编号按「第N章」重编；正文去 Markdown 痕迹；全本拼装（要素头在前、逐章按序）；发布体检分级（空书 error、空白章 error、短章/重名/缺简介/缺分类 warn、草稿 info）且每条带可执行建议 |
| `internal/service/workflow_chain_test.go` | `TestWorkflowRunChain` | 守「点一下就能跑」：模板编码唯一、出稿排在入库之前、AI 步骤必须引用提示词、步骤 JSON 往返不丢字段；参数默认值补齐到可跑、越界拒绝、显式关闭审核不被默认值覆盖；活跃运行判定；章节游标越界安全；模板用途决定目标章节范围；就绪度评分口径、数量类补齐建议与文本类不阻塞、提示词缺口点名具体编码 |
| `internal/service/workflow_chain_test.go` | `TestWorkflowContextChain` | 守上下文与门禁收口：总量收敛（未超原样、等于上限不省略、超出保留首尾并标注且总长不失控）；前情摘要挑选（紧邻本章之前优先、按章序距离排、重做旧章不插队、章序未知按输入顺序）；起草类提示词不得要求输出过程文字；门禁步骤命中就原地更新、缺失才插入，定位条件同时锁类型与状态 |

## 3. 切分依据

- **请求管线与密钥封存同文件、分两条用例**：两者都属安全边界，改中间件顺序或密钥算法只开一个文件；拆成两条是因为数据无耦合、失败原因完全不同（鉴权串错 vs 密文解不开）。
- **审计结构、筛选条件与链路摘要、用量记账分两个文件**：前者是 Manticore 表的列定义与查询生成（同一份列清单既是 DDL 也是 WHERE 的输入），后者是「出问题能定位到哪一步」的读侧计算。摘要算错会把排障引向错误方向，用量记成两条会让统计出现伪数据。
- **对话装配与提示词资产同文件**：装配链的输入就是提示词资产（作用域、覆盖、编码），拆开跑会失去「库里取到哪条提示词 → 它如何进入消息序列」这一因果。提示词文本错一个字，正文就被污染或工作流解析不出结论。
- **检索与索引迁移合并**：两者串在同一次启动与同一次检索上，一条用例覆盖「建表结构正确 → 切分正确 → 召回正确」；迁移断言放链路末尾，失败时能区分是迁移还是检索。
- **工作流两条用例同文件**：模板/参数/就绪度决定「能不能开跑」，上下文收敛与门禁收口决定「跑起来会不会覆盖作者正文、会不会留僵尸步骤」。同属一条业务链，改引擎时只开一个文件。
- **模型目录去重单文件**：保留行优先级、授权迁移、默认收敛、跨供应商同名合并在一次合并事务里逐层依赖，拆开就失去「迁移后默认只剩一个」的端到端因果。
- **发布导出单文件**：分类表是体检判定的输入，格式规整是全本拼装的输入，三段串起来才验证得了「导出物整体可发」。
- **体检门禁单文件**：`Analyze` 是纯函数，断言的是「问题分级 → 综合分 → 结论」这一读者直接看到的因果，不是同输入同输出。
- **`DryRun` 只捕获语句**：仓库层没有 sqlmock，`DryRun` 不建立连接，因此「不引入数据库」的约束仍成立——引入的是语句捕获，不是数据库。

## 4. 前端用例

`frontend/src/appChain.test.ts`，`describe('前端装配链路')` 下 3 条 `it`：

| 用例 | 守什么 |
| --- | --- |
| `路由装配：路径拼接不产生结尾斜杠，路由名唯一，项目占位可替换` | `pathResolve` 合并不产生尾斜杠（strict 路由下尾斜杠会让整片菜单落到 404）、绝对路径与外部链接原样返回；`routeNameOf` 把 `admin_login_log` 转 `AdminLoginLog`、`group-project` 转 `GroupProject`；`substituteProject` 把 `:project_ulid` 换成当前项目，无项目时保留占位符 |
| `流式输出：报文跨 chunk 拆分正确，事件归并后思考与正文互不污染` | `parseSseBuffer` 处理跨 chunk 断行、半行补全、多事件粘包、CRLF、非法 JSON 跳过、`: ping` 注释忽略、尾部半行留存；`applyStreamEvent` 的 `thinking`/`chunk` 分别累加、`done` 全量覆盖并补召回依据与工具、`done` 未带思考时保留本地累加、`error` 文案回退、未知事件返回 `false` 且不改写消息 |
| `斜杠命令：首 token 解析与正文剥离，注册表编码唯一且不与内置提示词撞车` | `parseLeadingSlashToken` 只认开头 `/` + 合法编码 + 空白分隔，`续写 /continue`、`/ 正文`、`/po!lish`、空串、超长编码一律 null；`COMPOSER_ACTION_LIST` 编码唯一、`matchActionByCode` 可反查、`filterActions` 命中编码与名称；动作编码不与内置提示词（`continue`/`polish`/`deai`/`review`/`hitscan`/`summary`）撞车 |

三段合在一个文件：它们是「作者操作 → 页面响应」同一条链的前后端两半，拆开就失去「命令解析口径与后端一致」这一交叉验证。`vitest.config.ts` 用 `environment: 'node'`、`include: ['src/**/*.test.ts']`、复用 `@` 别名，只跑纯逻辑不渲染组件。

## 5. 集成验证清单

需要真实中间件与模型网关的链路无法在用例中覆盖，部署后按下表验证（均在 `/api/v1` 下）：

| 场景 | 验证方式 |
| --- | --- |
| 启动与播种 | 启动日志显示迁移完成、播种 3 个内置模板 / 8 条任务提示词 / 6 个内置工具 / 29 条内置菜单（含 3 个分组与 1 个动作节点）；`/health` 与 `/ready` 返回 200 |
| 登录与导航 | `POST /auth/login` 取令牌 → `GET /menu/nav` 返回按权限过滤的导航树与 `perm_code_list` |
| 业务接口 | 按模块调用列表/详情/写入，确认 `resp_code=SUCCESS` 且字段符合契约 |
| AI 流式 | `POST /chat/send` 观察 `thinking` → `chunk` → `done` 事件序列与 `seq` 递增 |
| AI 开书 | `POST /project/bootstrap/plan` 返回卷章/角色/设定齐全的方案 → `POST /project/bootstrap/apply` 后 `GET /project/tree/:ProjectULID` 与 `POST /outline/list` 能查到对应节点 |
| 检索 | `POST /knowledge/upload` → 任务中心状态转 `indexed` → `POST /knowledge/search` 返回命中片段与追踪信息 |
| 历史全量注入 | 长会话中追问「最开始聊的是什么」，回答应覆盖会话最早内容（滑窗实现会答不出） |
| 审计闭环 | 任意写接口后 `POST /admin/audit/trace/list` 能查到该链路（`span_count`/`total_latency_ms`/`slowest_span_ms` 有值）；`POST /admin/audit/list` 查到逐 span；`GET /admin/audit/detail/:AuditULID` 返回脱敏请求体与响应体；`GET /admin/audit/trace/:TraceID` 返回同一链路全部记录；`POST /admin/audit/stats` 区间统计与列表条数口径一致 |
| 审计留存 | `GET /admin/audit/retention` 返回留存天数、审计与登录日志条数、`next_purge_at`；`POST /admin/audit/purge` 后 `total_count` 与 `login_log_total_count` 同时下降 |
| 工作流链路追踪 | 一次运行在审计链路里能看到创建（http）→ 步骤（workflow_step）→ 模型调用（ai_call）→ 审核决定（workflow/gate/*）→ 收尾（workflow/run/*），瀑布图能定位最慢一步 |
| 一键开跑 | `POST /workflow/run/quick_start` 只给 `project_ulid` 即可创建运行，参数等于项目 `auto_*` 默认值，素材缺口以 `ready_flag=false` + `hint_text` 返回而不阻塞 |
| 项目三态更新 | `POST /project/update` 只带 `auto_gate_score` 时 `style_text`/`synopsis_text`/`genre_code` 保持不变；显式传空串才清空 |
| 工作流全链路 | `POST /workflow/run/create`（`chapter_draft` + `new_chapter_count=1`）→ 轮询 `GET /workflow/run/detail/:RunULID` 到 `waiting_review` → `POST /workflow/run/approve` → 状态 `succeeded`，章节正文与字数已写入、摘要已生成 |
| 工作流退回 | 待审核时 `POST /workflow/run/reject` 带意见 → 回到 `queued` 并从本章第一步重跑，意见进入下一轮起草 |
| 工作流章节范围 | `chapter_deai` 且不指定章节 → 自动取已有正文的章节；项目无正文时报「本模板处理已有正文」而非空跑 |
| 角色权限闭环 | 编辑「普通用户」角色取消一项权限 → 保存 → 重开弹窗，勾选状态与列表权限数一致；连改两次仍可继续编辑 |
| 幂等键 | 同一 `Idempotency-Key` 连发两次 `POST /admin/role/save`：第二次带 `Idempotent-Replay: true`，`trace_id` 与首响应相同，库里只有一行 |
| 查询不被缓存 | 写完数据后带同一 `Idempotency-Key` 调两次 `POST /admin/role/list`，第二次必须读到新数据 |
| 删除幂等 | 同一角色删两次都返回 `SUCCESS`；越权删除他人资源仍返回 `ERR_FORBIDDEN` |
| 改密失效 | `POST /profile/password/change` 后旧令牌访问任意接口返回 401「密码已变更」，响应里的新令牌可正常访问 |
| 工具 | `GET /tool/list` 返回 6 个内置工具；`POST /tool/invoke`（`chapter_check`）对含零容忍词的正文返回 `verdict_code=block`；`POST /tool/save` 返回值含真实 `updated_at` |
| 发布导出 | `GET /publish/genre/list` 返回 23 个分类；`POST /publish/export` 的 `issue_list`/`chapter_list`/`full_text` 与写作台抽屉四页签一致 |
| 前端 | 浏览器逐页访问，检查渲染、空态、加载态与流式输出；写作台点「体检」应出现评分与问题清单 |

集成验证不在 CI 中自动执行（依赖外部中间件与模型网关），由部署阶段人工确认。

## 6. CI 门禁

| 流水线 / Job | 门禁 |
| --- | --- |
| `ci.yml` → `backend`（`working-directory: backend`） | `go vet ./...` → `CGO_ENABLED=0 go build -tags "netgo osusergo" ./...` → `CGO_ENABLED=0 go test -count=1 -shuffle=on ./...`；env `GOTOOLCHAIN=local`、`CGO_ENABLED=0`，`go-version: 1.24` |
| `ci.yml` → `frontend`（`working-directory: frontend`） | `pnpm install --frozen-lockfile` → `pnpm test` → `pnpm build`（含 `vue-tsc --noEmit --skipLibCheck`）；pnpm 10.34.9、node 22 |
| `ci.yml` → `docker`（`needs: [backend, frontend]`） | `docker build` 后端与前端镜像 |
| `release.yml` → `release`（推送 `v*` tag） | 构建并推送 backend / frontend 到 GHCR，各打 `${{ github.ref_name }}` 与 `latest` |

CI 全程不连接外部服务；`-shuffle=on` 保证用例之间没有隐式顺序依赖。

## 7. 运行命令

```bash
# 后端全量（CI 同款）
cd backend
CGO_ENABLED=0 go test -count=1 -shuffle=on ./...

# 单条链路
go test -run TestChatAssemblyChain ./internal/service/

# 单文件
go test ./internal/pkg/ -run 'TestRequestPipelineChain|TestSecretSealChain' -v

# 前端
cd frontend
pnpm install --frozen-lockfile
pnpm test            # vitest run
pnpm test -- --reporter=verbose
```
