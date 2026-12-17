# 平台管理

平台层由 7 个管理模块加一张依赖图构成，代码落在 `backend/internal/{api,service,repo,domain}` 的同名文件里。接口统一挂在 `/api/v1` 下，写操作一律 `POST`，带筛选条件的查询也用 `POST` 携带 JSON body，只有少数按 ULID 取单条资源的读接口用 `GET`（如 `/menu/detail/:MenuULID`、`/admin/audit/detail/:AuditULID`）。响应包络固定为 `resp_code / resp_message / trace_id / data`（`pkg/response.go` 的 `Ok` / `Fail` / `FailErr`），业务码到 HTTP 状态的映射集中在 `codeHTTPStatus`。

| 模块 | 表 / 存储 | 权限码 | 路由 |
| --- | --- | --- | --- |
| 认证与会话 | `users`、`login_logs`、Redis 黑名单 | 登录即可 | `/auth/*`、`/profile/*` |
| 用户与角色权限 | `users`、`roles`、`user_roles` | `system:user:manage`、`system:role:manage` | `/admin/user/*`、`/admin/role/*` |
| 菜单与导航 | `menus` | `system:menu:manage`、`system:perm:read` | `/menu/*` |
| 审计与登录日志 | Manticore `nw_audit`、`login_logs` | `system:audit:read`、`system:loginlog:read` | `/admin/audit/*`、`/admin/login_log/*` |
| 应用配置 | `app_settings` | `system:setting:manage`（仅写） | `/setting/*` |
| 站内通知 | `notifications` | 登录即可（按用户隔离） | `/notification/*` |
| 任务中心 | `jobs` | `system:job:manage` | `/admin/job/*` |

## 1. 认证与会话

### 职责

登录、令牌校验、当前用户与个人资料维护、修改密码、登出吊销。会话不落库：登录态由 JWT 声明、Redis 吊销黑名单、每请求的用户状态回查三者共同决定，因此横向扩容与 SSE 长连接都不需要会话粘滞。

### 数据与接口

| 接口 | 方法 | 说明 |
| --- | --- | --- |
| `/api/v1/auth/login` | POST | 账号 + 密码换令牌，唯一免鉴权业务接口 |
| `/api/v1/auth/profile` | GET | 当前用户视图（含 `role_codes`） |
| `/api/v1/auth/logout` | POST | 把当前令牌写入黑名单 |
| `/api/v1/profile/detail` | GET | 个人中心资料（备注、角色名、权限码并集） |
| `/api/v1/profile/update` | POST | 改邮箱 / 头像 / 备注 |
| `/api/v1/profile/password/change` | POST | 校验旧密码后改密并返回新令牌 |

| 数据 | 位置 | 要点 |
| --- | --- | --- |
| 口令哈希 | `users.password_hash` | bcrypt `DefaultCost`，`json:"-"` 永不输出 |
| 密码版本 | `users.pwd_epoch` | 改密 / 管理员重置时 `pwd_epoch + 1` |
| 令牌 | 客户端 `Authorization: Bearer` | HS256，声明 `user_ulid`、`pwd_epoch`、`exp`、`iat`、`iss=NovelWorkbench` |
| 吊销标记 | Redis `nw:token:blacklist:<sha256hex(token)>` | 值 `"1"`，TTL 取 `exp - iat` |
| 登录结果 | `login_logs` | `success` / `failed` / `disabled`，附账号、命中用户、失败原因、IP、UA |

### 实现要点

- `pkg/jwt.go`：`NewJWTSigner` 在密钥为空时返回错误（`cmd/server/main.go` 启动期 `os.Exit(1)`）；`SignToken` 用 `jwt.SigningMethodHS256` 签发并返回 `expires_in_sec`；`ParseClaims` 返回完整声明，供中间件比对密码版本。
- `service/auth_service.go` 的 `AuthService.Login`：`userRepo.GetByAccount` 一条 SQL 同时匹配 `user_name` 与 `user_email`；账号不存在与密码错误共用 `ERR_UNAUTHORIZED`「账号或密码错误」；`disabled` 返回 `ERR_FORBIDDEN`；成功后签发令牌并 `withRoleCodes` 补角色编码。
- `AuthService.Logout`：`jwt.Parser.ParseUnverified` 只取 `exp` / `iat` 算 TTL（不验签，令牌已在中间件验过），`ttl <= 0` 直接返回 `ERR_UNAUTHORIZED`，否则 `tokenStore.Revoke`；Redis 写失败返回 `ERR_STORAGE`。
- `AuthService.ChangePassword`：`bcrypt.CompareHashAndPassword` 校验旧密码 → `validatePasswordStrength` → 拒绝新旧同值 → 写新哈希并 `gorm.Expr("pwd_epoch + 1")` → 用新版本重新签发令牌 → 发一条 `account` 通知。
- `pkg/middleware.go` 的 `AuthMiddleware`：`skipPaths` 命中直接放行（实际只配 `/api/v1/auth/login`）→ 剥 `Bearer ` 前缀 → `ParseClaims` → `tokenStore.IsRevoked` → `userStateChecker` 查库返回 `(active, pwdEpoch)` → `claims.PwdEpoch < pwdEpoch` 判为改密过期 → `c.Set(ContextKeyUserULID, ...)` 并 `WithActor` 写入请求 context。
- `repo/token_repo.go`：`Revoke` 用 `SET ... EX`，`IsRevoked` 用 `EXISTS`，Redis 异常返回 `false`（视为未吊销，由用户状态回查兜底）；`tokenBlacklistKey` 做 SHA-256 后拼前缀，避免把令牌原文写进 Redis 键空间。
- 个人资料三态：`UpdateProfile` 只在 `user_email` 非空且与现值不同时查重并更新，`avatar_url` / `remark_text` 允许清空；`buildProfileVO` 一次性回带角色名与去重后的权限码，前端不必再拉两次接口。

