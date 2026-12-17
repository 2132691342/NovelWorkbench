# 数据模型

存储分工与降级、命名约定、39 张 PostgreSQL 表的字段与索引、审计全文表、枚举取值。
非关系存储的运行时细节、启动播种顺序、事务边界与备份恢复见 [storage.md](storage.md)。

## 1. 存储分工

| 存储 | 承载内容 | 权威级别 | 故障时的行为 |
| --- | --- | --- | --- |
| PostgreSQL | 全部业务主数据、权限、统计、任务留痕 | 权威源 | 启动即退出（`cmd/server/main.go` 中 `infra.NewPostgres` 失败 `os.Exit(1)`） |
| Manticore | 审计全文表 `nw_audit`、知识库切片全文表 `nw_chunks` | 可重建投影 | 审计写入丢弃（`AuditRepo.Create` 在 `manticore == nil` 时返回错误，中间件只告警）；知识检索 keyword 通道报错、hybrid 单通道失败降级；服务继续运行 |
| MinIO | 知识库文档原文 | 文件内容权威源 | 上传/读取返回 `ERR_STORAGE`；服务继续运行 |
| Redis | 登出令牌黑名单、写请求幂等记录 | 易失缓存 | 吊销校验视为未吊销（`TokenRepo.IsRevoked` 出错返回 false），幂等放行；服务继续运行 |
| RabbitMQ | 知识库索引任务投递 | 传输通道 | 投递失败把 `jobs` 与 `knowledge_documents` 置 `failed`；服务继续运行 |

```mermaid
flowchart LR
  SVC[service 层] -->|GORM| PG[(PostgreSQL<br/>39 张表)]
  SVC -->|PutObject/GetObject| MINIO[(MinIO<br/>novelworkbench)]
  SVC -->|HTTP SQL| MC[(Manticore<br/>nw_audit / nw_chunks)]
  REPO[repo 层] -->|SET/EXISTS| REDIS[(Redis<br/>nw:token:blacklist / nw:idempotency)]
  REPO -->|Publish/Consume| MQ[(RabbitMQ<br/>nw_doc_index)]
  MQ --> WORKER[knowledge worker]
  WORKER --> PG
  WORKER --> MC
  WORKER --> MINIO
```

启动期各依赖的失败策略：Postgres 连接、迁移、JWT 签名器构造失败 `os.Exit(1)`；Redis 配置非法（`NewRedis` 返回 nil 客户端）`os.Exit(1)`，探活失败仅告警；RabbitMQ、MinIO、Manticore 失败仅告警。运行状态页（`service/system_status_service.go`）把 `postgres` 标为必需，其余四项为可选：必需项失败记 `down`，可选项失败记 `degraded`。

## 2. 命名约定

| 对象 | 约定 | 示例 |
| --- | --- | --- |
| 表名 | snake_case 复数，由每个 DO 的 `TableName()` 显式返回 | `projects`、`knowledge_chunks`、`lore_settings` |
| 主键 | `<业务>_ulid`，值为前缀 + 26 位大写 ULID（`pkg.NewULID`） | `PRJ_01J...`、`CHP_01J...` |
| 引用列 | `_ulid` 结尾 | `project_ulid`、`chapter_ulid` |
| 状态/枚举列 | 绝大多数以 `_code` 结尾；`projects.project_status`、`chapters.chapter_status`、`chapter_snapshots.snapshot_type` 三个列不带该后缀 | `fact_status_code`、`chapter_status` |
| 计数字段 | `_count` 结尾 | `word_count`、`chunk_count`、`total_token_count` |
| 长文本 | `_text` 结尾，`type:text` | `content_text`、`chunk_text`、`prompt_text` |
| 布尔 | `_flag` 结尾 | `enabled_flag`、`builtin_flag`、`read_flag` |
| 视图时间 | 一律 RFC3339 字符串，由 `pkg.FormatTime` 转换，不落库 | `created_at`、`updated_at` |

