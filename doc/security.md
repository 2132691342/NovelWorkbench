# 安全设计

安全边界由四道闸门构成：**令牌校验**（`pkg.AuthMiddleware`）→ **权限码判定**（`pkg.RequirePermMiddleware`）→ **归属校验**（service 层 `mustOwn*`）→ **审计留痕**（`pkg.AuditMiddleware` + 业务侧 span）。任何一道失效都不会被下一道自动补上，因此四道各自独立实现、独立测试。

账号只能由管理员创建，系统没有注册接口；密钥以 AES-256-GCM 封存后入库，出参只给掩码；写请求默认携带 `Idempotency-Key`。

## 1. 认证

### 1.1 JWT 细节

| 项 | 实现 | 位置 |
| --- | --- | --- |
| 算法 | `jwt.SigningMethodHS256`（对称密钥） | `pkg/jwt.go` `SignToken` |
| 声明 | `user_ulid`、`pwd_epoch`、`exp`、`iat`、`iss="NovelWorkbench"` | `TokenClaims` |
| 有效期 | `jwt.expire_hours`，默认 168（7 天），经 `Config.JWTExpireTTL()` 转 `time.Duration` | `infra/config.go` |
| 密钥来源 | `NW_JWT_SECRET`；`infra.Config.validate()` 中为空即返回 `jwt.secret is required`，`NewJWTSigner` 二次校验为空返回 error，`main.go` `os.Exit(1)` | `pkg/jwt.go`、`cmd/server/main.go` |
| 校验 | `ParseWithClaims`，`token.Valid` 为假统一返回 `ErrTokenInvalid` | `ParseClaims` |
| 传输 | `Authorization: Bearer <token>`；前端存 `localStorage`（记住我）或 `sessionStorage` | `frontend/src/utils/storage.ts` |

登录（`AuthService.Login`）的四条分支：

| 情况 | 响应 | 登录日志 |
| --- | --- | --- |
| 账号不存在 | `ERR_UNAUTHORIZED`「账号或密码错误」 | `failed`，原因「账号不存在」 |
| 密码错误 | 同上，文案与业务码完全一致 | `failed`，原因「密码错误」 |
| 账号禁用 | `ERR_FORBIDDEN`「账号已被禁用」 | `disabled` |
| 成功 | 令牌 + `expires_in_sec` + `user_vo`（含 `role_codes`） | `success` |

密码存储为 bcrypt `DefaultCost`；`UserDO.PasswordHash` 带 `json:"-"`，任何 VO 都不含该字段。强度规则唯一来源是 `service/password_rule.go` 的 `validatePasswordStrength`：`passwordMinLength = 8`、必须同时含字母与数字、不得全空白；只作用于「设置新密码」的三个入口（建号、管理员重置、本人改密），登录比对不经过它，因此历史短密码仍可登录。本人改密的 `OldPasswordText` 绑定 `min=6` 以兼容这些历史账号。

**防住什么**：口令不可逆存储，库被读也无法直接复用；账号不存在与密码错误同响应，阻止账号枚举。
**剩余风险**：无登录失败次数限制、无验证码、无 IP 封禁（全仓无 rate limiter），在线撞库只能靠登录日志事后发现；JWT 存 `localStorage`，一旦存在 XSS 即可窃取（见 §6）。

### 1.2 令牌吊销

`AuthService.Logout` 用 `jwt.Parser.ParseUnverified` 取 `exp` 与 `iat`（不验签，令牌已在上游验过），`ttl = exp - iat`，`ttl <= 0` 直接返回 `ERR_UNAUTHORIZED`，否则 `TokenStore.Revoke`。`repo.TokenRepo` 写 `nw:token:blacklist:<sha256hex(token)>`，值 `"1"`，TTL 等于签发时长；`IsRevoked` 用 `EXISTS` 判断。

`AuthMiddleware` 的判定顺序固定：`skipPaths` → 剥 `Bearer ` → `ParseClaims` → `IsRevoked` → 用户状态回查 → 密码版本比对 → 注入 `ContextKeyUserULID` 并 `WithActor`。