### 取舍

无状态 JWT 让鉴权不依赖共享会话，代价是「主动失效」只能靠外部黑名单：黑名单条目最多存活一个令牌周期（默认 `jwt.expire_hours=168`，7 天），登出后令牌若未被拉黑（例如 Redis 不可用）仍可用到自然过期。每请求回查 `users` 多一次主库读，换来「禁用与改密立即生效」；若并发上升，这一跳是第一个该加短 TTL 缓存的地方。改密后旧令牌靠 `pwd_epoch` 失效而不是逐个拉黑，省掉了枚举历史令牌的成本，代价是多一个必须随令牌一起校验的字段。

## 2. 用户与角色权限

### 职责

账号生命周期（创建、编辑、禁用、重置密码、删除）与授权模型（角色 CRUD、权限码勾选、逐请求权限判定）。授权是「用户 → 角色 → 权限码」两级：没有独立的用户权限表，权限只挂在角色行的 JSON 列上。

### 数据与接口

| 接口 | 方法 | 权限码 |
| --- | --- | --- |
| `/api/v1/admin/user/list` | POST | `system:user:manage` |
| `/api/v1/admin/user/create` | POST | 同上 |
| `/api/v1/admin/user/update` | POST | 同上 |
| `/api/v1/admin/user/delete` | POST | 同上 |
| `/api/v1/admin/user/reset_password` | POST | 同上 |
| `/api/v1/admin/role/list` | POST | `system:role:manage` |
| `/api/v1/admin/role/save` | POST | 同上 |
| `/api/v1/admin/role/delete` | POST | 同上 |

| 表 | 关键列 | 约束 |
| --- | --- | --- |
| `users` | `user_name`、`user_email`、`password_hash`、`user_status_code`、`pwd_epoch` | 登录名与邮箱各自唯一索引 |
| `roles` | `role_code`、`role_name`、`perm_codes_json`、`builtin_flag` | `role_code` 唯一 |
| `user_roles` | `user_ulid`、`role_ulid` | 多对多关联行，无业务字段 |

内置角色两条，由 `service/role_service.go` 的 `roleDefaultList` 播种：`admin`（`perm_codes_json` 固定 `["*"]`）与 `user`（空权限集）。

### 实现要点

- `UserAdminService.Create`：登录名查重 → 邮箱查重 → `validatePasswordStrength` → bcrypt → 建用户 → `ReplaceUserRoles`（`role_codes` 缺省挂 `user`）→ 发「账号已开通」通知。
- `UserAdminService.Update`：`UserEmail` / `AvatarURL` / `RemarkText` 为 `*string` 三态（缺省不改），其中 `UserEmail` 传空串被拒（`ERR_INVALID_PARAM`「邮箱不能为空」），`AvatarURL` / `RemarkText` 传空串即清空；`UserStatusCode` 为空串按不修改；拒绝「禁用自己」（`ERR_BIZ_FAILED`）；`RoleCodes` 为 `*[]string`，传数组即整体覆盖。
- `UserAdminService.Delete`：拒绝删除自己 → `DeleteUserRoles` → `DeleteUserGrantsByUser` → `NotificationService.DeleteByUser` → 删用户行；目标已不存在直接成功（幂等）。`ResetPassword` 同样 `pwd_epoch + 1` 并发通知。
- `UserAdminService.BootstrapAdmin`：仅当 `userRepo.Count() == 0` 时按 `NW_APP_ADMIN_PASSWORD` 建 `admin` 账号并挂 `admin` 角色，是系统唯一的自动建号路径。
- `RoleService.Save`：`role_ulid` 为空创建（编码重复 `ERR_CONFLICT`）；更新时内置角色不允许改编码；`perm_codes` 缺省（`nil`）表示不修改，避免改个名称就把权限清空；`role_code == admin` 时强制写回 `["*"]`。
- `normalizePermCodeList`：去空白、去重保序；`*` 只允许出现在 `admin` 角色上（否则 `ERR_INVALID_PARAM`）；其余权限码必须命中 `knownPermCodes`（`menuRepo.ListAll` 中 `perm_code != "" && enabled_flag` 的集合）。
- `RoleService.HasPerm`：`roleRepo.ListRolesByUserULID` 后内存遍历，命中 `*` 或目标码即放行；`PermCodesOfUser` 做多角色并集去重；`PermCodeRoleNameMap` 把 `*` 排除在展开之外，避免权限目录里每条都显示「管理员」。
- `RoleService.SeedDefaults`：权限目录为空（首次启动、菜单未播种）时只补角色不做减法；否则调 `repairedPermCodeList` 做纯减法修复——`admin` 固定 `["*"]`，其他内置角色剔除 `*` 与未登记编码。`PrunePermCode` 在菜单删除、停用、改码后剔除悬挂权限码，`*` 永不被剔除。
- `UserAdminService.ListPage`：`role_code` 非空时走 `ListPageByRoleCode`（`JOIN user_roles` + `JOIN roles`，`Distinct` 去重）；`roleCodeMap` 两查批量补角色编码，避免列表 N+1。