GORM 默认把 `XxxULID` 推导成 `xxx_ul_id`。`infra.ULIDNamingStrategy.ColumnName`（`backend/internal/infra/postgres.go`）把以 `_ul_id` 结尾的推导列名改写为 `_ulid`；**索引名仍保留推导原样**，因此 `projects.user_ulid` 上的索引叫 `idx_projects_user_ul_id`，而列名是 `user_ulid`。`ToolCodeJSON`、`PayloadJSON` 等驼峰字段用显式 `column:` 标签钉住列名，避免被拆成 `_j_s_o_n`。

### 2.1 ULID 业务前缀

前缀常量集中在 `domain/common.go`、`domain/continuity.go`、`domain/outline.go`、`domain/workflow.go`。

| 前缀 | 表 / 用途 | 前缀 | 表 / 用途 |
| --- | --- | --- | --- |
| `USR_` | `users` | `PRM_` | `prompts` |
| `PRJ_` | `projects` | `MNU_` | `menus` |
| `VOL_` | `volumes` | `ROL_` | `roles` |
| `CHP_` | `chapters` | `URO_` | `user_roles` |
| `SNP_` | `chapter_snapshots` | `AUD_` | Manticore `nw_audit`（不在 PG） |
| `CHR_` | `characters` | `LGL_` | `login_logs` |
| `RLT_` | `character_relations` | `NTF_` | `notifications` |
| `LOR_` | `lore_settings` | `MPR_` | `model_providers` |
| `OUT_` | `outline_nodes` | `MDL_` | `model_catalogs` |
| `SCN_` | `detailed_scenes` | `MGR_` | `model_role_grants` |
| `FCT_` | `temporal_facts` | `MUG_` | `model_user_grants` |
| `HOK_` | `foreshadow_hooks` | `MUS_` | `model_usage_stats` |
| `CSM_` | `chapter_summaries` | `JOB_` | `jobs` |
| `DOC_` | `knowledge_documents`（同时是 MinIO 对象键） | `SET_` | `app_settings` |
| `CHK_` | `knowledge_chunks` | `WCS_` | `word_count_stats` |
| `SES_` | `chat_sessions` | `WFT_` / `WFR_` / `WFS_` | `workflow_templates` / `workflow_runs` / `workflow_steps` |
| `MSG_` | `chat_messages` | `TRC_` | 工作流链路 ID（不落库） |
| `TOL_` | `tools` | `REQ_` | 请求链路 ID（不落库） |
| `ENT_` | `entity_mentions` | `BKR_` / `BKC_` / `AST_` | `breakdown_runs` / `breakdown_chapters` / `craft_assets` |

### 2.2 列类型与可空性

| Go 类型 / 标签 | PostgreSQL 类型 | 说明 |
| --- | --- | --- |
| `string` + `size:N` | `varchar(N)` | 无 `size` 时退回 `text` |
| `string` + `type:text` | `text` | 长文本 |
| `int`、`int64` | `bigint` | GORM 默认 Size=64 |
| `bool` | `boolean` | |
| `float64` | `decimal` | 无 precision/scale |
| `time.Time` | `timestamptz` | `BaseDO` 的创建/更新时间与各表的 `*_at` |

所有 DO 都没有 `not null` 标签，DDL 中只有主键隐含非空，其余列均可空；`default:` 标签只写入列默认值，不改变可空性。非空语义由请求 `binding` 校验与写入路径保证。

`domain.BaseDO` 为每张表提供 `created_at`（`autoCreateTime`）、`updated_at`（`autoUpdateTime`）、`created_by varchar(40)`、`updated_by varchar(40)`（`default:''`）。操作人由 GORM 回调 `pkg.RegisterActorCallbacks` 填充：`AuthMiddleware` 把登录用户 ULID 放进请求 context，回调挂在 `gorm:create` / `gorm:update` 之前，map 与结构体两种目标都能写入；显式赋值优先，系统任务留空串。

不使用软删除：业务删除是物理 `DELETE`，且 `user_name`、`role_code`、`menu_code`、`tool_code`、`template_code`、`setting_key` 带唯一索引，软删除会让已删行长期占位。

## 3. 表结构

`AutoMigrate` 声明 40 个 DO（主批 35 个 + 模型生态批 5 个）；其中 `AuditLogDO` 的 `audit_logs` 在迁移后立即被 `DropTable` 删除（审计已落 Manticore），因此 PostgreSQL 实际存活 **39 张表**。下表「索引」列给出 GORM 生成的索引名（未写名的唯一约束给出其自定义名）。

