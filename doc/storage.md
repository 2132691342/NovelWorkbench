# 存储运行时

非关系存储的结构与键空间、启动装配与播种顺序、事务边界与跨存储一致性、索引与查询约束、迁移与备份恢复。
表的字段与枚举见 [database.md](database.md)。

## 1. 非关系存储

### 1.1 MinIO

| 项 | 值 |
| --- | --- |
| 桶名 | `novelworkbench`（配置 `minio.bucket`，`NW_MINIO_BUCKET` 可覆盖） |
| 桶初始化 | `infra.NewMinIO` 用 5s 超时 `BucketExists`，不存在则 `MakeBucket`；客户端构造成功后 `main.go` 再做一次 `BucketExists` 健康检查，失败只告警 |
| 对象键 | 文档 ULID（`DOC_…`），与 `knowledge_documents.object_key` 相等 |
| 上传 Content-Type | 固定 `application/octet-stream`（原文按类型在读取侧决定响应头） |
| 仓储 | `repo.ObjectRepo`：`PutObject`、`GetObject`、`RemoveObject`（不存在视为成功）、`ListObjectKeys`（孤儿对账用） |

上传顺序（`KnowledgeService.Upload`）：项目归属校验 → 扩展名白名单（`docTypeOfFileName`）→ 大小上限（`app.upload_max_mb`）→ `PutObject` 写原文（失败抛 `ERR_STORAGE`）→ 插入 `knowledge_documents`（`doc_status_code='pending'`，失败则 `RemoveObject` 回滚并告警）→ `enqueueIndexJob`（先插 `jobs` 行 `queued`，再投 RabbitMQ；投递失败把任务置 `failed` 并返回 `ERR_STORAGE`，`Upload` 再把文档置 `failed`）。

删除顺序（`KnowledgeService.Delete`）：查文档（不存在直接成功）→ 归属校验 → `RemoveObject`（失败即中断，抛 `ERR_STORAGE`）→ 删 Manticore 行（失败只告警）→ 事务内删 `knowledge_chunks` 与 `knowledge_documents`。

### 1.2 Manticore

`infra.ManticoreClient` 走 HTTP SQL：`POST {base_url}/sql?mode=raw`，表单字段 `query`，客户端超时 5s。`Exec` 返回原始响应体，`Query` 解析 `data` 数组，`ExecWrite` 只判成功；响应里的语句级 `error` 视为失败。

**切片表 `nw_chunks`**（配置 `manticore.table_chunks`，空值回落 `nw_chunks`）：

```sql
CREATE TABLE IF NOT EXISTS nw_chunks(
  chunk_ulid string,
  doc_ulid string,
  project_ulid string,
  chunk_text text
) charset_table='non_cjk,0..9,A..Z->a..z,a..z' ngram_len='1' ngram_chars='cjk'
```

`ngram_len='1'` + `ngram_chars='cjk'` 让中文按单字切分，`charset_table` 做非 CJK 小写映射。结构由 `service/knowledge_manticore.go` 的 `ensureManticoreSchema` 管理：建表 → `SHOW CREATE TABLE`，结果不含 `ngram_len` 时 `DROP TABLE` 重建并返回 `true`，由 `KnowledgeWorker.Run` 触发 `rebuildManticoreIndex` 从 PG 全量回灌（读 `ListAllChunksForIndex`，按文档分组调 `syncManticoreChunks`）。

单文档同步 `syncManticoreChunks` 是「先删后插」：`DELETE FROM nw_chunks WHERE doc_ulid = '<DOC_…>'` 后逐条 `INSERT`。检索 `queryManticoreHits`：

```sql
SELECT chunk_ulid, WEIGHT() AS score FROM nw_chunks
WHERE MATCH('@chunk_text <expr>') AND project_ulid = '<PRJ_…>'
  [AND doc_ulid IN (<doc list>)]
ORDER BY score DESC LIMIT <topK>
```

`expr` 在 `term` 通道是逐词加引号后用 ` | ` 连接的 OR 表达式，在 `phrase` 通道是整串加引号。命中只取 `chunk_ulid` 与得分，再按 ULID 回表 `knowledge_chunks` 联 `knowledge_documents` 取文档名。`hybrid` 模式对 term / phrase 两路做 RRF 融合（`score = Σ 1/(60+rank)`，常量 `rrfRankConstant`），再交默认模型重排（8s 超时，重排失败 fail-open 保留原顺序）。