### 取舍

权限码存成角色行的 JSON 数组，而不是「角色-权限」关联表：读路径只有一次 `roles` 查询加内存遍历，写入是整行覆盖，模型极简。代价是无法按权限码反查角色、数据库层没有外键约束，拼写错误只能靠 `normalizePermCodeList` 在写入时拦截。逐请求查库不做缓存，角色改动下一次请求即生效，代价是管理接口每次多一跳主库——对「写少读多、管理端并发低」的定位可以接受。内置角色权限只做减法修复，是因为加法会覆盖管理员手工授予的合法权限。

## 3. 菜单与导航

### 职责

`menus` 同时承担两件事：前端导航树的唯一数据源，以及权限码的登记处（菜单即权限单一事实源）。页面行与动作行都能承载 `perm_code`，新增一个受控页面只需加一条菜单行。

### 数据与接口

| 接口 | 方法 | 权限码 |
| --- | --- | --- |
| `/api/v1/menu/nav` | GET | 登录即可 |
| `/api/v1/menu/list` | GET | `system:menu:manage` |
| `/api/v1/menu/detail/:MenuULID` | GET | 同上 |
| `/api/v1/menu/save` | POST | 同上 |
| `/api/v1/menu/delete` | POST | 同上 |
| `/api/v1/menu/permission/catalog` | GET | `system:perm:read` |

| 列 | 用途 |
| --- | --- |
| `menu_code` / `menu_name` | 唯一编码与展示名 |
| `menu_type_code` | `group`（分组）/ `page`（页面）/ `action`（动作，仅承载权限） |
| `scope_code` | `global` / `project`（路由以 `:project_ulid` 结尾） |
| `route_path` / `component_path` | 前端路由与组件（`views/Xxx/index`） |
| `perm_code` | 权限码，空表示登录即可见 |
| `visible_flag` / `enabled_flag` | 是否进导航 / 是否启用 |
| `parent_ulid` / `sort_order` | 树形结构与同级排序 |

`menuSeedList` 共 30 条：3 个分组（`group_project`、`group_platform`、`group_system`）、26 个页面（含「拆书与创作资产」`/craft`）、1 条动作节点 `action_model_write`。其中 5 条页面 `HiddenFlag: true`：`character`、`lore`、`knowledge`、`notes`（入口已并入素材库）与 `profile`（顶栏用户菜单进入）。它们不进导航，但必须登记——菜单即路由，不登记就没有路由，深链会落到 404。菜单上共登记 13 个不同权限码，覆盖 `domain/role.go` 除 `*` 之外的全部常量。播种阶段允许一条权限码落在多条菜单行上——`models` 页面与动作节点 `action_model_write` 都带 `system:model:manage`，权限目录由 `buildPermCatalog` 的 `seenPerm` 去重后只展示一次；但通过 `/menu/save` 手工登记时 `CountByPermCode` 会拒绝已被占用的权限码。

### 实现要点