**防住什么**：登出后令牌在 Redis 保留期内不可再用；黑名单键取哈希，Redis 里不出现令牌原文。
**剩余风险**：`TokenRepo.IsRevoked` 在 Redis 异常时返回 `false`（按未吊销处理），此时只有用户状态回查与 `pwd_epoch` 兜底，登出不再即时生效；黑名单条目最多存活一个令牌周期（7 天），过期后旧令牌若仍在客户端也无法区分——真正约束来自 `exp`。

### 1.3 改密失效

`ChangePassword` 与管理员 `ResetPassword` 都写 `pwd_epoch = pwd_epoch + 1`。令牌携带签发时的 `pwd_epoch`，`AuthMiddleware` 在 `claims.PwdEpoch < pwdEpoch` 时返回 `ERR_UNAUTHORIZED`「密码已变更，请重新登录」。本人改密成功后立即用新版本重新签发令牌并返回，避免把自己踢下线。

**防住什么**：密码被改（本人或管理员）后，所有旧令牌在下一次请求即失效，无需枚举与逐个拉黑。
**剩余风险**：`pwd_epoch` 只有一列整数，无法表达「只失效某台设备」；同一用户在多处登录时，改密会让全部会话一起退出，这是有意为之的取舍。

### 1.4 写请求幂等

| 层 | 手段 | 实现 |
| --- | --- | --- |
| 前端 | 每个写 POST 生成 26 位 ULID 作为 `IdempotencyHeader`（`Idempotency-Key`） | `utils/idempotency.ts` `newActionId`、`request/index.ts` `withIdempotencyKey` |
| 前端 | 同 URL + 同 body 的在途请求复用同一 Promise | `inflightWrites`、`writeSignature` |
| 后端 | Redis `SET NX` 抢占，TTL 86400 秒；重放时回 `IdempotencyReplayHeader`（`Idempotent-Replay: true`） | `pkg.IdempotencyMiddleware`、`repo.IdempotencyRepo.Claim` |
| 后端 | 键 = `nw:idempotency:<sha256(user_ulid\0path\0key)>` | `idempotencyStorageKey` |
| 后端 | 同键不同体 → `ERR_INVALID_PARAM`；同键处理中 → `ERR_CONFLICT` + `Retry-After: 1` | `replayIdempotent` |
| 后端 | 只缓存 2xx；非 2xx `Release` 允许改正后重试 | 中间件状态码判断 |
| 后端 | 响应体上限 `idempotencyBodyLimitBytes = 1 << 20`，超限放弃缓存 | `idempotencyResponseWriter` |
| 后端 | 只对末段命中 `idempotentActionVerbs` 的路径生效 | `isIdempotentAction` |

`idempotentActionVerbs` 白名单：`create`、`save`、`update`、`delete`、`restore`、`upload`、`reindex`、`review`、`invoke`、`set_default`、`grant`、`test`、`read`、`read_all`、`apply`、`retry`、`change`、`reset_password`。`/list`、`/history`、`/detail` 这类查询 POST 不在其中——缓存它们的响应会让用户 24 小时内看不到自己刚写的数据。

**防住什么**：双击、弱网重发、客户端自动重试造成的重复写入与重复计费。
**剩余风险**：`IdempotencyStore` 为 `nil` 或 Redis 报错时中间件直接放行（`idempotency_claim_failed` 只 `Warn`），此时退化为「无幂等」；Redis 中记录为明文 JSON 响应体，含业务数据，Redis 若被读则等同读到这些响应。

## 2. 授权

### 2.1 权限码

权限码是字符串，`"*"` 表示全部权限，常量集中在 `domain/role.go`：