### 3.1 用户与权限（4 张）

| 表 | 主键 | 索引 | 关键字段 | 用途 |
| --- | --- | --- | --- | --- |
| `users` | `user_ulid` | `user_name`、`user_email`（唯一）、`user_status_code` | `password_hash varchar(128)`（bcrypt，`json:"-"` 不出参）、`avatar_url`、`remark_text`、`user_status_code default active`、`pwd_epoch bigint default 0`（改密/重置时 +1，令牌内版本落后即失效） | 账号 |
| `roles` | `role_ulid` | `role_code`（唯一） | `role_name`、`remark_text`、`perm_codes_json text`（权限码 JSON 数组，`["*"]` 表示全部）、`builtin_flag` | 角色与权限集合 |
| `user_roles` | `user_role_ulid` | `user_ulid`、`role_ulid` | 仅两列外键值，无唯一约束 | 用户-角色关联，写入统一走 `RoleRepo.ReplaceUserRoles`（事务内先删后插） |
| `menus` | `menu_ulid` | `menu_code`（唯一）、`parent_ulid`、`perm_code`、`scope_code` | `menu_name`、`menu_type_code`、`scope_code`、`route_path`、`component_path`、`icon_code`、`perm_code`（空表示登录即可见）、`visible_flag default true`、`enabled_flag default true`、`sort_order` | 导航树 + 权限码登记处 |

`menus.perm_code` 的全局唯一性由 `MenuService.Save` 调 `MenuRepo.CountByPermCode` 校验，不建数据库唯一索引（允许多行空值）。

### 3.2 创作主数据（7 张）

| 表 | 主键 | 索引 | 关键字段 | 用途 |
| --- | --- | --- | --- | --- |
| `projects` | `project_ulid` | `user_ulid`、`project_status` | `project_name`、`genre_code`、`style_text varchar(1024)`、`synopsis_text varchar(4096)`、`project_status`（创建固定 `draft`）、`total_word_count bigint`、`auto_target_word_count bigint default 2500`、`auto_gate_score bigint default 80`、`auto_review_gate_flag bool default true`、`auto_requirement_text varchar(1000)` | 小说项目；`auto_*` 是一键开跑的默认参数 |
| `volumes` | `volume_ulid` | `project_ulid` | `volume_name`、`volume_order`、`summary_text varchar(2048)` | 分卷 |
| `chapters` | `chapter_ulid` | `project_ulid`、`volume_ulid`、`chapter_order` | `chapter_name`、`chapter_order`（项目内递增）、`content_text text`、`summary_text varchar(2048)`、`word_count bigint`（`pkg.CountWords`，汉字逐字计）、`chapter_status`（创建固定 `draft`） | 章节正文 |
| `chapter_snapshots` | `snapshot_ulid` | `chapter_ulid` | `content_text text`、`snapshot_type`（当前只写 `manual`）、`change_note varchar(256)` | 修改前留档，可回滚 |
| `characters` | `character_ulid` | `project_ulid` | `character_name`、`alias_text`、`role_type_code`、`personality_text varchar(2048)`、`background_text varchar(4096)`、`appearance_text varchar(2048)`、`goal_text varchar(2048)` | 角色卡 |
| `character_relations` | `relation_ulid` | `project_ulid`、`from_character_ulid`、`to_character_ulid` | `relation_type_code varchar(32)`（自由文本）、`relation_note varchar(256)` | 关系边，供关系图 |
| `lore_settings` | `lore_ulid` | `project_ulid`、`lore_type_code` | `lore_name`、`lore_type_code`（`note` 即创作笔记）、`content_text text`、`content_mode_code default rich`、`sort_order` | 世界观设定与笔记共用一张表 |

### 3.3 规划与连续性（5 张）