- `MenuService.SeedDefaults`：先 `dropRetiredSeeds`（只按 `retiredMenuCodeList` 删，当前仅 `skills`，且存在子节点时保留），再按 `menu_code` 查缺补插；父级编码先于子级解析，缺父直接报错。
- `syncSeed`：已存在的行只改与代码不一致的字段（名称、类型、作用域、路由、组件、图标、权限码、排序），`HiddenFlag` 强制把 `visible_flag` 写成 `false`，其余展示开关保留作者调整。
- `MenuService.Nav`：`roleSvc.PermCodesOfUser` → `menuRepo.ListEnabled`（`enabled_flag = true`，按 `sort_order, created_at` 排序）→ `filterVisibleMenus`（剔除动作节点与未命中权限码的节点，`*` 全放行，隐藏页保留并带 `visible_flag=false`）→ `buildMenuTree` 按 `parent_ulid` 递归装配，返回 `MenuNavDTO{MenuTreeList, PermCodeList}`。
- `MenuService.Save`：分组不能配 `route_path`；`validateParent` 阻止指向自己或自己的下级（逐级上溯，深度上限 32）；`menu_code` 由 `GetByCode` 判重；`perm_code` 由 `CountByPermCode`（排除自身）判重；保存后若旧权限码被改写或菜单被停用，调 `roleSvc.PrunePermCode` 清理悬挂码。
- `MenuService.Delete`：有下级返回 `ERR_CONFLICT`，不做级联；删除成功后同样 `PrunePermCode`。
- `service/menu_permission.go` 的 `PermissionCatalog` / `buildPermCatalog`：把非空 `perm_code` 按首段取分组编码（`permGroupCode`，`*` 归 `all`，无冒号归 `other`），`permGroupLabel` 只给 `all` / `system` / `prompt` / `project` 四个展示名，其余（如 `tool`）显示为「其他」；`*` 单独登记为「全部权限」，同一权限码重复登记只展示一次；`PermCodeRoleNameMap` 读取失败只降级为不显示角色，不让整张目录报错。
- 前端 `src/permission.ts` 的 `ensureDynamicRoutes` 用导航树 `buildRoutes` 后 `router.addRoute`，`meta.permCode` 由 `useUserStore().hasPerm`（`*` 通配）兜底跳转——前端守卫只影响体验，接口鉴权仍由 `RequirePermMiddleware` 独立判定。

### 取舍

把权限码登记在菜单表上，省掉了「权限表 + 角色-菜单关联表」两层结构：权限目录、角色勾选、导航过滤共用同一份数据。代价是权限与「页面」概念绑死，纯动作权限必须伪造成 `action` 节点（`action_model_write`），菜单管理页因此混着导航配置与权限登记两件事；删除菜单会连带删除该权限码的登记，必须靠 `PrunePermCode` 反向清理角色授权。隐藏页保留在下发结果里，是为了让合并入口后的旧链接与深链继续可用，代价是导航数据里存在「有菜单行但不展示」的节点，前端必须尊重 `visible_flag`。

## 4. 审计与登录日志

### 职责

记录「谁、从哪来、做了什么、结果如何、花了多久、烧了多少 token」，并提供链路视图、区间统计、动作候选与留存清理。审计是事后留痕，不参与业务事务，任何写入失败都只降级告警。

### 数据与接口

审计行落 Manticore 全文表 `nw_audit`（表名取自 `manticore.table_audit`），一行 = 一条链路里的一个 span；PostgreSQL 的 `audit_logs` 在启动时被 `DropTable` 清掉，避免两份数据打架。

| 接口 | 方法 | 权限码 |
| --- | --- | --- |
| `/api/v1/admin/audit/list` | POST | `system:audit:read` |
| `/api/v1/admin/audit/trace/list` | POST | 同上 |
| `/api/v1/admin/audit/stats` | POST | 同上 |
| `/api/v1/admin/audit/detail/:AuditULID` | GET | 同上 |
| `/api/v1/admin/audit/trace/:TraceID` | GET | 同上 |
| `/api/v1/admin/audit/action_options` | GET | 同上 |
| `/api/v1/admin/audit/retention` | GET | 同上 |
| `/api/v1/admin/audit/purge` | POST | 同上 |
| `/api/v1/admin/login_log/list` | POST | `system:loginlog:read` |

`auditColumnSpecList` 定义 30 列，是建表、补列、INSERT、SELECT 的唯一事实源：attribute 列（`log_level_code`、`span_type_code`、`trace_id`、`action_code`、`created_at_ts` 等）用于过滤与排序，`resp_message`、`user_agent_text`、`request_body`、`resp_body`、`search_text` 建为 `text`；`created_at_ts` 用毫秒时间戳（Manticore 没有日期类型）。

| span 类型 | 写入者 | 动作码 |
| --- | --- | --- |
| `http` | `pkg/access_middleware.go` 的 `AuditMiddleware` | 请求路径去掉 `/api/v1/`，`parent_span_code` 为空 |
| `workflow_step` | `WorkflowService.recordStepAudit` / `recordGateAudit` / `recordRunAudit` | `workflow/step/<步骤类型>`、`workflow/gate/<状态>`、`workflow/run/<终态>` |
| `ai_call` | `recordAICall`（`service/audit_ai.go`） | `ai/chat`、`ai/workflow/<步骤类型>`、`ai/bootstrap/plan` |
| `system` | `AuditService.recordPurgeAudit` | `system/audit.purge` |
| `job` | 无写入点 | 常量 `AuditSpanTypeJob` 与筛选下拉保留，列表里不会出现 |

### 实现要点