| 权限码 | 常量 | 收口范围 |
| --- | --- | --- |
| `*` | `PermAdminAll` | 仅内置 `admin` 角色 |
| `system:user:manage` | `PermUserManage` | `/admin/user/*` 五个接口 |
| `system:role:manage` | `PermRoleManage` | `/admin/role/*` |
| `system:menu:manage` | `PermMenuManage` | `/menu/list`、`/menu/detail`、`/menu/save`、`/menu/delete` |
| `system:perm:read` | `PermPermissionRead` | `/menu/permission/catalog` |
| `system:audit:read` | `PermAuditRead` | `/admin/audit/*` 八个接口 |
| `system:loginlog:read` | `PermLoginLogRead` | `/admin/login_log/list` |
| `system:job:manage` | `PermJobManage` | `/admin/job/*` |
| `system:model:manage` | `PermModelManage` | `/model/provider/*`、`/model/catalog/*` |
| `system:usage:read` | `PermUsageRead` | `/model/usage/overview` |
| `system:status:read` | `PermSystemRead` | `/system/status` |
| `system:setting:manage` | `PermSettingManage` | `/setting/update` |
| `prompt:manage` | `PermPromptManage` | `/prompt/save`、`/prompt/delete` |
| `tool:manage` | `PermToolManage` | `/tool/save`、`/tool/delete` |

判定链路：`router.go` 每个管理分组 `Use(pkg.RequirePermMiddleware(deps.PermChecker, <code>))` → `RequirePermMiddleware` 从上下文取 `user_ulid`（为空返回 `ERR_UNAUTHORIZED`）→ `PermChecker.HasPerm` → `RoleService.HasPerm` 查 `ListRolesByUserULID` 并在内存遍历 `perm_codes_json`，命中 `*` 或目标码放行 → 失败 `ERR_FORBIDDEN`，查库异常 `ERR_INTERNAL`。逐请求查库，不做缓存，角色改动下一次请求即生效。

权限码的唯一登记处是 `menus.perm_code`：`RoleService.normalizePermCodeList` 在保存角色时校验每个码都在 `knownPermCodes`（启用菜单上的非空 `perm_code`）里，否则 `ERR_INVALID_PARAM`「权限码未在权限目录登记」。

### 2.2 `*` 通配

- 只有 `role_code == admin` 的角色允许保存 `*`，其余角色提交 `*` 直接报错。
- 保存 `admin` 角色时权限码被强制改写为 `["*"]`，任何请求都无法把管理员的通配权限改没。
- `RoleService.SeedDefaults` 启动期修复：`admin` 固定 `["*"]`，其他内置角色剔除 `*` 与未登记码（普通角色带 `*` 会让权限面板锁死成只读）。
- `PrunePermCode` / `prunedPermCodeList` 拒绝剔除 `*`——它是「系统必须始终存在超级管理员」的不变量。
- `MenuService.filterVisibleMenus` 与前端 `useUserStore().hasPerm` 都把 `*` 视为全部权限。

**防住什么**：普通角色提权为管理员；管理员因误操作失去全部权限导致系统不可管理；菜单下线后角色里残留「勾着但目录里没有」的幽灵权限。
**剩余风险**：`*` 是二元全有全无，没有「只读管理员」这类中间态；`HasPerm` 只认精确码或 `*`，不支持 `system:*` 这类前缀通配，因此每加一个受控接口都必须新增一个权限码并登记菜单行。

### 2.3 归属校验

| 校验函数 | 覆盖对象 | 位置 |
| --- | --- | --- |
| `mustOwnProject` | 项目，及其下属卷、章节、角色卡、设定、大纲、连续性、知识库、对话、发布 | `service/project_service.go` |
| `mustOwnVolume` | 卷 | `service/volume_service.go` |
| `mustOwnChapter` | 章节与快照 | `service/chapter_service.go` |
| `mustOwnDoc` | 知识库文档（`project_ulid == "0"` 的全局文档跳过项目校验） | `service/knowledge_service.go` |
| `mustOwnSession` | 对话会话 | `service/chat_service.go` |
| `mustOwnRun` | 工作流运行 | `service/workflow_params.go` |
| `PromptService.mustProjectAccess` | 提示词（只校验项目存在，不校验创建者，供协作） | `service/prompt_service.go` |