字符串转义统一走 `escapeManticoreString`（`\` → `\\`、`'` → `\'`、`"` → `\"`）。

**审计表 `nw_audit`**（配置 `manticore.table_audit`，空值回落 `nw_audit`）。列定义唯一事实源是 `repo/audit_schema_repo.go` 的 `auditColumnSpecList`，共 30 列（列名与类型见 [database.md](database.md) 3.9）。

```sql
CREATE TABLE IF NOT EXISTS nw_audit(`audit_ulid` string, `log_level_code` string, … , `created_at_ts` bigint)
  charset_table='non_cjk,0..9,A..Z->a..z,a..z' ngram_len='1' ngram_chars='cjk'
```

- **保留字转义**：`model_name` 是 Manticore 25.0 的保留字，裸写会让 `CREATE TABLE` / `ALTER TABLE ADD COLUMN` / `INSERT` 报 `P03: syntax error, unexpected MODEL_NAME`。因此所有标识符都过 `quoteIdent`（反引号包裹，内部反引号双写）：DDL 列定义、补列、INSERT 列清单、SELECT 列、WHERE 过滤列、`GROUP BY`、`ORDER BY` 一视同仁。唯一的例外是全文匹配语法 `MATCH('@search_text …')` 里的字段引用，它走 Manticore 的 `@field` 语法而非标识符。读取侧不变：返回的行 map 用不带反引号的列名。
- **列与值同序**：`auditInsertColumns`、`auditInsertPlaceholders` 都由 `auditColumnSpecList` 派生，列值与列清单的错位由启动迁移与集成验证兜住，不单设用例。
- **补列**：`EnsureSchema` 建表后调 `ensureColumns`，按 `auditAddedColumnNames`（`span_type_code`、`parent_span_code`、`action_name`、`model_name`、`token_count`、四个 `*_flag`）逐列 `ALTER TABLE ADD COLUMN`，报 duplicate/exists 时跳过，老部署无需重建索引。
- **退化自愈**：若建表失败后 INSERT 触发了 Manticore 自动建表，全部列会变成 `text`（stored field），此时按 `span_type_code` / `log_level_code` 过滤会报 `filters are supported only on attributes`。`rebuildIfDegraded` 用 `DESC` 检查 `auditFilterCriticalColumnSet` 里的 8 个核心列，发现退化为 `text` 就 `DROP` + 重建并记 `Errorw("检测到审计表结构退化，已重建")`，**该动作丢弃全部历史审计**。用「核心列」而非任意列作为触发条件，避免个别列误报导致误删。
- **写入**：`AuditRepo.Create` 在 `manticore == nil` 时返回错误（中间件只告警）；`created_at_ts` 取 `CreatedAt.UnixMilli()`，零值时用当前时间；四个派生标记与 `search_text` 在写入时算好。
- **查询约束**：Manticore 只支持一个 `MATCH`，因此 `keyword_text` 与 `action_code` 合并成一次 `@search_text` 全文匹配（同时给出即「都要命中」）；其余过滤走 attribute 等值比较。时间范围优先用 `time_from` / `time_to`（RFC3339），缺失时回落 `date_from` / `date_to`（按本地时区换算成当日 00:00:00.000 与 23:59:59.999 的毫秒）。无条件时用 `created_at_ts > 0` 兜底。列表按 `created_at_ts DESC` 分页，详情与链路明细额外取 `request_body` / `resp_body`。
- **链路聚合**：`audit_trace_repo.go` 用 `GROUP BY trace_id` 生成链路摘要（`ORDER BY end_ts DESC LIMIT/OFFSET`），统计接口复用同一条语句在内存里求平均（Manticore 不支持带聚合子查询的 FROM），慢链路用 `HAVING total_ms > 5000 LIMIT 1000`，统计取样上限 `auditStatsTraceLimit = 5000` 条链路。链路明细按 `trace_id IN (…)` + `created_at_ts ASC` 取，服务层上限 `auditTraceSpanLimit = 600` 个 span。

### 1.3 Redis

两类键，均为易失缓存，整体丢弃后可由业务重建：