- 写入：`AuditMiddleware` 只对 `POST` 且不在跳过名单（`/api/v1/auth/login`、`/api/v1/auth/logout`、`/api/v1/chat/send`）内生效；`readAndRestoreBody` 读取并还原 body（`auditBodyLimitBytes = 32 * 1024`），`multipart` 记占位说明不采样；`sanitizeAuditBody` 把 `auditSecretKeys` 中的 5 个凭据字段（顶层与一层嵌套）替换为 `***`，其余压成单行 JSON；`auditResponseWriter` 捕获响应体（`auditRespLimitBytes = 32 * 1024`，超限置 `truncated`），`c.Next()` 后用 `parseAuditResp` 取 `resp_code` / `resp_message`，`AuditLevelOf` 按 HTTP 状态推 `info` / `warn` / `error`，`extractAuditTarget` 按 `auditTargetKeys` 白名单取目标类型与 ULID。
- 派生标记：`AuditRepo.Create` 在写入时算好 `root_span_flag`（`parent_span_code == ""`）、`error_span_flag`、`warn_span_flag`、`ai_span_flag` 四个 0/1 列——Manticore 不支持 `CASE WHEN`，链路级筛选与聚合只能靠预计算属性做 `SUM`。
- 表结构：`EnsureSchema` = `CREATE TABLE IF NOT EXISTS`（`auditDDL`）+ `ensureColumns`（按 `auditAddedColumnNames` 逐列 `ALTER TABLE ADD COLUMN`，报错含 `duplicate` / `exists` 视为并发补齐）+ `rebuildIfDegraded`；所有标识符经 `quoteIdent` 加反引号（`model_name` 是 Manticore 保留字）。
- 退化自愈：`degradedColumns` 用 `DESC` 读列类型，若 `auditFilterCriticalColumnSet`（8 个过滤核心列）中有列被报成 `text` / `field`，`Rebuild` 删表重建并打 `Errorw`，日志带退化列名与丢弃行数。
- 查询：`auditConditionOf` 把关键字与动作码合并成一次 `MATCH('@search_text ...')`（Manticore 只允许一个 `MATCH`），再叠加级别、span 类型、`trace_id`、用户、目标类型与时间条件；时间优先用 `time_from` / `time_to`（RFC3339），未给时回落 `date_from` / `date_to` 的当日毫秒区间。字符串一律经 `escapeManticore` 转义 `\`、`'`、`"`。
- 链路视图：`ListTracePage` 先 `COUNT(DISTINCT trace_id)` 取总数，再 `GROUP BY trace_id` 求 `COUNT(*)`、`SUM(error_span_flag)`、`SUM(ai_span_flag)`、`SUM(token_count)`、`MIN(created_at_ts)`、`MAX(created_at_ts + latency_ms)`；根 span 动作名与最慢一步名称 Manticore 算不出来，由 `ListSpansByTraceIDs` 批量取回（`auditTraceSpanLimit = 600`）后在 `toAuditTraceSummaryVO` 内存汇总；链路总耗时取「根 span 耗时」与「首末 span 跨度」的较大者，避免秒回的工作流显示成几十毫秒。
- 统计：`AuditStats` 分别查链路数、span 数、含 error 链路、仅 warn 链路、平均耗时（最多采样 `auditStatsTraceLimit = 5000` 条链路）与慢链路（`HAVING total_ms > auditSlowTraceMs`，阈值 5000ms）。
- 留存：`Purge` 先 `AuditRepo.DeleteBefore` 删过期 span，再 `LoginLogRepo.DeleteBefore` 删过期登录日志（两者共用同一窗口），随后写一条 `system` span；`RunRetentionJob` 启动先清一次，之后按 `nextPurgeTime` 等下一个整点；`retentionDays` 读 `audit_retention_days`（1–365，缺省 30），`purgeHour` 读 `audit_purge_hour`（0–23，缺省 3）。
- AI 留痕：`recordAICall` 只落 `model_name`、`token_count`、`latency_ms`、`resp_code`（成功 `SUCCESS` / 失败 `ERR_AI_PROVIDER`）与 `prompt_chars`，**不落 prompt 原文与模型输出**；写入失败只 `Warn`。
- 登录日志：`LoginLogService.Record` 按 `pkg.TruncateText` 截断（账号 128、原因 256、IP 64、UA 512），落库失败只 `Warn`，不阻断登录。

前端 `views/Admin/Audit.vue` 是页面骨架，子组件分工固定：`AuditSummaryBar`（留存与立即清理）、`AuditStatsBar`（区间卡片）、`AuditFilterBar`（时间快捷 / 级别 / span 类型 / 动作码 / 关键字）、`AuditTraceTable` 与 `AuditRecordTable`（链路视图与记录视图）、`AuditTraceDrawer` + `AuditWaterfallTimeline`（瀑布时间轴）、`AuditDetailDrawer` + `AuditBodyViewer`（报文高亮与复制为 cURL）。

### 取舍