统一返回语义：实体不存在 `ERR_NOT_FOUND`（404），存在但不属于当前用户 `ERR_FORBIDDEN`（403）。通知、登录日志、个人资料、未读数一律以 `user_ulid` 作为 WHERE 条件拼进查询，不接受前端传入他人 ID。模型生态另有独立判定：`isAdminUser` 用 `*` 权限码识别管理员，非管理员按「角色授权 + 用户直授」并集取可用模型。

**防住什么**：横向越权——改一个 `project_ulid` / `chapter_ulid` / `run_ulid` 就读写他人作品。
**剩余风险**：归属判定是「资源 → 用户」的一层，没有项目级成员/协作者模型，因此无法表达「把项目分享给同事」；提示词只校验项目存在，同一项目内任何登录用户都能改项目级提示词。

## 3. 密钥与配置

| 密钥 / 凭据 | 存储 | 说明 |
| --- | --- | --- |
| JWT 签名密钥 | `NW_JWT_SECRET` | 必填，同时作为模型密钥封存材料 |
| 模型 API Key | `model_providers.api_key_cipher`（AES-256-GCM 密文） | 出参只有掩码 |
| 中间件口令 | `.env` 注入（compose `${VAR:?}` 强制非空） | 仓库内 `configs/config.yaml` 全为空值 |
| 引导管理员密码 | `NW_APP_ADMIN_PASSWORD` | 仅 `users` 表为空时生效 |

封存实现 `pkg/secret.go`：

| 项 | 实现 |
| --- | --- |
| 封存 | `SealSecret(plainText, keyMaterial)` |
| 解封 | `OpenSecret(sealedText, keyMaterial)` |
| 算法 | AES-256-GCM，密钥 = `sha256.Sum256([]byte(keyMaterial))` |
| 输出 | `base64(nonce ‖ ciphertext ‖ tag)`，nonce 每次 `crypto/rand` 随机 |
| 解封校验 | `OpenSecret` 校验 base64、长度（`len(raw) <= aead.NonceSize()`）与 GCM 认证标签，任一不符返回 `ErrSecretInvalid` |
| 空材料 | `secretAEAD` 返回 `ErrSecretEmpty` |

调用点：`ModelProviderService.sealKey` 写库前封存（空串表示「保持原值」），`specOf` 在发起模型调用前解封，`toProviderVO` 解封后只交给 `maskSecret`。材料取 `cfg.JWT.Secret`（`main.go` 构造 `NewModelProviderService` 时传入），因此轮换 JWT 密钥会让历史密文全部不可解。

掩码规则 `maskSecret`：长度 ≤ 10 返回 `****`，否则保留首 4 位与末 3 位、中间 `***`；解封失败时回显 `****（无法解密，请重新填写）`，`api_key_configured` 单独用布尔字段表达「是否已配置」，前端不依赖掩码判断。

配置规则：

- `configs/config.yaml` 只保留空值模板与注释中的环境变量名；`.env` 被 `.gitignore` 忽略，只提交 `.env.example` 占位值。
- `docker-compose.yml` 对 `NW_JWT_SECRET`、`NW_POSTGRES_PASSWORD`、`NW_REDIS_PASSWORD`、`NW_RABBITMQ_URL`、`NW_MINIO_ACCESS_KEY`、`NW_MINIO_SECRET_KEY`、`NW_APP_ADMIN_PASSWORD` 使用 `${VAR:?}` 语法，缺失直接启动失败。
- `deploy/podman/deploy.sh` 输出后端日志时用 `grep -av 'password'` 过滤。
- 审计中间件的 `auditSecretKeys` 把 `password_text`、`new_password_text`、`old_password_text`、`api_key_text`、`access_token` 在落库前替换为 `***`。

**防住什么**：数据库或备份泄露时模型凭据仍是密文；页面与接口永远不会回显完整 Key；配置仓库不含可用口令。
**剩余风险**：封存密钥与签名密钥同源，拿到 `NW_JWT_SECRET` 即可解出全部模型 Key，因此该变量的保管等级等同于「全部供应商额度」；AES-GCM 无密钥轮换版本号，轮换只能全量重填；`infra/config.go` 在 `app.admin_password` 为空时回落到内置默认值 `Admin@123456`，若首次启动未设置环境变量，引导管理员会带着这个已知口令上线（生产必须覆盖）。