| 键格式 | 值 | TTL | 语义 |
| --- | --- | --- | --- |
| `nw:token:blacklist:<sha256hex(token)>` | `"1"` | 令牌剩余有效期（`expires_at - issued_at`） | 登出拉黑。写入点 `AuthService.Logout` → `TokenRepo.Revoke`；`IsRevoked` 用 `EXISTS`，Redis 异常时返回 false（视为未吊销） |
| `nw:idempotency:<sha256hex(user ‖ path ‖ key)>` | `IdempotencyRecord` JSON（`state_code` / `body_hash` / `http_status` / `header_map` / `body_text`） | 86400 秒（`main.go` 传入的 ttl） | 写请求幂等。首请求 `SET NX` 写 `processing`，2xx 后 `SET XX` 覆盖 `done`，非 2xx 用 `DEL` 释放；Redis 不可用时放行 |

键都以 SHA-256 十六进制定长，避免超长键与明文令牌落库。

### 1.4 RabbitMQ

| 项 | 值 |
| --- | --- |
| 队列名 | `nw_doc_index`（配置 `rabbitmq.queue_doc_index`） |
| 声明 | `QueueDeclare(name, durable=true, autoDelete=false, exclusive=false, noWait=false)`；投递、消费、健康探测前各声明一次（幂等） |
| 投递 | `PublishWithContext`，默认交换机 `""`，`DeliveryMode=Persistent`，`ContentType=application/json` |
| 消息体 | `{"doc_ulid":"DOC_…"}`（`domain.KnowledgeIndexJobDTO`） |

`MQRepo.ConsumeIndexJobs` 的确认语义：

| 情况 | 动作 |
| --- | --- |
| 载荷 JSON 非法 | `Nack(false, false)`，丢弃 |
| handler 返回 nil（成功，或已在内部把任务与文档落库为失败） | `Ack(false)` |
| handler 返回 error（查询异常、关停中断） | `Nack(false, true)`，重投 |
| 通道关闭或 ctx 取消 | 消费循环退出 |

`KnowledgeWorker.Run` 在消费循环中断后按 `consumeReconnectInterval = 5s` 重连。`handleIndexJob` 对单文档最多尝试 `maxIndexRetryCount = 3` 次重试（首次 + 3 次，退避 `attempt` 秒）；最终失败写入 `jobs` 与 `knowledge_documents` 的失败信息，向项目主人发 `task` 通知，然后返回 nil（不重投毒消息）。

## 2. 启动装配与播种顺序

`cmd/server/main.go` 的顺序：加载配置 → Postgres → 注册审计字段回调 → 模型生态去重 → `AutoMigrate` 主批 → `AutoMigrate` 模型生态批（失败则去重后重试一次）→ 再跑一次去重 → 清理下线表列 → Redis / RabbitMQ / MinIO / Manticore（失败降级）→ JWT 签名器 → 仓储与服务装配 → 供应商播种 → 内置资产与配置播种 → 审计表结构初始化 → 后台任务 → 路由 → 监听。

下线清理（迁移后、播种前执行，`HasTable` / `HasColumn` 先判存，失败只告警）：删表 `audit_logs`；删 `chat_sessions.summary_text`、`chat_sessions.compact_at`；删表 `skills`、`skill_references`、`prompt_profiles`、`slash_commands`；删列 `chat_messages.skill_code`、`chat_messages.ref_message_json`、`chat_messages.ref_prompt_json`。

播种按下列顺序执行，全部幂等（按业务键查缺补插），重复启动不产生重复行：