| 表 | 主键 | 索引 | 关键字段 | 用途 |
| --- | --- | --- | --- | --- |
| `outline_nodes` | `outline_ulid` | `project_ulid`、`parent_outline_ulid`、`node_type_code`、`node_status_code`、`sort_order` | `parent_outline_ulid default ''`（根为空串）、`title_text`、`summary_text varchar(4096)`、`node_status_code`、`sort_order` | 大纲树；`SaveNode` 在 `sort_order=0` 时取同级最大值 +1，`DeleteNode` 在有子节点时返回 `ERR_CONFLICT` |
| `detailed_scenes` | `scene_ulid` | `project_ulid`、`outline_ulid`、`pace_code`、`sort_order` | `character_ulid_list text`（JSON 数组）、`location_text`、`conflict_text text`、`pace_code`、`estimated_words`、`entry_state_text`/`goal_text`/`key_choice_text`/`outcome_text`/`exit_state_text`（均 `text`） | 挂在大纲节点下的场景卡 |
| `temporal_facts` | `fact_ulid` | `project_ulid`、`predicate_code`、`fact_status_code`、`source_chapter_ulid` | `subject_text`、`predicate_code`、`object_text`、`valid_from_chapter_ulid`/`valid_until_chapter_ulid`、`source_quote_text text`、`note_text text` | 带有效区间的连续性事实 |
| `foreshadow_hooks` | `hook_ulid` | `project_ulid`、`hook_status_code`、`setup_chapter_ulid`、`payoff_chapter_ulid`、`importance_code` | `description_text text`、`expected_payoff_text text`、`note_text text` | 伏笔全生命周期跟踪 |
| `chapter_summaries` | `summary_ulid` | `project_ulid`、`chapter_ulid`、`summary_status_code` | `summary_text text`、`source_hash_text varchar(128)`（生成时正文指纹） | 章节摘要；`(project_ulid, chapter_ulid)` 无唯一约束，`ContinuityService.SaveSummary` 先查后写保证一章一条 |

### 3.4 知识库（2 张）

| 表 | 主键 | 索引 | 关键字段 | 用途 |
| --- | --- | --- | --- | --- |
| `knowledge_documents` | `doc_ulid` | `project_ulid`、`doc_status_code` | `doc_name`、`doc_type_code`（`txt`/`md`/`docx`/`pdf`，由扩展名白名单推导）、`object_key varchar(256)`（等于 `doc_ulid`）、`chunk_count bigint`、`total_token_count bigint`、`error_message varchar(512)` | 文档元数据，原文在 MinIO |
| `knowledge_chunks` | `chunk_ulid` | `doc_ulid`、`project_ulid`、`content_hash` | `chunk_index bigint`（文档内升序）、`chunk_text text`、`token_count bigint`、`content_hash varchar(64)`（SHA-256，增量重建时复用 ULID） | 切片，检索命中的回表源 |

### 3.5 对话与 AI 资产（4 张）

| 表 | 主键 | 索引 | 关键字段 | 用途 |
| --- | --- | --- | --- | --- |
| `chat_sessions` | `session_ulid` | `project_ulid`、`user_ulid` | `session_name`（缺省取首条消息前 20 字） | 对话会话 |
| `chat_messages` | `message_ulid` | `session_ulid` | `role_code`、`content_text text`、`reasoning_text text`（推理模型思考过程）、`prompt_code varchar(32)`、`tool_code_json text`、`ref_doc_json`/`ref_chapter_json`/`ref_summary_json`/`ref_character_json`/`ref_lore_json`/`ref_session_json`（均 `text`，ULID 数组）、`token_used_count bigint` | 消息；引用来源与工具调用结果都落这一行 |
| `prompts` | `prompt_ulid` | `prompt_code`、`prompt_kind_code`、`scope_code`、`project_ulid`、`domain_code` | `prompt_name`、`scope_code default global`、`domain_code`（内置资产的流程域）、`category_code`、`prompt_text text`（可含 `{{占位符}}`）、`enabled_flag default true`、`builtin_flag default false`、`asset_hash_text varchar(64)`、`customized_flag default false`、`sort_order` | 提示词资产：内置 22 条任务提示词 + 作者自建 |
| `tools` | `tool_ulid` | `tool_code`（唯一）、`tool_type_code` | `tool_name`、`description_text varchar(256)`（模型可见）、`param_schema_json text`、`enabled_flag default true`、`builtin_flag default false`、`asset_hash_text`、`customized_flag default false`、`sort_order` | 内置 7 个工具，由模型自行决定调用 |