## 4. 审计与留痕

### 4.1 双写

一次写操作会在两处留痕，二者独立失败、互不阻塞：

| 存储 | 内容 | 写入者 |
| --- | --- | --- |
| Manticore `nw_audit` | 业务动作 span：路径、方法、脱敏请求体、脱敏响应体、目标、业务码、HTTP 状态、耗时、IP、UA、`trace_id` | `pkg.AuditMiddleware` → `AuditService.Record` |
| PostgreSQL `login_logs` | 登录结果：账号、命中用户、结果码、失败原因、IP、UA | `AuthService.recordLogin` → `LoginLogService.Record` |

后台链路不经过 HTTP 中间件，因此由业务服务显式补 span：`ChatService`（`ai/chat`）、`WorkflowService`（`workflow/step/*`、`workflow/gate/*`、`workflow/run/*`）、`BootstrapService`（`ai/bootstrap/plan`）、`AuditService.recordPurgeAudit`（`system/audit.purge`）。这些 span 共用同一条 `trace_id`（HTTP 请求的 `X-Request-ID`，或工作流运行创建时记录的 `trace_id`），所以「点一次按钮」能看到它触发的全部后台动作。

### 4.2 脱敏

`sanitizeAuditBody` 先按 JSON 解析，把 `auditSecretKeys` 命中的顶层字段与一层嵌套字段替换为 `***`，再压成单行 JSON 并按 4000 字符截断；解析失败时按 2000 字符原样截断。`sanitizeAuditResp` 对合法 JSON 保留原文（上限 32KB），非 JSON 且已截断时记「响应超过 32KB 或为流式输出，未完整采样」。

AI 调用留痕只写 `model_name`、`token_count`、`latency_ms`、`prompt_chars` 与成败，**不落 prompt 原文与模型输出**；`aiCallRequestBody` / `aiCallRespBody` 是固定形状的摘要对象。因此审计表里不存在作品正文。

`extractAuditTarget` 按 `auditTargetKeys` 白名单（13 个键，映射到 user / role / menu / project / chapter / document / prompt / tool / model / provider / chat_session / notification）取第一个命中项作为目标，值等于 `***` 时跳过。

### 4.3 32KB 截断

| 常量 | 值 | 作用 |
| --- | --- | --- |
| `auditBodyLimitBytes` | `32 * 1024` | 请求体采样上限；`ContentLength` 超限记「请求体超过 32KB，未采样」，`multipart` 记「[multipart 上传，未采样]」 |
| `auditRespLimitBytes` | `32 * 1024` | 响应体采样上限；超出后 `auditResponseWriter.truncated = true`，只透传不再缓冲 |
| `idempotencyBodyLimitBytes` | `1 << 20` | 幂等重放缓存上限，超出放弃缓存 |

读取用 `io.LimitReader`，读后把 body 还原成新的 `io.NopCloser`，保证 handler 仍能正常绑定——审计与幂等中间件可以同时挂载。

留存与清理：`audit_retention_days`（默认 30）与 `audit_purge_hour`（默认 3）决定窗口；`Purge` 一次删两处（Manticore 过期 span + PG 过期登录日志），随后写一条 `system` span 记录删除条数与剩余条数；`RunRetentionJob` 启动先清一次，之后每天按整点执行。

**防住什么**：写操作可追溯到人、目标与结果；凭据与正文不进入审计表；审计表不会被超大报文或长跑服务撑爆。
**剩余风险**：审计只覆盖 POST，GET 读取（如 `/chapter/detail`、`/knowledge/content`、`/admin/audit/detail`）不记录，因此「谁看过哪段正文」不可追溯；`skipPaths` 中的 `/api/v1/chat/send` 不写 `http` span，其模型调用由 `ai_call` span 覆盖，但请求体与响应体不落；Manticore 不可用时写入静默丢弃（只 `Warn`），此时没有补偿队列，缺失的审计无法补录；退化重建（`rebuildIfDegraded`）会 `DROP` 全表，历史审计永久丢失。