| # | 动作 | 触发条件 | 失败策略 |
| --- | --- | --- | --- |
| 1 | `ModelProviderService.SeedDefault`：播种默认供应商与默认模型 | 配置了 `ai.base_url` 与 `ai.chat_model`，且按名称或 BaseURL 查不到同名/同网关行 | 告警，继续启动 |
| 2 | `ModelProviderService.MigrateLegacyModels`：把仍带旧列 `chat_model_name` 且无目录行的供应商补成目录行 | 存在旧列且该供应商无目录行 | 告警，继续启动 |
| 3 | `ToolService.SeedDefaults`：7 个内置工具 | 按 `tool_code` 查缺补插；清单外的旧内置工具删除 | `os.Exit(1)` |
| 4 | `PromptService.SeedDefaults`：22 条内置任务提示词 | 先删清单外的旧内置行；按 `(global, "", prompt_code)` 查行，不存在插入；`customized_flag` 或指纹一致跳过，否则覆盖正文并写新指纹 | `os.Exit(1)` |
| 5 | `WorkflowService.SeedDefaults`：3 个内置模板 | 按 `template_code` 查缺补插；步骤 JSON / 名称 / 说明变化时覆盖 | `os.Exit(1)` |
| 6 | `SettingService.SeedDefaults`：15 个默认配置（4 项运行参数 + 11 项工艺规则） | 按 `setting_key` 查缺补插；已存在只同步 `setting_desc` | `os.Exit(1)` |
| 7 | `MenuService.SeedDefaults`：30 行内置菜单 | 按 `menu_code` 查缺补插，父级编码先解析；已存在则同步内置字段 | `os.Exit(1)` |
| 8 | `RoleService.SeedDefaults`：内置角色并修正权限 | 按 `role_code` 查缺补插；`admin` 固定 `*`，其他内置角色剔除 `*` 与未登记编码（依赖上一步先登记完权限码，顺序不可颠倒） | `os.Exit(1)` |
| 9 | `UserAdminService.BootstrapAdmin`：引导管理员 | `users` 为空 | `os.Exit(1)` |
| 10 | `AuditService.EnsureSchema`：建审计表、补列、退化自愈 | 每次启动 | 告警，审计写入降级 |
| 11 | `KnowledgeWorker.Run` 内的 `ensureManticoreSchema` + 孤儿对账 | 每次启动 | 告警，keyword 通道降级 |

播种内容：

| 对象 | 内容 |
| --- | --- |
| 供应商 | 名称「默认模型网关」，`enabled_flag=true`，`last_test_status_code='untested'`，API Key 以 JWT 密钥派生材料做 AES-256-GCM 封存 |
| 默认模型 | 取 `ai.chat_model`，`default_flag=true`，`model_label` 回填模型名，播种后授权给全部内置角色 |
| 内置提示词 | 9 个流程域共 22 条：`market`（`topic_eval`、`book_package`）、`plan`（`outline`、`chapter_plan`）、`character`（`character_card`、`world_rule`）、`draft`（`chapter`、`continue`）、`revise`（`polish`、`deai`）、`check`（`review`、`summary`）、`deconstruct`（`deconstruct_chapter`、`deconstruct_opening`）、`breakdown`（`breakdown_character`、`breakdown_structure`、`breakdown_style`、`breakdown_craft`、`breakdown_worldview`、`breakdown_overall`）、`adapt`（`to_short_drama`、`to_storyboard`）；`scope_code='global'`、`prompt_kind_code='command'`、`builtin_flag=true`、`enabled_flag=true`，`asset_hash_text` 为出厂指纹 |
| 内置工具 | `chapter_check`、`deai_scan`、`chapter_digest`、`character_scan`、`foreshadow_scan`、`lore_lookup`、`entity_extract`；`tool_type_code='builtin'`，带 `param_schema_json` 参数声明 |
| 内置模板 | `chapter_draft`（8 步）、`chapter_polish`（6 步）、`chapter_deai`（5 步），三个模板末尾均带「实体抽取」步骤；步骤定义见 `service/workflow_template.go` |
| 应用配置 | 4 项运行参数（`rag_top_k=6`、`daily_word_goal=2000`、`audit_retention_days=30`、`audit_purge_hour=3`）与 11 项工艺规则阈值（`craft_rule_*`，默认值来自 `ai/check/craft_rules.go`，可被 `configs/craft_rules.json` 与设置页覆盖）；键为白名单，值须为整数并落在 `settingRangeMap` 区间 |
| 内置角色 | `admin`（`perm_codes_json=["*"]`）、`user`（`[]`），`builtin_flag=true`，已存在不覆盖 |
| 内置菜单 | 3 个分组（创作 / AI 资产 / 系统）+ 26 个页面（含「拆书与创作资产」）+ 1 个动作（`action_model_write`），共 30 行；`character`、`lore`、`knowledge`、`notes`、`profile` 标记 `HiddenFlag`，仍注册路由但不进导航 |
| 管理员 | 登录名 `admin`，邮箱 `admin@novelworkbench.local`，密码取 `app.admin_password`（缺省 `Admin@123456`），挂 `admin` 角色 |

后台协程在监听前启动：`go auditService.RunRetentionJob(ctx)`（启动先清一次，之后每日 `audit_purge_hour` 整点执行）、`go workflowService.RecoverInterrupted(ctx)`（把上次停机时仍在 `running` 的运行退回队列）、`go breakdownService.RecoverInterrupted(ctx)`（把中断的拆书运行退回队列并续跑）、知识库索引 worker。