### 3.6 模型生态（5 张）

| 表 | 主键 | 索引 | 关键字段 | 用途 |
| --- | --- | --- | --- | --- |
| `model_providers` | `provider_ulid` | `uk_model_provider_name`（`provider_name` 唯一）、`protocol_code` | `base_url varchar(256)`、`api_key_cipher varchar(512)`（AES-256-GCM）、`enabled_flag default true`、`sort_order`、`last_test_status_code`、`last_test_message varchar(512)`、`last_test_at timestamptz` | 供应商 = 一套网关地址 + 凭据 |
| `model_catalogs` | `model_ulid` | `uk_model_catalog_provider_name`（`provider_ulid` + `model_name`）、`provider_ulid`、`default_flag` | `model_name varchar(128)`、`model_label`、`temperature decimal`、`max_tokens bigint`、`context_window_count bigint`、`enabled_flag default true`、`default_flag default false`（全局唯一默认，由 `ClearDefaultModel` 后置位）、`last_test_*` | 使用与授权的最小单位 |
| `model_role_grants` | `grant_ulid` | `model_ulid`、`role_ulid` | 两列关联值 | 模型 × 角色授权，`ReplaceGrants` 整体覆盖 |
| `model_user_grants` | `grant_ulid` | `model_ulid`、`user_ulid` | 两列关联值 | 模型 × 用户直授；删用户时连带清理 |
| `model_usage_stats` | `usage_stat_ulid` | `uk_mus_dim`（`stat_date` + `provider_ulid` + `model_name` + `call_type_code` 唯一） | `provider_name`（快照）、`call_count`/`success_count`/`fail_count`/`prompt_tokens`/`completion_tokens`/`total_tokens`/`unknown_usage_count`/`latency_ms_sum`（均 `bigint`） | 按日 × 供应商 × 模型 × 调用类型的用量聚合 |

授权判定取「用户直授 ∪ 用户所属角色的授权」，任一命中即放行（`ModelProviderService.ChatSpecOf`）。

### 3.7 平台运维（5 张）

| 表 | 主键 | 索引 | 关键字段 | 用途 |
| --- | --- | --- | --- | --- |
| `jobs` | `job_ulid` | `job_type_code`、`job_status_code` | `payload_json text`（`{"doc_ulid":"DOC_…"}`）、`retry_count bigint`、`error_message varchar(512)` | 索引任务留痕，任务中心数据源 |
| `app_settings` | `setting_ulid` | `setting_key`（唯一） | `setting_value varchar(512)`（正整数字符串）、`setting_desc varchar(256)`（启动时与内置说明同步） | 运行时配置，键为白名单 |
| `word_count_stats` | `word_stat_ulid` | `project_ulid`、`stat_date` | `word_delta bigint`（人工净增）、`ai_word_delta bigint`（AI 生成） | 每日字数趋势；无 `(project_ulid, stat_date)` 唯一约束，先查后写累加，统计以 `SUM` 聚合 |
| `notifications` | `notification_ulid` | `user_ulid`、`notification_type_code`、`read_flag` | `notification_title_text varchar(128)`、`notification_body_text varchar(512)`、`read_flag default false`、`link_url`、`ref_type_code`、`ref_ulid` | 站内通知，按用户隔离 |
| `login_logs` | `login_log_ulid` | `user_ulid`、`login_account_text`、`login_result_code` | `fail_reason_text varchar(256)`、`ip_addr varchar(64)`、`user_agent_text varchar(512)` | 登录审计，成功与失败都记 |

### 3.8 自动化工作流（3 张）