## 5. 上传与内容安全

| 风险 | 控制 | 位置 |
| --- | --- | --- |
| 超大文件 | `NW_APP_UPLOAD_MAX_MB`（默认 20）在 service 层二次校验；nginx `client_max_body_size ${NW_CLIENT_MAX_BODY_SIZE}`（默认 20m）先挡一层；读取原文另有 `contentMaxBytes = 25 << 20` | `KnowledgeService.Upload`、`GetContent`、`nginx.conf.template` |
| 非法类型 | 扩展名白名单 `txt` / `md` / `docx` / `pdf`（`docTypeOfFileName`），其余返回 `ERR_INVALID_PARAM`「仅支持 txt/md/docx/pdf 格式」 | `service/knowledge_service.go` |
| 路径穿越 | 对象键由服务端生成，等于 `doc_ulid`（`DOC_` + ULID），完全不用用户文件名 | `Upload` 中 `ObjectKey: docULID` |
| 解析期执行 | docx 用 `archive/zip` 只读 `word/document.xml` 后去标签；pdf 用纯 Go 的 `ledongthuc/pdf` 提取文本；全程不落临时可执行文件 | `service/knowledge_worker.go` `extractDocxText` / `extractPDFText` |
| 同步阻塞 | 上传只做「MinIO 落对象 + 元数据落库 + 投递索引任务」，解析与切片在 worker 内异步执行 | `enqueueIndexJob` |
| 原文外泄 | 对象存储不对外暴露，预览经 `GET /knowledge/content/{DocULID}` 以字节流回传并校验归属 | `KnowledgeAPI.Content` |
| XSS（存储型） | 后端只存纯文本 / 原始 HTML 字符串，不渲染 | 见下 |

**防住什么**：压缩炸弹之外的超大上传、可执行扩展名、`../` 型对象键、解析器在请求线程里长时间占用、原文桶被直接遍历。
**剩余风险**：docx 与 pdf 解析仍在服务端做，恶意构造的 zip / PDF 可能触发解析库 panic 或内存膨胀（`RecoveryMiddleware` 只兜 panic，不兜内存）；`contentMaxBytes` 的 25MB 上限意味着异常对象最多被整块读进内存；上传只校验扩展名，不校验 magic bytes，改后缀的任意二进制会被接受并交给解析器。

前端渲染面：`views/Notes/components/NoteEditor.vue` 的富文本模式把 `content_mode_code === 'rich'` 的原文直接 `v-html`（笔记实际落在 `lores` 表），Markdown 模式经 `marked.parse` 后同样 `v-html`，两者都未做 HTML 清洗；`views/Knowledge/components/PreviewDrawer.vue` 对 Markdown 预览同样直接渲染 `marked.parse` 结果。只有 `KnowledgeSearchPanel`（`escapeHtml` 后高亮）与 `AuditBodyViewer`（先 `escapeHtml` 再着色）做了转义。因此**同一账号内富文本可执行脚本**，跨账号则取决于是否有共享渲染入口（当前无）。这是已知残留面：清洗应由渲染端补 DOMPurify 或改渲染为受限 AST。

## 6. 传输与部署边界