## 3. 事务与一致性

事务封装统一为 `repo.WithTx(db, fn)`（`repo/tx.go`，即 `db.Transaction`，`fn` 返回错误自动回滚）。仓储层另有三处自建事务：`ChatRepo.DeleteSessionWithMessages`、`RoleRepo.ReplaceUserRoles`、`ModelProviderRepo.ReplaceGrants`。

### 3.1 单事务覆盖的操作

| 操作 | 事务内覆盖 | 位置 |
| --- | --- | --- |
| 项目删除 | 工作流运行与步骤 → 章节快照 → 章节 → 卷 → 角色关系与角色 → 设定 → 大纲节点与场景卡 → 连续性三类 → 正文实体提及 → 拆书运行与章节明细 → 会话与消息 → 知识切片 → 知识文档 → 字数统计 → 项目行 | `ProjectService.Delete` |
| 卷删除 | 汇总卷内字数 → 章节快照 → 章节 → 卷 → 项目字数回补 | `VolumeService.Delete` |
| 章节更新 | 章节字段 + 项目累计字数增减 + 当日字数统计 | `ChapterService.Update` |
| 章节删除 | 章节快照 → 实体提及 → 章节 → 项目字数回补 | `ChapterService.Delete` |
| 快照回滚 | 自动留档 → 章节正文与字数更新 → 项目字数增减 | `ChapterService.SnapshotRestore` |
| 角色删除 | 关系边 → 角色卡 | `CharacterService.Delete` |
| 知识文档删除 | 切片行 → 文档行（MinIO 与 Manticore 在事务外，见 3.3） | `KnowledgeService.Delete` |
| 切片重建 | 删该文档既有切片 → 逐条插入新切片 | `KnowledgeWorker.indexDocument` |
| AI 回复落库 | assistant 消息 → 当日 AI 字数统计 | `ChatService.Send` |
| 用户角色覆盖 | 清空用户全部关联 → 逐条插入 | `RoleRepo.ReplaceUserRoles` |
| 模型授权覆盖 | 清空该模型全部授权 → 逐条插入 | `ModelProviderRepo.ReplaceGrants` |
| 会话删除 | 消息 → 会话 | `ChatRepo.DeleteSessionWithMessages` |
| 工作流定稿入库 | 章节快照留档 → 章节正文与字数 → 项目字数增减 → 章节摘要写入 → 运行状态推进 | `WorkflowService` 的 `apply` 步骤 |
| AI 开书落库 | 项目 → 卷 → 章节 → 角色 → 设定 → 两级大纲节点 | `BootstrapService.Apply` |

字数账目由 `applyWordDelta` 在事务内做两件事：`ProjectRepo.AdjustTotalWordCount` 用 `total_word_count = total_word_count + ?` 表达式增减，避免读改写覆盖；`ProjectRepo.UpsertWordDelta` 先查后写累加当日 `word_delta`。

### 3.2 级联范围

无数据库级联（无 `ON DELETE CASCADE`），全部由服务层显式先子后父删除。项目删除的覆盖表：`workflow_steps`、`workflow_runs`、`chapter_snapshots`、`chapters`、`volumes`、`character_relations`、`characters`、`lore_settings`、`outline_nodes`、`detailed_scenes`、`temporal_facts`、`foreshadow_hooks`、`chapter_summaries`、`entity_mentions`、`breakdown_chapters`、`breakdown_runs`、`chat_messages`、`chat_sessions`、`knowledge_chunks`、`knowledge_documents`、`word_count_stats`、`projects`。`craft_assets` 不随项目删除（资产跨项目复用，来源项目字段是快照）。

项目删除后仍保留的行：`jobs`（任务留痕）、`login_logs`（日志只增不删）、Manticore `nw_audit`（按留存天数清理）。其余表为全局数据，与项目无归属关系：`users`、`roles`、`user_roles`、`menus`、`app_settings`、`prompts`（全局行）、`tools`、`workflow_templates`、`model_*` 五张、`notifications`（按用户清理）。

用户删除由 `UserAdminService.Delete` 依次清理 `user_roles`、`model_user_grants`、`notifications`（失败只告警），最后删 `users` 行。

### 3.3 跨存储写操作

这些操作无法纳入同一数据库事务，靠应用层编排与告警降级：