审计放全文表，换来「关键字 + 时间范围」的自然查询与按时间滚动清理，代价是失去关系库的事务保证——审计不参与业务一致性，因此可接受。链路优先的默认视图是对「排查时人先找哪一次点击」的判断：逐 span 平铺需要用户自己拼时间线，链路视图多做一次 `GROUP BY` 加一次批量取 span，换来一眼看到慢在哪、错在哪、烧了多少 token。四个派生标记列是对 Manticore 不支持 `CASE WHEN` 与 `MAX(string)` 的直接让步：写入多算四个整数，换取筛选与聚合都在索引层完成。退化重建会丢历史审计，触发条件因此收敛到 8 个过滤核心列，而不是任意列类型异常。审计只覆盖 POST，GET 查询不记录，避免读接口把表打成热点；代价是「谁看过某条数据」不在审计范围内。

## 5. 应用配置

### 职责

运行时可调的标量配置，落 `app_settings` 表（`setting_key` 唯一、`setting_value` 为字符串、`setting_desc` 为说明）。键白名单、默认值、说明与合法区间同源于 `service/setting_service.go`。

### 数据与接口

| 键 | 默认值 | 区间 | 消费方 |
| --- | --- | --- | --- |
| `rag_top_k` | `6` | 1–20 | `KnowledgeService.resolveRAGTopK`（优先于全局配置 `app.rag_top_k`） |
| `daily_word_goal` | `2000` | 100–100000 | 仅播种与设置页展示，后端当前无读取方 |
| `audit_retention_days` | `30` | 1–365 | `AuditService.retentionDays` / `RunRetentionJob` |
| `audit_purge_hour` | `3` | 0–23 | `AuditService.purgeHour`（本地时区整点） |
| `craft_rule_hook_interval_words` | `500` | 50–5000 | 工艺规则：钩子间隔字数 |
| `craft_rule_thrill_interval_words` | `300` | 50–5000 | 工艺规则：爽点间隔字数 |
| `craft_rule_suspense_interval_words` | `1200` | 100–8000 | 工艺规则：悬念间隔字数 |
| `craft_rule_paragraph_min_runes` | `40` | 10–200 | 工艺规则：叙事段最少字数 |
| `craft_rule_paragraph_max_runes` | `120` | 40–500 | 工艺规则：叙事段最多字数 |
| `craft_rule_surprise_word_per_words` | `3000` | 100–20000 | 工艺规则：惊喜词间隔字数 |
| `craft_rule_golden_action_words` | `200` | 50–2000 | 工艺规则：开篇动作红线字数 |
| `craft_rule_golden_hook_words` | `300` | 50–3000 | 工艺规则：开篇钩子红线字数 |
| `craft_rule_golden_conflict_words` | `800` | 100–5000 | 工艺规则：开篇冲突红线字数 |
| `craft_rule_breakpoint_percent` | `80` | 10–100 | 工艺规则：断章位置百分比 |
| `craft_rule_dialogue_ratio_percent` | `25` | 0–100 | 工艺规则：对白占比下限百分数（内部按 0.25 计算） |

| 接口 | 方法 | 权限码 |
| --- | --- | --- |
| `/api/v1/setting/list` | GET | 登录即可（设置页要展示全部配置项，`system:setting:manage` 只收口写入） |
| `/api/v1/setting/update` | POST | `system:setting:manage` |

### 实现要点

- `SeedDefaults`：按 `setting_key` 查缺补插；已存在但说明文案变化时只 `UpdateDescription`，不覆盖用户改过的值；末尾 `DeleteByKey("chat_history_count")` 清理已下线键。
- `List` → `toSettingVO`：额外下发 `setting_value_type`（`int` / `bool` / `text`，取自 `settingTypeMap`）、`setting_default_text` 与 `setting_value_min` / `max`（取自 `settingRangeMap`），前端据此选控件并就地校验，键增删时前端无需改代码。
- `Update`：`settingKeyAllowed` 白名单 → `strconv.Atoi` 要求整数 → `settingRangeMap` 校验区间 → `GetByKey` 确认存在 → `UpdateValue`，返回与列表同构的 VO 供前端替换草稿基准。
- 读取侧两级回退：`resolveRAGTopK` 先读应用配置 `rag_top_k`（解析失败或非正数则忽略），再回落 `KnowledgeIndexConfig.RAGTopK`；审计留存读取失败时回落默认值（30 天 / 3 点）。
- 工艺规则：`craftRuleSetOf` 先读公开规则文件 `configs/craft_rules.json`（`check.LoadRuleFile`），再用 `app_settings` 中 `craft_rule_*` 覆盖，构造 `check.RuleSet` 传给 `check.AnalyzeWithRules`；章节体检、工具与工作流体检共用同一入口。

### 取舍

「配置即表 + 每次读」让保存后立即生效，不需要重启、广播失效或配置中心；代价是热路径（每次检索）多一次小表查询，读取失败时调用方必须自带回退值，因此每个消费方都写了默认常量。只支持整数配置、白名单键与区间校验，杜绝了「出现无人认识的配置键」与「配置值类型漂移」，代价是新增配置必须同时改 `settingDefaultList`、`settingRangeMap`、`settingTypeMap` 并重启播种。前端 `views/Settings/index.vue` 另有一份分组与文案元数据，与后端区间重复，改动需两边同步。