| 边界 | 现状 | 位置 |
| --- | --- | --- |
| 对外端口 | 只暴露前端 nginx 一个端口（默认 `${NW_PUBLIC_PORT:-14399}` → 容器 80） | `docker-compose.yml` |
| 后端可达性 | `backend` 服务用 `expose: 8080` 而非 `ports`，只在容器网络内可达 | 同上 |
| 中间件端口 | PostgreSQL 5432、Redis 6379、MinIO 9000/9001、RabbitMQ 5672/15672、Manticore 9306/9308 都在 `profiles: ["infra"]` 分组下，默认 `docker compose up -d` 不启动；但一旦启用该 profile，这些端口会以 `ports:` 直接发布到宿主机 | `docker-compose.yml` |
| 反代 | nginx `location /api/` 转发到 `${API_UPSTREAM}`，透传 `Host`、`X-Real-IP`、`X-Forwarded-For`、`X-Request-ID` | `frontend/nginx.conf.template` |
| SSE | `proxy_buffering off`、`proxy_read_timeout 3600s`；后端每 `chatPingInterval = 15s` 发 `: ping`，`chatStreamIdleTimeout = 6min` 判网关已断 | 同上、`service/chat_service.go` |
| 方法白名单 | `MethodWhitelistMiddleware` 只放行 GET / POST，其余 `ERR_INVALID_PARAM`「仅支持 GET/POST」；删除走 `POST /xxx/delete` | `pkg/middleware.go` |
| CORS | `AllowAllOrigins: true`，方法 GET/POST/OPTIONS，允许头含 `Authorization`、`X-Request-ID`、`Idempotency-Key`，暴露 `X-Request-ID`、`Idempotent-Replay`，`MaxAge 12h` | `api/router.go` |
| 运行身份 | 后端镜像 `adduser -D -u 10001 appuser` 后 `USER appuser`；`CGO_ENABLED=0` 静态编译 | `backend/Dockerfile` |
| 传输加密 | nginx 模板不含 `ssl_*` 指令，也不设 HSTS / CSP / `X-Content-Type-Options` | `frontend/nginx.conf.template` |
| 前端构建产物 | `index.html` 与 SPA 入口 `Cache-Control: no-cache`，`/assets/` 长缓存 | 同上 |

**防住什么**：默认编排下宿主机只开放一个入口端口；容器内不以 root 运行；非 GET/POST 的动词（PUT/DELETE/PATCH/TRACE）在网关层就被拒；SSE 不被反代缓冲成一次性响应。
**剩余风险**：启用 `infra` profile 时 PostgreSQL / Redis / MinIO / RabbitMQ / Manticore 的 `ports:` 会直接发布到宿主机，等于把带口令的中间件暴露在宿主网络，生产应改为仅容器网络可达或绑定 `127.0.0.1`；默认部署是明文 HTTP，口令与令牌在链路上可被嗅探，生产必须在入口前做 TLS 终止（云 LB 或额外 nginx server 块），当前仓库不提供；`AllowAllOrigins: true` 让任意站点可发起带 `Authorization` 的跨域请求（浏览器仍受同源策略限制不能读回响应，但预检与副作用请求会到达后端），固定域名部署应收敛为白名单；`gin` 未调用 `SetTrustedProxies`，`c.ClientIP()` 采信 `X-Forwarded-For`，审计与登录日志里的 IP 可被客户端伪造（仅影响溯源，不影响鉴权）。

## 7. 威胁与对策