| 操作 | 顺序 | 失败后果 |
| --- | --- | --- |
| 知识库上传 | MinIO 写 → PG 文档行 → PG 任务行 → RabbitMQ 投递 | PG 行失败回滚删 MinIO 对象；投递失败把文档与任务置 `failed` |
| 知识库删除 | MinIO 删原文 → Manticore 删行 → PG 事务 | MinIO 失败即中断；Manticore 失败只告警，索引残留 |
| 索引同步 | PG 切片事务 → Manticore 先删后插 → 回写文档状态 | Manticore 失败只告警，keyword 通道降级，文档仍置 `indexed` |
| 项目删除的外部清理 | PG 事务提交后 → 逐文档删 MinIO 对象 → 删 Manticore 行 | 失败只告警，PG 一致性已保证 |
| 用户删除 | 删角色关联 → 删模型直授 → 删通知（失败只告警）→ 删用户行 | 通知清理失败会残留通知 |
| 模型用量统计 | 内存缓冲累加 → 每 5s `Flush` 批量 upsert | 落库失败丢弃该批（只告警），统计可能少计 |

`ModelUsageService` 是唯一的最终一致路径：`RecordUsage` 只写内存缓冲（`pending` map，按 `日期|供应商|模型|调用类型` 聚合），`flushLoop` 每 `usageFlushInterval = 5s` 批量写库，`ctx` 取消时再 `Flush` 一次。

### 3.4 幂等键语义

| 层面 | 语义 |
| --- | --- |
| HTTP 写请求 | 请求头 `Idempotency-Key` + 用户 + 路径 组成 Redis 键；同键同体在 `done` 状态重放首响应并带 `Idempotent-Replay: true`；同键异体返回 `ERR_INVALID_PARAM`；同键仍在 `processing` 返回 `ERR_CONFLICT`；只有 2xx 才缓存 |
| 删除接口 | 「目标已不存在 = 删除成功」：项目、卷、章节、角色、关系、设定、大纲节点与场景、知识文档、会话、提示词、工具、角色、菜单、模型供应商与目录、用户在查不到目标时直接返回 `SUCCESS`；越权仍返回 `ERR_FORBIDDEN` |
| 索引任务 | `Reindex` 只接受 `indexed` / `failed` 文档，先把文档置 `pending` 再重投；切片重建是「先删后插」，重复执行结果一致 |
| 内容哈希 | `knowledge_chunks.content_hash` 命中时复用旧 `chunk_ulid`，同一片段在重建前后保持同一 ID |
| 播种 | 全部按业务键（编码 / 键名 / 供应商名或 BaseURL）查缺补插 |

## 4. 索引与查询约束

| 约束 | 说明 |
| --- | --- |
| 无外键 | 所有 DO 没有 `foreignKey` 标签，`AutoMigrate` 不生成 `FOREIGN KEY` |
| 无软删除 | 无 `gorm.DeletedAt`，删除均为物理 `DELETE` |
| 数据库唯一约束 10 处 | `users.user_name`、`users.user_email`、`roles.role_code`、`menus.menu_code`、`app_settings.setting_key`、`tools.tool_code`、`workflow_templates.template_code`、`uk_model_provider_name`、`uk_model_catalog_provider_name`（`provider_ulid` + `model_name`）、`uk_mus_dim`（四列组合） |
| 服务层唯一语义 | `menus.perm_code`（`CountByPermCode`）、`model_catalogs.default_flag`（`ClearDefaultModel` 后置位）、`prompts` 的 `(scope_code, project_ulid, prompt_code)`、`chapter_summaries` 的 `(project_ulid, chapter_ulid)`、`word_count_stats` 的 `(project_ulid, stat_date)`（均先查后写） |
| 归属校验在服务层 | `mustOwnProject` / `mustOwnChapter` / `mustOwnDoc` / `mustOwnSession` 比对 `projects.user_ulid`，不是数据库约束 |
| 索引名保留推导原样 | `ULIDNamingStrategy` 只改列名，索引名仍是 `idx_<table>_<field>_ul_id` |
| 分页 | `PageREQ.Normalize`：`page_num < 1` 归一为 1；`page_size` 缺省 20、`<=0` 或 `>100` 归一为 20 |
| 排序约定 | 时间倒序用于日志/任务/通知/项目/会话；`sort_order ASC, created_at ASC` 用于菜单/设定/提示词/工具；`chapter_order ASC`、`volume_order ASC`、`chunk_index ASC`（配合 `doc_ulid ASC`）、`sort_order ASC, outline_ulid ASC`、`sort_order ASC, scene_ulid ASC` |
| 聚合在 SQL 内 | `model_usage_stats` 的按日/按供应商/按模型聚合由 `ModelUsageRepo` 的 `GROUP BY` 完成，缺日由服务层补零；`word_count_stats` 的区间汇总由 `StatsRepo` 完成 |
| 大文本不建索引 | `content_text`、`chunk_text`、`prompt_text`、`request_body`、`resp_body` 等 `text` 列不建索引，正文检索依赖 Manticore |
| 排序号来源 | 章节取项目内 `MAX(chapter_order)+1`；卷在请求值 ≤ 0 时取项目内最大值 +1；大纲节点与场景在请求值为 0 时取同级最大值 +1 |
| 孤儿对账 | `KnowledgeWorker.ReconcileKnowledgeOrphans` 启动时清三类孤儿：文档行已删的 PG 切片、`doc_ulid` 不在文档表的 Manticore 行、对象键不在 `object_key` 的 MinIO 对象 |