## 6. 站内通知

### 职责

按用户隔离的站内消息，读后保留。类型三值：`system`（公告）、`task`（异步任务结果）、`account`（账号事件）。生产者全部是服务端事件，没有用户对用户发消息的入口。

### 数据与接口

| 接口 | 方法 | 说明 |
| --- | --- | --- |
| `/api/v1/notification/list` | POST | 分页，支持 `read_status_code`（`all` / `unread` / `read`）、类型、关键字 |
| `/api/v1/notification/unread_count` | GET | 未读数 |
| `/api/v1/notification/read` | POST | 批量标记已读（`notification_ulid_list`，1–100 条） |
| `/api/v1/notification/read_all` | POST | 全部标记已读 |
| `/api/v1/notification/delete` | POST | 删除单条 |

`notifications` 列：`user_ulid`、`notification_type_code`、`notification_title_text`(128)、`notification_body_text`(512)、`read_flag`、`link_url`(256)、`ref_type_code`、`ref_ulid`。

| 生产者 | 类型 | 触发点 |
| --- | --- | --- |
| `AuthService.ChangePassword` | `account` | 本人改密 |
| `UserAdminService.Create` | `account` | 账号开通 |
| `UserAdminService.ResetPassword` | `account` | 管理员重置密码 |
| `KnowledgeWorker.notifyOwner` | `task` | 索引完成 / 失败 |
| `WorkflowService.finishRun` / `failRun` | `task` | 运行完成 / 失败 |

### 实现要点

- `NotificationService.Notify`：`user_ulid` 为空直接返回（项目已删除等无接收人场景）；标题 128、正文 512、链接 256 由 `pkg.TruncateText` 按字符截断；类型缺省 `system`。
- `ListPage` / `UnreadCount` / `MarkRead` / `MarkAllRead` / `Delete` 全部以 `user_ulid` 作为查询条件拼进 WHERE，不接受跨用户 ID；`MarkRead` 用 `user_ulid = ? AND notification_ulid IN ?` 一次更新。
- `DeleteByUser` 在账号删除时清空该用户全部通知；`UserAdminService.Delete` 调用失败只 `Warn`。
- 所有写入方都走 `notify` 包装：失败只 `pkg.SLogger().Warnw`，绝不影响主链路（改密、建号、索引、工作流推进）。
- 前端 `store/modules/notification.ts` 维护未读数，`layout/components/NotificationBell.vue` 挂载时刷新并 `setInterval` 每 60000ms 轮询一次。

### 取舍

用「落库 + 轮询」而不是推送，省掉长连接与网关改造，天然支持离线用户与历史回看；代价是未读数延迟上限等于轮询间隔（60 秒），且每次轮询要跑一次 `COUNT`。通知正文在写入时截断并快照（存文本不存模板 ID），因此历史通知不会随后续文案调整而变化。没有「系统公告」的管理入口，`system` 类型当前只有默认值兜底，没有写入点。

## 7. 任务中心

### 职责

异步任务的留痕与运维入口。当前唯一任务族是知识库索引：`doc_index`（首次）与 `doc_reindex`（重建）。任务行在投递前创建，保证「消息丢了也能看到一条 queued / failed」。

### 数据与接口

| 接口 | 方法 | 权限码 |
| --- | --- | --- |
| `/api/v1/admin/job/list` | POST | `system:job:manage` |
| `/api/v1/admin/job/stats` | GET | 同上 |
| `/api/v1/admin/job/retry` | POST | 同上 |

`jobs` 列：`job_type_code`、`payload_json`（`{"doc_ulid": "DOC_..."}`）、`job_status_code`、`retry_count`、`error_message`(512)。状态常量 `JobStatusQueued` / `Running` / `Success` / `Failed` 四个都在，但写入方只写 `queued`（投递与重试）、`success`、`failed`——没有 `running` 的写入点。

### 实现要点

- `KnowledgeService.enqueueIndexJob`：先建 `queued` 任务行，再 `mqRepo.PublishIndexJob`；投递失败把任务置 `failed` 并返回 `ERR_STORAGE`。
- `KnowledgeWorker.Run`：启动 `ensureManticoreSchema`，结构升级时 `rebuildManticoreIndex` 从 PostgreSQL 回灌；随后阻塞消费，中断按 `consumeReconnectInterval = 5s` 重连，`ctx` 取消优雅退出。
- `handleIndexJob`：`GetPendingByDoc`（`payload_json LIKE` + 状态 `queued` / `running`）找回任务行 → 文档置 `indexing` → 内部重试至多 `maxIndexRetryCount = 3` 次，退避 1s / 2s / 3s → 成功置 `success` 并发通知，全部失败置 `failed` 并回写 `error_message`，随后 ack（毒消息不重投）。文档已删除的滞留消息直接 ack 并置 `failed`。
- `JobService.ListPage`：解析载荷批量取 `doc_name`，避免 N+1；`Stats` 用 `CountByStatus` 的 `GROUP BY job_status_code`；`Retry` 只接受 `failed`，校验载荷与文档存在后把任务重置为 `queued`、`retry_count = 0`、文档重置为 `pending`，再 `PublishIndexJob`；投递失败回写 `failed` 并返回 `ERR_STORAGE`。