| 威胁 | 影响 | 对策 | 剩余风险 |
| --- | --- | --- | --- |
| 在线撞库 / 口令猜测 | 账号被接管 | bcrypt `DefaultCost`；账号不存在与密码错误同文案；四种登录结果全部落 `login_logs`；管理员可即时禁用 | 无失败次数限制、无验证码、无 IP 限速，只能事后从登录日志发现 |
| 令牌泄露 | 会话被冒用 | 有效期可配（默认 7 天）；登出写 Redis 黑名单；禁用与改密经 `pwd_epoch` 立即失效 | 黑名单查询失败即视为未吊销；令牌存 `localStorage`，XSS 可直接窃取 |
| 横向越权读他人作品 | 作品泄露 | 六类 `mustOwn*` 在 service 层比对 `user_ulid`，不存在 404 / 非本人 403；列表查询不信任前端归属参数 | 无项目级成员模型；提示词只校验项目存在 |
| 越权执行管理动作 | 改用户、改菜单、清审计 | 每个管理分组独立 `RequirePermMiddleware`，逐请求查库；权限码必须先在菜单登记 | 前端守卫仅体验层，绕过前端直接调接口仍由后端拦；但 `*` 权限无细分 |
| 角色提权 | 普通用户获得 `*` | `normalizePermCodeList` 拒绝非 `admin` 角色提交 `*`；保存 `admin` 强制写回 `["*"]`；启动期减法修复 | 管理员账号被盗即等同全权限，无二次确认或双人复核 |
| 模型密钥泄露 | 供应商额度被盗 | AES-256-GCM 封存入库；出参只给掩码；审计脱敏 `api_key_text`；仓库配置全空 | 封存材料与 JWT 密钥同源，拿到即解全部密文；轮换需全量重填 |
| 重复提交 / 重放写请求 | 重复建项目、重复计费 | 前端每动作一个 `Idempotency-Key` + 在途合并；后端 Redis `SET NX` 抢占、24 小时缓存首响应、同键异体拒绝 | Redis 不可用时中间件放行；缓存内容为明文业务响应 |
| 恶意上传文件 | 解析器崩溃、内存耗尽 | 扩展名白名单、20MB 双层限制、对象键服务端生成、纯 Go 解析、异步 worker 隔离、`RecoveryMiddleware` 兜 panic | 不校验 magic bytes；恶意 docx/pdf 仍可能拖垮 worker 进程（panic 兜住，OOM 兜不住） |
| 存储型 XSS | 窃取令牌、冒用会话 | 后端只存文本；知识库检索高亮与审计报文查看器先转义再着色 | 笔记富文本与 Markdown 预览直接 `v-html`，未清洗 |
| 审计被篡改或缺失 | 无法追责 | 审计落 Manticore 只增不删（除留存清理）；清理动作本身写 `system` span；登录日志独立落 PG | Manticore 故障时写入静默丢弃；退化重建会丢全表；GET 不审计 |
| 明文传输 | 口令与令牌被嗅探 | 只有前端一个端口对外，后端只在容器网络；建议入口做 TLS 终止 | 仓库未内置 TLS 与安全响应头，需部署方补齐 |
| 毒消息阻塞队列 | worker 卡死、索引停摆 | 单任务内部重试 ≤3 次（退避 1/2/3 秒），失败置 `failed` 后 ack；任务中心可手动重试 | 无超时回收器，worker 中途崩溃会留下 `queued` 任务与 `indexing` 文档，需人工干预 |

## 8. 运维安全清单

- 首次部署必须设置 `NW_JWT_SECRET`（长随机串）与 `NW_APP_ADMIN_PASSWORD`；`infra/config.go` 的 `validate()` 在 `app.admin_password` 为空时填入内置默认口令 `Admin@123456`，未覆盖即等于用已知口令上线（且该口令只在 `users` 表为空时生效一次）。
- 确认对外只暴露 `${NW_PUBLIC_PORT}`；`backend` 的 8080 与 PostgreSQL / Redis / RabbitMQ / MinIO / Manticore 端口不得出现在宿主机 `ports` 中。
- 入口前配置 TLS 终止，并补 HSTS、`X-Content-Type-Options: nosniff`、`Content-Security-Policy`（当前 nginx 模板不含这些头）。
- 固定域名部署时把 CORS 的 `AllowAllOrigins` 收敛为显式来源白名单。
- 定期检查 `login_logs` 中同一账号的 `failed` 峰值与异常 `ip_addr`；IP 可被 `X-Forwarded-For` 伪造，需结合网关日志交叉验证。
- 定期抽查审计中的高危动作：`admin/user/delete`、`admin/user/reset_password`、`admin/role/save`、`menu/save`、`project/delete`、`admin/audit/purge`。
- 确认 `audit_retention_days` 与合规要求一致（默认 30 天）；清理任务日志中应能看到「审计留存清理完成」与两类删除条数。
- 模型供应商 Key 按周期轮换：在页面重填即可（旧密文被覆盖），不要在轮换前更换 `NW_JWT_SECRET`，否则剩余密文全部解不开。
- 离职账号立即禁用（旧令牌即时失效）而非仅删除；删除会连带清掉其角色挂载、模型直授与站内通知。
- 备份 PostgreSQL、MinIO 桶与 Manticore 表结构；审计表退化重建会 `DROP` 全表，重建前先确认是否需要保留证据。
- 富文本笔记在渲染端补清洗（DOMPurify）或改用受限渲染之前，不要把不可信第三方内容导入笔记。
- 生产环境关闭 `server.mode=debug`，避免框架错误页泄露内部信息。