## 5. 迁移策略

- 唯一结构迁移入口是 `cmd/server/main.go` 的 `db.AutoMigrate(...)`：主批 31 个 DO 一次调用，模型生态 5 个 DO 单独一批。仓库内没有 `.sql` 文件，也没有 migrations 目录。
- 模型生态批单独迁移的原因是唯一索引对存量重复行零容忍：首次失败时先 `dedupeModelEcosystem`（`service.DedupeModelCatalogs`）去重再重试一次，仍失败才 `os.Exit(1)`。去重在迁移前、重试前、迁移后各跑一次（幂等，老库表还不存在时函数内部直接跳过）。
- `AutoMigrate` 语义：表不存在则建表，已存在则补缺失的列与索引；不做破坏性变更（不删列、不改列类型、不删索引）。删除字段或调整列宽必须手工执行 DDL。
- 已被取代的结构在启动期显式清理（见第 2 节），清理前先 `HasTable` / `HasColumn` 判存，失败只告警不阻断启动。
- 数据层幂等补丁在启动期以业务键判空执行：`SeedDefault`、`MigrateLegacyModels`、四个 `SeedDefaults`、`BootstrapAdmin`。
- Manticore 两侧结构各自自管：`ensureManticoreSchema`（切片表，缺 `ngram_len` 时 drop 重建并回灌）与 `AuditRepo.EnsureSchema`（审计表，补列 + 退化重建）。这是唯一支持的结构变更路径。
- Redis 与 RabbitMQ 无结构迁移：键按 TTL 自然过期，队列在每次投递/消费/探测前 `QueueDeclare` 幂等声明。

## 6. 备份与恢复

| 数据 | 备份对象 | 恢复要点 |
| --- | --- | --- |
| PostgreSQL | 整库逻辑备份（如 `pg_dump`） | 恢复后启动服务：`AutoMigrate` 补齐缺失表/列/索引，下线清理删遗留结构，播种补回内置角色、菜单、配置、提示词、工具、模板与管理员 |
| MinIO | 桶 `novelworkbench` | 对象键即文档 ULID，与 `knowledge_documents.object_key` 一一对应；缺对象时 `GetContent` 返回 `ERR_STORAGE`，索引任务读原文失败会把文档置 `failed` |
| Manticore | 无需备份 | 索引是投影。恢复 PG 后重启：`nw_chunks` 结构正常则不会自动回灌，需要时先 drop 表再启动，或对每个文档调 `Reindex` 重投；`nw_audit` 的历史审计无投影来源，**丢失不可恢复** |
| Redis | 无需备份 | 只存令牌黑名单与幂等记录：黑名单丢失后已签发令牌在有效期内（默认 168 小时）仍可用；幂等记录丢失只是失去去重 |
| RabbitMQ | 无需备份 | 仅传输通道；队列 durable、消息 persistent，未消费消息重启后重投；丢失的任务可用 `Reindex` 或任务中心 `retry` 重新投递 |

恢复顺序：PostgreSQL → MinIO → 重启服务（触发 AutoMigrate、下线清理、播种、Manticore 建表与孤儿对账）→ 按需重投知识库索引。