| 表 | 主键 | 索引 | 关键字段 | 用途 |
| --- | --- | --- | --- | --- |
| `workflow_templates` | `template_ulid` | `template_code`（唯一） | `template_name`、`description_text varchar(256)`、`step_schema_json text`（`WorkflowStepDefDTO` 数组）、`builtin_flag default false`、`enabled_flag default true`、`sort_order` | 内置 3 个模板，步骤定义随代码同步 |
| `workflow_runs` | `run_ulid` | `project_ulid`、`user_ulid`、`template_code`、`run_status_code`、`trace_id` | `template_name`（快照）、`chapter_ulid_list_json text`、`params_json text`、`current_index` + `current_step_index`（二维游标）、`total_chapter_count`、`finished_chapter_count`、`feedback_text text`、`candidate_text text`、`error_message varchar(512)`、`pause_requested_flag`/`cancel_requested_flag`、`started_at`/`finished_at` | 一次运行覆盖多个章节 |
| `workflow_steps` | `step_ulid` | `run_ulid`、`chapter_ulid`、`step_status_code` | `step_index`、`step_type_code varchar(20)`、`step_name`、`prompt_code`、`output_text text`（截断 20000 字）、`metric_json text`、`attempt_count`、`latency_ms bigint`、`error_message`、`started_at`/`finished_at` | 步骤时间线，配合 `runs.trace_id` 串起审计链路 |

`current_index` 指向第几章、`current_step_index` 指向该章内的第几步。审核通过时两者一起前移，运行因此能从审核点续跑而不是从头重跑。

### 3.9 实体识别与拆书资产（4 张）

| 表 | 主键 | 索引 | 关键字段 | 用途 |
| --- | --- | --- | --- | --- |
| `entity_mentions` | `mention_ulid` | `project_ulid`、`chapter_ulid`、`entity_type_code`、`entity_ulid` | `surface_text`、`entity_type_code`（character/world/rule/item/place/event/note）、`entity_ulid`（指向角色卡或设定条目，模型补全为空）、`start_offset`/`end_offset`（rune 偏移，左闭右开）、`confidence_value`、`source_quote_text` | 正文实体区间索引，编辑器高亮与伏笔回填共用 |
| `breakdown_runs` | `run_ulid` | `project_ulid`、`user_ulid`、`run_status_code`、`trace_id` | `stage_code`（chapter/aggregate/done）、`config_json`、`total_chapter_count`、`finished_chapter_count`、`current_index`、`error_message`、`pause_requested_flag`/`cancel_requested_flag`、`started_at`/`finished_at` | 拆书运行实例 |
| `breakdown_chapters` | `detail_ulid` | `run_ulid`、`project_ulid`、`chapter_ulid`、`chapter_status_code` | `chapter_index`、`chapter_name`、`dimension_json`、`output_text`（截断 20000 字）、`error_message`、`attempt_count`、`latency_ms` | 拆书章节明细（一章一行，断点续跑依据） |
| `craft_assets` | `asset_ulid` | `asset_type_code`、`source_project_ulid`、`source_run_ulid`、`asset_status_code` | `asset_title`、`content_text`、`source_project_name`（快照）、`apply_count`、`apply_project_ulid` | 跨项目复用的创作资产（文风画像/结构模板/人物模板等） |

### 3.10 审计全文表（Manticore，不在 PostgreSQL）

`nw_audit` 一行一个 span，列定义唯一事实源是 `repo/audit_schema_repo.go` 的 `auditColumnSpecList`：

| 列 | 类型 | 说明 |
| --- | --- | --- |
| `audit_ulid` | string | 主键（`AUD_`） |
| `log_level_code` | string | `info` / `warn` / `error`，由 HTTP 状态推导 |
| `span_type_code` | string | `http` / `workflow_step` / `ai_call` / `job` / `system` |
| `trace_id` | string | 与响应包络 `trace_id` 同值 |
| `parent_span_code` | string | 父 span 动作码，根 span 为空 |
| `root_span_flag` / `error_span_flag` / `warn_span_flag` / `ai_span_flag` | int | 写入时算好的 0/1 派生标记；Manticore 不支持 `CASE WHEN`，链路聚合全靠这四列做 SUM |
| `user_ulid` / `user_name` | string | 操作人 ULID 与登录名快照 |
| `action_code` | string | 路径去掉 `/api/v1/` 前缀后的动作码 |
| `action_name` | string | 中文动作名（`pkg/audit_names.go` 的 `auditActionNameMap`，未登记回落动作码） |
| `model_name` / `token_count` | string / int | 仅 `ai_call` 有值 |
| `request_path` / `request_method` | string | 请求路径与方法（后台链路为 pseudo URL 与 `INTERNAL`） |
| `target_type` / `target_ulid` | string | 从请求体白名单键提取 |
| `resp_code` / `resp_message` | string / text | 业务码与说明 |
| `http_status` / `latency_ms` | int | 状态码与耗时 |
| `ip_addr` / `user_agent_text` | string / text | 客户端信息 |
| `request_body` / `resp_body` | text | 脱敏截断后的报文（各上限 32KB） |
| `search_text` | text | 动作码/动作名/用户/路径/说明/目标/模型/链路的拼接，承载全文检索 |
| `created_at_ts` | bigint | 毫秒时间戳，用于范围过滤与排序（Manticore 无日期类型） |