### 取舍

任务行先于投递创建，比纯 MQ 语义更可运维；重试放在 worker 内部而不是让队列重投，避免毒消息在队列里打转，代价是队列层面看不到投递次数，重试次数只体现在 `retry_count`。把 Manticore 索引当可重建副本（索引失败只降级关键词通道，不阻断文档状态机），是这条链路最重要的取舍：权威数据永远在 PostgreSQL 与 MinIO。没有超时回收器，worker 在索引中途崩溃会留下 `queued` 任务与 `indexing` 文档，两种中间态都需要人工改状态或重新上传。

## 8. 模块间依赖

调用方向见下表（箭头表示「调用 / 依赖」，不表示数据流向）：

| 依赖 | 说明 |
| --- | --- |
| 认证 → 用户 / 角色 / 登录日志 / 通知 | `AuthService` 持有 `UserRepo`、`RoleRepo`、`LoginLogService`、`NotificationService`，登录成功后补角色编码，改密后发通知 |
| 认证 → 令牌吊销 | `AuthService.Logout` 调 `pkg.TokenStore`（`repo.TokenRepo` 实现） |
| 鉴权中间件 → 用户 / 令牌 | `AuthMiddleware` 依赖 `UserStateChecker` 闭包（`cmd/server/main.go` 内查 `users` 得 `active` 与 `pwd_epoch`）与 `TokenStore` |
| 权限中间件 → 角色 | `RequirePermMiddleware` 只依赖 `pkg.PermChecker` 接口，`RoleService.HasPerm` 实现，逐请求查库 |
| 菜单 → 角色 | `MenuService.Nav` 调 `RoleService.PermCodesOfUser` 取权限并集 |
| 角色 → 菜单仓储 | `RoleService.knownPermCodes` 读 `menuRepo.ListAll` 校验权限码已登记；反向 `MenuService.Save` / `Delete` 调 `RoleService.PrunePermCode`，因此依赖是单向的 `MenuService → RoleService → MenuRepo`，没有服务层环 |
| 用户管理 → 角色 / 通知 / 模型授权 | `Create` / `Update` 调 `ReplaceUserRoles`；`Delete` 级联清角色挂载、模型直授与通知 |
| 角色 → 模型授权 | `RoleService.Delete` 调 `providerRepo.DeleteRoleGrantsByRole` 清理该角色的模型授权 |
| 审计 → 用户 / 登录日志 / 配置 | `AuditService.Record` 用 `UserRepo` 补登录名；`Purge` 同时清 Manticore 与 `LoginLogRepo`；留存参数读 `SettingRepo` |
| 审计中间件 → 审计服务 | `pkg.AuditRecorder` 接口，`AuditService` 实现，`main.go` 注入 |
| 业务服务 → 审计 | `ChatService`、`WorkflowService`、`BootstrapService` 通过 `SetAuditRecorder` 显式注入，后台链路才有 `ai_call` 与 `workflow_step` span |
| 任务中心 → 知识库 / 队列 | `JobService` 依赖 `KnowledgeRepo`（文档名与状态）与 `MQRepo`（重投）；`KnowledgeService` 建任务行 |
| 通知 ← 索引 worker / 工作流 | `KnowledgeWorker.notifyOwner` 按文档所属项目的 `user_ulid` 发送；工作流按 `run.user_ulid` 发送 |
| 配置 → 检索 / 审计 | `resolveRAGTopK` 与 `AuditService.retentionDays` / `purgeHour` 都走 `SettingRepo.GetByKey`，读失败各自回落默认值 |

三条贯穿平台层的约定：

1. **归属校验统一在 service 层**：`mustOwnProject`（项目）、`mustOwnVolume`、`mustOwnChapter`、`mustOwnDoc`、`mustOwnSession`、`mustOwnRun` 都在拿到实体后比对 `user_ulid`，不存在返回 404、非本人返回 403；提示词例外，`mustProjectAccess` 只校验项目存在（协作场景），通知与登录日志按 `user_ulid` 隔离。
2. **管理接口按权限码收口**：`router.go` 里每个管理分组各自 `Use(pkg.RequirePermMiddleware(deps.PermChecker, <code>))`，读接口（导航、配置列表、通知、个人中心）只要求登录，写接口一律带权限码。
3. **降级边界按能力划分**：通知、审计、登录日志、令牌黑名单查询失败只告警并继续；而 MinIO 读写、队列投递、审计全文表结构不可用时，各自能力域返回 `ERR_STORAGE` 或整体降级（审计写入丢弃）。