## 4. 枚举与状态码

### 4.1 用户与权限

| 字段 | 取值 |
| --- | --- |
| `users.user_status_code` | `active` / `disabled` |
| `roles.role_code`（内置） | `admin` / `user` |
| `menus.menu_type_code` | `group` / `page` / `action` |
| `menus.scope_code` | `global` / `project` |
| `login_logs.login_result_code` | `success` / `failed` / `disabled` |
| `notifications.notification_type_code` | `system` / `task` / `account` |
| 通知已读过滤值（请求参数，非列） | `all` / `unread` / `read` |

权限码常量共 14 个（`domain/role.go`），以 JSON 数组存于 `roles.perm_codes_json`，并由 `menus.perm_code` 登记到权限目录。

| 权限码 | 常量 | 含义 | 权限码 | 常量 | 含义 |
| --- | --- | --- | --- | --- | --- |
| `*` | `PermAdminAll` | 全部权限 | `system:usage:read` | `PermUsageRead` | 用量分析 |
| `system:user:manage` | `PermUserManage` | 用户管理 | `system:status:read` | `PermSystemRead` | 运行状态 |
| `system:role:manage` | `PermRoleManage` | 角色管理 | `system:setting:manage` | `PermSettingManage` | 运行时配置 |
| `system:menu:manage` | `PermMenuManage` | 菜单与权限登记 | `system:loginlog:read` | `PermLoginLogRead` | 登录日志 |
| `system:perm:read` | `PermPermissionRead` | 权限目录 | `system:job:manage` | `PermJobManage` | 异步任务 |
| `system:audit:read` | `PermAuditRead` | 审计日志 | `prompt:manage` | `PermPromptManage` | 提示词库 |
| `system:model:manage` | `PermModelManage` | 模型供应商 | `tool:manage` | `PermToolManage` | 工具资产 |

### 4.2 创作

| 字段 | 取值 | 缺省 |
| --- | --- | --- |
| `projects.project_status` | 请求校验 `oneof=draft serial completed`；创建时固定 `draft` | `draft` |
| `chapters.chapter_status` | 请求校验 `oneof=draft revised locked`；创建时固定 `draft` | `draft` |
| `chapter_snapshots.snapshot_type` | 固定 `manual`（两条写入路径都写它） | `manual` |
| `characters.role_type_code` | 请求校验 `oneof=protagonist antagonist supporting minor` | 空串 |
| `character_relations.relation_type_code` | 自由文本（≤32 字符） | 空串 |
| `lore_settings.lore_type_code` | 校验 `oneof=world rule item place event note` | 空串 |
| `lore_settings.content_mode_code` | `rich` / `markdown`；请求为空时保持原值 | 列默认 `rich` |
| `outline_nodes.node_type_code` | 校验 `oneof=volume arc storyBlock chapter` | — |
| `outline_nodes.node_status_code` | 校验 `oneof=draft planning ready done`；空值写 `draft` | `draft` |
| `detailed_scenes.pace_code` | 校验 `oneof=slow medium fast climax` | 空串 |

### 4.3 连续性

| 字段 | 取值 | 缺省 |
| --- | --- | --- |
| `temporal_facts.fact_status_code` | `candidate` / `confirmed` / `superseded` / `stale` | 空值写 `candidate` |
| `foreshadow_hooks.hook_status_code` | `planned` / `planted` / `echoed` / `resolved` / `abandoned` | 由请求必填 |
| `foreshadow_hooks.importance_code` | `high` / `medium` / `low` | 空值写 `medium` |
| `chapter_summaries.summary_status_code` | `pending` / `verified` / `stale` | 空值写 `pending` |

事实复核接口只接受 `confirmed` / `superseded` / `stale`，不允许退回 `candidate`。

### 4.4 知识库、对话与 AI 资产

| 字段 | 取值 |
| --- | --- |
| `knowledge_documents.doc_type_code` | `txt` / `md` / `docx` / `pdf`（扩展名白名单，其他拒绝上传） |
| `knowledge_documents.doc_status_code` | `pending` / `indexing` / `indexed` / `failed` |
| 检索模式（请求参数） | `keyword` / `hybrid`（默认；非 `hybrid` 一律按 `keyword`） |
| `chat_messages.role_code` | `user` / `assistant` / `system` |
| SSE 事件类型 | `thinking` / `chunk` / `done` / `error` |
| `prompts.scope_code` | `global` / `project` |
| `prompts.prompt_kind_code` | `system`（仅作者自建）/ `command`（内置 22 条） |
| `prompts.category_code` | `write` / `revise` / `outline` / `setting` / `review` / `other` |
| `prompts.domain_code`（内置） | `market` / `plan` / `character` / `draft` / `revise` / `check` / `deconstruct` / `breakdown` / `adapt` |
| `tools.tool_type_code` | `builtin` |
| `model_providers.protocol_code` | `openai` / `anthropic` |
| `model_providers`/`model_catalogs.last_test_status_code` | `untested` / `success` / `failed` |
| `model_usage_stats.call_type_code` | `chat` |
| `app_settings.setting_value_type`（视图派生） | `int` / `bool` / `text` |

文档索引状态机（`KnowledgeService` 与 `KnowledgeWorker`）：

```mermaid
stateDiagram-v2
  [*] --> pending: Upload 落库
  pending --> indexing: worker 取到任务
  indexing --> indexed: 切片入库并同步 Manticore
  indexing --> failed: 首次 + 重试 3 次仍失败
  pending --> failed: 队列投递失败
  indexed --> pending: Reindex 重投
  failed --> pending: Reindex 重投
```

### 4.5 运维、工作流与审计

| 字段 | 取值 |
| --- | --- |
| `jobs.job_type_code` | `doc_index` / `doc_reindex` |
| `jobs.job_status_code` | `queued` / `running` / `success` / `failed` |
| `workflow_templates.template_code`（内置） | `chapter_draft` / `chapter_polish` / `chapter_deai` |
| `workflow_runs.run_status_code` | `queued` / `running` / `waiting_review` / `succeeded` / `failed` / `canceled` / `paused` |
| `workflow_steps.step_type_code` | `draft` / `check` / `revise` / `review` / `human_review` / `summary` / `apply` / `extract` |
| `breakdown_runs.run_status_code` | `queued` / `running` / `succeeded` / `failed` / `canceled` / `paused` |
| `breakdown_runs.stage_code` | `chapter` / `aggregate` / `done` |
| `breakdown_chapters.chapter_status_code` | `pending` / `running` / `success` / `failed` |
| `craft_assets.asset_type_code` | `style` / `structure` / `character` / `craft` / `worldview` / `overall` / `opening` |
| `entity_mentions.entity_type_code` | `character` / `world` / `rule` / `item` / `place` / `event` / `note` |
| `workflow_steps.step_status_code` | `queued` / `running` / `success` / `failed` / `skipped` / `rejected` |
| 审计 `log_level_code` | `info` / `warn` / `error` |
| 审计 `span_type_code` | `http` / `workflow_step` / `ai_call` / `job` / `system` |
| 依赖健康 `status_code` | `up` / `down` / `degraded`（`dependency_code` 取 `postgres` / `redis` / `rabbitmq` / `minio` / `manticore` / `model`） |
| 发布体检 `level_code` | `error` / `warn` / `info` |
| 章节体检 `verdict_code` | `pass` / `revise` / `block`；问题级别 `block` / `warn` / `info` |
| 工艺规则阈值配置键 | `craft_rule_hook_interval_words` 等 11 项（见 [test.md](test.md) 与 `service/setting_service.go`） |
