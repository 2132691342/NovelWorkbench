# 创作业务模块

平台管理（认证、用户、角色、菜单、审计、配置、通知、任务中心）见 [platform.md](platform.md)；AI 子系统内部结构见 [ai.md](ai.md)，工作流见 [workflow.md](workflow.md)，提示词资产清单见 [prompts.md](prompts.md)，表结构见 [database.md](database.md)，接口清单见 [endpoints.md](endpoints.md)。

所有创作数据以 `project_ulid` 归属，归属校验统一走 `service/project_service.go` 的 `mustOwnProject`：项目不存在返回 `ERR_NOT_FOUND`，非本人返回 `ERR_FORBIDDEN`。以下 16 个模块按业务顺序排列（含正文实体识别与拆书流水线/创作资产）。

## 1. 项目、卷与章节

**职责**

创作主线三级结构：项目 → 卷 → 章节，附章节快照与按日字数账。项目同时承载自动化默认参数（`auto_target_word_count` 2500、`auto_gate_score` 80、`auto_review_gate_flag` true、`auto_requirement_text`），供工作流开跑时复用。

**数据与接口**

| 表 | 关键字段 |
| --- | --- |
| `projects` | `project_ulid`(PRJ_)、`user_ulid`、`project_name`、`genre_code`、`style_text`、`synopsis_text`、`project_status`(draft/serial/completed)、`total_word_count`、四个 `auto_*` |
| `volumes` | `volume_ulid`(VOL_)、`project_ulid`、`volume_name`、`volume_order`、`summary_text` |
| `chapters` | `chapter_ulid`(CHP_)、`project_ulid`、`volume_ulid`、`chapter_name`、`chapter_order`、`content_text`、`summary_text`、`word_count`、`chapter_status`(draft/revised/locked) |
| `chapter_snapshots` | `snapshot_ulid`(SNP_)、`chapter_ulid`、`content_text`、`snapshot_type`(manual)、`change_note` |
| `word_count_stats` | `word_stat_ulid`(WCS_)、`project_ulid`、`stat_date`、`word_delta`、`ai_word_delta` |
| `entity_mentions` | `mention_ulid`(ENT_)、`project_ulid`、`chapter_ulid`、`surface_text`、`entity_type_code`、`entity_ulid`、`start_offset`、`end_offset`、`confidence_value`、`source_quote_text` |

接口：`POST /project/create|update|delete|list`、`GET /project/detail/:ProjectULID`、`GET /project/tree/:ProjectULID`、`POST /volume/create|update|delete`、`POST /chapter/create|update|delete`、`GET /chapter/detail/:ChapterULID`、`POST /chapter/check`、`GET /chapter/snapshot/list/:ChapterULID`、`POST /chapter/snapshot/create|restore`、`POST /project/bootstrap/plan|apply`。

**实现要点**

- `service/project_service.go`：`Create` 固定 `draft` 与自动化默认值；`Update` 用字段 map，`genre_code`/`style_text`/`synopsis_text`/四个 `auto_*` 为指针三态（缺省不改、空串清空）；`Tree` 返回 `ProjectTreeVO`（`ProjectVO` + 每卷 `ChapterList`，章节按 `chapter_order` 升序）。
- `ProjectService.Delete`：单个 `repo.WithTx` 内按依赖顺序删工作流运行、章节快照、章节、卷、角色（含关系）、设定、大纲节点、场景卡、连续性三表、会话与消息、知识切片与文档、字数统计，最后删项目；提交后 `cleanupKnowledgeExternal` 删 MinIO 原文与 Manticore 行，失败只告警。项目已不存在时视为删除成功（幂等）。
- `service/volume_service.go`：`Create` 的 `volume_order<=0` 取 `MaxOrder+1`；`Delete` 先 `SumWordCountByVolume`，删快照与章节后按总量负向回补。
- `service/chapter_service.go`：`Create` 校验卷属于项目（不匹配 `ERR_INVALID_PARAM`），`chapter_order=MaxOrder+1`，状态 `draft`。`Update` 单事务；正文变化时 `pkg.CountWords` 重算，差值经 `applyWordDelta` 同时改 `projects.total_word_count`（`AdjustTotalWordCount` 的 SQL 表达式）与当日 `word_count_stats.word_delta`（`UpsertWordDelta`）。`Delete` 幂等并回补。`SnapshotRestore` 先把当前正文写成 `manual` 快照（`change_note`=`restore 自动留档`）再覆盖并补差。
- `pkg.CountWords`：汉字逐字计，空白重置，其余连续字符算一个词；前端 `views/Workspace/wordCount.ts` 同口径。
- AI 开书：`ai/bootstrap.go` 的 `bootstrapSystemPrompt` 要求只输出 JSON，`ParseBootstrapPlan` 容忍围栏但缺书名或缺卷章即报错；`service/bootstrap_service.go` 的 `GeneratePlan` 经 `ChatSpecOf` 取模型，超时抬到 300s、输出上限抬到 8000 token，失败且章节数 >3 时缩半重试一次；`normalizeBootstrapPlan` 收敛为卷 ≤3、角色 ≤8、设定 ≤10、章节按请求截断、枚举校正。`ApplyPlan` 单事务建项目 → 卷章 → 角色 → 设定 → 卷/章两级大纲节点。

**取舍**

`chapters` 冗余 `project_ulid`，按项目取数与鉴权都不必 join 卷表，代价是服务层必须保证两列一致。累计字数用「增量表达式 + 每日增量表」而非每次聚合全表，读路径 O(1)，代价是账目正确性依赖所有写入口都调用 `applyWordDelta`（章节更新/删除、快照回滚、卷删除四处），绕过服务层直接改库会让统计漂移。快照存整章全文而非 diff，存储放大但回滚是纯覆盖、无补丁冲突。外部存储清理在事务外且失败不回滚，可能留下孤儿对象，靠知识库启动对账兜底。AI 开书采用「先出方案、再显式落库」两段式，多一次前端往返换作者在落库前改书名与章节；方案不生成正文，只给章节名与梗概。

## 2. 角色卡与关系

**职责**

角色卡与有向关系边，构成人物资料与关系图；角色卡同时是对话上下文的固定素材。

**数据与接口**

`characters`：`character_ulid`(CHR_)、`project_ulid`、`character_name`、`alias_text`、`role_type_code`(protagonist/antagonist/supporting/minor)、`personality_text`、`background_text`、`appearance_text`、`goal_text`。

`character_relations`：`relation_ulid`(RLT_)、`project_ulid`、`from_character_ulid`、`to_character_ulid`、`relation_type_code`、`relation_note`。

接口：`POST /character/save|delete|list`、`GET /character/graph/:ProjectULID`、`POST /character/relation/save|delete`。

**实现要点**

`service/character_service.go` 的 `Save`：`character_ulid` 空即新建，否则先校验存在与同项目再整字段覆盖；`Delete` 单事务先 `DeleteRelationsByCharacter` 再删角色；`Graph` 一次取全项目角色与关系，装配 `CharacterGraphVO{NodeList,EdgeList}`；`RelationSave` 拒绝自环（`ERR_INVALID_PARAM`）、两端不存在（`ERR_NOT_FOUND`）、跨项目；`RelationDelete` 按关系行反查项目做归属校验。列表按 `created_at` 升序，支持类型与姓名/别名模糊过滤。前端 `views/Character/index.vue` 分「角色」「关系图」两个页签，`components/CharacterGraphPanel.vue` 进入页签时 `await import('@antv/x6')` 懒加载、卸载时 `dispose`。对话注入在 `service/chat_context.go` 的 `formatCharacterBlock`：姓名 + 性格截断 120 字 + 背景截断 200 字。

**取舍**

关系图不落图数据库、不做布局持久化：一本书几十个角色、几百条边，全量加载毫秒级，省掉中间件与同步逻辑，代价是无法做图算法查询，关系类型只是自由字符串。角色卡没有版本历史，删角色连带删关系边且不可撤销。AI 注入选择「全量角色 + 单项截断」而非按相关性检索，因为作者期望模型认识全部主要角色，代价是角色多时上下文变长。

## 3. 世界观设定与创作笔记

**职责**

世界观设定（世界规则、体系法则、物品、地点、事件）与作者私人创作笔记共用一张表，靠 `lore_type_code` 区分；笔记永不进入 AI 上下文。

**数据与接口**

`lore_settings`：`lore_ulid`(LOR_)、`project_ulid`、`lore_name`、`lore_type_code`(world/rule/item/place/event/note)、`content_text`、`content_mode_code`(rich 默认 / markdown)、`sort_order`。

接口：`POST /lore/save|delete|list`（列表支持类型与名称/内容模糊过滤，`sort_order` 升序）。

**实现要点**

`service/lore_service.go` 的 `Save`：新建时 `content_mode_code` 缺省 `rich`；更新只覆盖非空字段（`content_mode_code` 空则保留原值）。`Delete`/`List` 先 `mustOwnProject`。笔记隔离两道闸：`repo/chat_repo.go` 的 `ListLoreBriefsByProject` 在 SQL 层 `WHERE lore_type_code != 'note'`；`service/chat_context.go` 的 `formatLoreBlock` 再跳过一次；`service/chat_loader.go` 对显式 `@` 引用笔记直接返回 `ERR_INVALID_PARAM`（「创作笔记不能引用给 AI」）。前端 `views/Lore/index.vue` 按类型展示设定卡片；`views/Notes/index.vue` 用 `listLoreNotes` 固定查 `note`，`components/NoteEditor.vue` 标题与正文 2000ms 防抖自动保存，切换笔记前 `flushSave`，`markdown` 模式用 `marked` 渲染预览，`rich` 模式按 HTML 原样渲染。

**取舍**

复用设定表承载笔记，省一张表、一套 CRUD 与一套前端状态，代价是「排除笔记」规则必须同时存在于 SQL 与格式化函数两处（刻意冗余，任一处失效仍有兜底）。隔离选在 SQL 与加载层而非提示词层，保证上下文装配被改写也不会泄漏。正文上限 20000 字符，富文本以 HTML 原样存储、服务端不清洗（单作者信任模型）；设定无版本历史，删除即物理删除。

## 4. 大纲树与场景卡

**职责**

规划层的邻接表大纲树与挂在节点下的场景卡，用于在写正文前把幕、故事块、章节与场景节拍拆开。

**数据与接口**

`outline_nodes`：`outline_ulid`(OUT_)、`project_ulid`、`parent_outline_ulid`(根为空串)、`node_type_code`(volume/arc/storyBlock/chapter)、`title_text`、`summary_text`、`node_status_code`(draft/planning/ready/done)、`sort_order`。

`detailed_scenes`：`scene_ulid`(SCN_)、`project_ulid`、`outline_ulid`、`character_ulid_list`(JSON 数组)、`location_text`、`conflict_text`、`pace_code`(slow/medium/fast/climax)、`estimated_words`、`entry_state_text`、`goal_text`、`key_choice_text`、`outcome_text`、`exit_state_text`、`sort_order`。

接口：`POST /outline/node/save|delete`、`POST /outline/list`、`POST /outline/scene/save|delete|list`。

**实现要点**

`service/outline_service.go`：`SaveNode` 新建时 `sort_order=0` 取同级 `MaxNodeOrder+1`，状态缺省 `draft`，`validateParent` 校验父节点属本项目且不成环（父为空放行、父等于自身拒绝，再沿父链上溯，某层的父节点是自身即判成环）；`DeleteNode` 先 `CountNodesByParent`，有子节点返回 `ERR_CONFLICT`；`ListTree` 一次取全项目节点，按 `parent_outline_ulid` 分桶后 `attachOutlineChildren` 递归拼装。`SaveScene` 校验节点属本项目，`encodeCharacterULIDs` 序列化角色列表，新建时排序取 `MaxSceneOrder+1`；`ListScenes` 可按 `outline_ulid` 过滤。

**取舍**

邻接表 + 应用层建树：写入单行更新、读取一次全项目查询，对一本书的规模足够，代价是深度查询要在应用层循环，数据库层没有外键与环约束。大纲节点与 `chapters` 是两套数据，互不自动创建，规划结构与写作结构不必一一对应，代价是同步只能靠作者。删除必须自底向上、没有子树级联接口；没有拖拽重排接口，调序靠保存新的 `sort_order`。场景卡只存角色 ULID 列表，不校验角色是否仍存在。

## 5. 连续性

**职责**

三本手工账：带有效区间的时间事实、伏笔钩子、章节摘要，用于人工核对设定与剧情是否前后一致。

**数据与接口**

`temporal_facts`：`fact_ulid`(FCT_)、`subject_text`、`predicate_code`、`object_text`、`fact_status_code`(candidate/confirmed/superseded/stale)、`valid_from_chapter_ulid`、`valid_until_chapter_ulid`、`source_chapter_ulid`、`source_quote_text`、`note_text`。

`foreshadow_hooks`：`hook_ulid`(HOK_)、`hook_status_code`(planned/planted/echoed/resolved/abandoned)、`description_text`、`expected_payoff_text`、`setup_chapter_ulid`、`payoff_chapter_ulid`、`importance_code`(high/medium/low)、`note_text`。

`chapter_summaries`：`summary_ulid`(CSM_)、`chapter_ulid`、`summary_text`、`source_hash_text`、`summary_status_code`(pending/verified/stale)。

接口：`POST /continuity/fact/save|review|list`、`POST /continuity/hook/save|list`、`POST /continuity/summary/save|list`。

**实现要点**

`service/continuity_service.go` 的 `isValidFactStatusCode` / `isValidHookStatusCode` / `isValidImportanceCode` / `isValidSummaryStatusCode` 是状态白名单的唯一实现。`SaveFact` 新建缺省 `candidate`，更新时状态为空沿用原值；`ReviewFact` 只接受 `confirmed`/`superseded`/`stale`，不允许退回 `candidate`。`SaveHook` 缺省重要度 `medium`，状态随显式保存推进。`SaveSummary` 无 `summary_ulid` 时先按 `(project_ulid, chapter_ulid)` 查既有记录，存在则更新，保证一章一条。列表均 `created_at` 倒序；事实列表的章节过滤同时匹配 `valid_from_chapter_ulid`/`valid_until_chapter_ulid`/`source_chapter_ulid`。

**取舍**

做成「可人工复核的账本」而非 AI 自动抽取的知识图谱：结论可解释、可回溯到章节引用，不会因模型幻觉污染权威数据，代价是维护成本全在作者。`source_hash_text` 只存不比对，正文变化后系统不会自动把摘要置 `stale`；状态流转只有取值白名单、没有前置约束；章节 ULID 字段不做存在性校验。对话链路不读写这三张表，章节梗概另存 `chapters.summary_text`。

## 6. 知识库

**职责**

资料库：原文存 MinIO，元数据与切片存 PostgreSQL，全文检索副本存 Manticore；为界面检索与对话 RAG 提供可解释的词法召回。

**数据与接口**

`knowledge_documents`：`doc_ulid`(DOC_)、`project_ulid`（`"0"` 表示全局库）、`doc_name`、`doc_type_code`(txt/md/docx/pdf)、`object_key`（等于 `doc_ulid`）、`doc_status_code`(pending/indexing/indexed/failed)、`chunk_count`、`total_token_count`、`error_message`。

`knowledge_chunks`：`chunk_ulid`(CHK_)、`doc_ulid`、`project_ulid`、`chunk_index`、`chunk_text`、`token_count`、`content_hash`(SHA-256)。

`jobs`：`job_type_code`(doc_index/doc_reindex)、`job_status_code`(queued/running/success/failed)、`retry_count`。Manticore 表（默认 `nw_chunks`）列 `chunk_ulid/doc_ulid/project_ulid/chunk_text`，`ngram_len='1'`、`ngram_chars='cjk'`。

接口：`POST /knowledge/upload|list|delete|search|reindex`、`GET /knowledge/chunk/list/:DocULID`、`GET /knowledge/content/:DocULID`、`GET /knowledge/stats/:ProjectULID`。

**实现要点**

- 上传 `service/knowledge_service.go` 的 `Upload`：`mustOwnProject` → 扩展名白名单与 `UploadMaxMB`（默认 20MB）→ `objectRepo.PutObject` → 建 `pending` 文档（失败回滚对象）→ `enqueueIndexJob`（建 `jobs` 行后投 RabbitMQ，投递失败把文档置 `failed`）。
- 索引 `service/knowledge_worker.go`：`Run` 先 `ensureManticoreSchema`（`CREATE TABLE IF NOT EXISTS`；`SHOW CREATE TABLE` 缺 `ngram_len` 则 drop 重建并 `rebuildManticoreIndex` 全量回灌），再 `ReconcileKnowledgeOrphans` 清孤儿切片/索引行/对象，最后阻塞消费队列（断线 5 秒重连）。`handleIndexJob` 置 `indexing`，最多重试 `maxIndexRetryCount=3`，成功或最终失败都写任务状态并给项目主发站内通知。`indexDocument` 读对象 → `extractDocumentText`（txt/md 剥 BOM，docx 解 zip，pdf 纯 Go 解析）→ `chunkText(ChunkSize, ChunkOverlap)`，断点优先句末/换行（`lastBoundary`，且需超过窗口一半）→ `contentHashOf` 复用同哈希切片的 ULID → 单事务删旧切片写新切片 → `syncManticoreChunks` 先删后插（失败仅告警）→ 回写 `indexed`、切片数与 token 数。配置默认 `chunk_size` 800、`chunk_overlap` 120。
- 检索 `service/knowledge_search_service.go` 的 `SearchWithTrace`：`normalizeSearchMode`（只有 `hybrid` 走双通道，其余按 `keyword`）→ `extractQueryTerms`（CJK 连续串切 2-gram、拉丁词整词）→ `searchKeywordChannel` 分别以 `term`（`"a" | "b"`）与 `phrase`（整串短语）查 Manticore，SQL 带 `project_ulid` 与可选 `doc_ulid IN (...)` → `fuseSearchResults` 用 RRF `1/(60+rank)` 融合取 `topK+8` → `maybeRerank` 用系统默认对话模型重排（8 秒超时，失败 fail-open）→ `trimHits`。默认 `top_k_count` 取应用配置 `rag_top_k`（播种值 `6`，区间 1-20），缺失回退 `app.rag_top_k`。返回 `KnowledgeSearchDTO{ResultList,Trace}`，`Trace` 含检索词、MATCH 表达式、候选数、是否重排与入选 ID。
- 切片回表：`searchKeywordChannel` 拿 `chunk_ulid` 后 `GetChunksByULIDs` 回 PostgreSQL 取正文与文档名，Manticore 只当索引。
- 其它：`ChunkList` 按 `chunk_index` 升序分页；`GetContent` 按 `doc_type_code` 映射 Content-Type 以 `inline` 直接输出二进制（上限 25MB，不走 JSON 包络）；`Stats` 一条聚合 SQL 出总数/已索引/待处理/失败/切片数；`Reindex` 仅 `indexed`/`failed` 可重投；`Delete` 先删对象（失败 `ERR_STORAGE`）与 Manticore 行（失败仅告警），再事务删切片与文档。`mustOwnDoc` 对 `project_ulid` 为空或 `"0"` 的全局文档放行。

**取舍**

不引入向量模型与 embedding：部署不需要额外模型与向量库，召回结果可解释，索引可从 PostgreSQL 整体重建；代价是同义改写、跨语言查询的召回明显弱于语义检索，只能靠 CJK 2-gram、双通道 RRF 与对话模型重排补偿。`hybrid` 是「词条 + 短语」两条词法通道，不是语义通道。用 Manticore 而非 PostgreSQL 全文索引，为 CJK ngram 与 BM25 打分开箱可用，代价是多一个必须同步的存储、队列与 worker 状态机。切片入库在事务内、Manticore 同步在事务外，失败时两者短暂不一致，靠 `Reindex` 与启动对账修复。Manticore 是可选依赖但检索强依赖它：单通道失败降级到另一通道，两通道都失败则 `/knowledge/search` 返回 `ERR_STORAGE`，只有对话 RAG 会吞错降级为空。

## 7. AI 对话

**职责**

所有 AI 生成的唯一入口：会话管理、提示词解析、上下文装配、流式生成（含工具往返）、消息落库与 AI 字数统计。

**数据与接口**

`chat_sessions`：`session_ulid`(SES_)、`project_ulid`、`user_ulid`、`session_name`（空则用首条消息前 20 字回填）。

`chat_messages`：`message_ulid`(MSG_)、`session_ulid`、`role_code`(user/assistant/system)、`content_text`、`reasoning_text`、`prompt_code`、`tool_code_json`、六个 `ref_*_json`（doc/chapter/summary/character/lore/session）、`token_used_count`。

接口：`POST /chat/send`（SSE）、`POST /chat/history|session/create|session/list|session/delete`。

**实现要点**

`service/chat_service.go` 的 `Send` 顺序固定：`mustOwnProject` → `resolvePrompt`（`prompt_code` 优先，否则解析正文首 token 的 `/code`；项目提示词覆盖同编码全局提示词）→ `resolveSession`（空则新建，非空校验归属与项目一致）→ 读全会话消息并 `condenseHistory`（一条不删，仅单条超长保留首尾）→ `loadContextInput`（引用章节首项为当前章、引用文档全文、引用摘要、引用角色/设定、RAG 召回、项目全量角色、设定（排除 `note`）、当前章前后章梗概、引用历史会话归档）→ `buildContextBlocks` 给优先级（当前章 100、显式引用 90、RAG 70、章节梗概 60、角色与设定 50）→ `ai.AssembleContext` 按优先级拼接，单块超限只保留首尾（显式引用 20000 字、其余 6000 字）→ 命中任务提示词时 `ai.RenderPrompt` 渲染 `{{user_input}}`/`{{chapter_content}}`/`{{context}}`/`{{prompt_code}}` → 落库用户消息并回填会话名 → `SystemPromptOf` 取身份提示词 → `buildChatMessages`（身份系统 → 上下文系统 → 指令系统 → 历史原生角色 → 用户输入）→ `ChatSpecOf` 取模型 → `toolDeclarations` 取启用工具声明（失败仅告警、本轮不带工具）→ `streamChat`。

`service/chat_stream.go`：单轮 `streamOnce` 转发 `thinking`/`chunk`，15 秒无输出发 `: ping` 心跳，连续 6 分钟无分片判网关断开并发 `error`；模型回 `tool_calls` 时执行并以 `tool` 消息回填继续，轮数上限 `chatToolRoundLimit=4`，同轮「同工具同参数」只执行一次，相邻两轮签名相同则摘掉工具声明逼模型作答。生成完成后单事务写 assistant 消息与当日 `ai_word_delta`（`UpsertAIWordDelta`），再发 `done`（携带 `reference_list` 与 `tool_code_list`）。用量按「一次模型调用一条」在流结束上报（`RecordStreamUsage`/`RecordStreamFailure`）。

SSE 协议由 `api/chat_api.go` 的 `sseChatWriter` 实现：`data: {json}\n\n`，心跳 `: ping\n\n`，首次输出提交 `text/event-stream; charset=utf-8`、`no-cache`、`X-Accel-Buffering: no`；事件 `seq` 由 `chatEventWriter` 从 1 单调递增。前端 `composables/useSSE.ts` 用 `fetch` + `ReadableStream`（`streamSsePost`/`parseSseBuffer`）解析，`views/Workspace/chatStream.ts` 的 `applyStreamEvent` 归并到消息展示态。

**取舍**

- 单链路：没有独立的「续写/摘要」接口，全部生成走 `/chat/send` + 提示词编码或工具。
- 流开始前的失败（项目、提示词、会话）返回 JSON 包络且不写消息；`ChatSpecOf` 在用户消息落库之后执行，供应商不可用时同样返回 JSON 包络，此时用户消息已在会话里、assistant 消息缺失。
- 流开始后的失败只能经 `error` 事件下发；客户端断开或生成失败不写 assistant 消息，用户消息保留。
- 引用章节/摘要/角色/设定必须同项目（否则 `ERR_INVALID_PARAM`）；引用文档允许本项目或全局库，跨项目 `ERR_FORBIDDEN`；不能引用当前会话自身。
- 历史全量注入，不按条数截取、不按总预算丢弃；单条正文超 4000 字时保留首 2400 + 尾 1600 并标注省略字数。
- 注入内容一律系统级消息，用户输入一律用户级消息，界面不会把上下文误显示成用户发言。

取舍：单链路把上下文装配、容错、流式协议、落库与统计收口到一处，排错路径唯一，代价是交互上多一步「生成 → 手动插入正文」。上下文用「全量注入 + 单条首尾收敛」而非「条数滑窗 + 预算丢弃」，行为确定、不丢任何一条历史或一个块，代价是上下文更长、token 更高。RAG 失败降级为空上下文而不是报错，保证对话永远可用，代价是回答质量静默下降。

## 8. 提示词资产

**职责**

可编辑的提示词资产：`command` 类由 `/编码` 单次触发（内置 22 条），`system` 类作为整段会话的身份提示词（仅自建）。二者都以系统级消息注入。

**数据与接口**

`prompts`：`prompt_ulid`(PRM_)、`prompt_code`（同作用域内唯一）、`prompt_name`、`prompt_kind_code`(system/command)、`scope_code`(global/project)、`project_ulid`、`domain_code`、`category_code`(write/revise/outline/setting/review/other)、`description_text`、`prompt_text`、`enabled_flag`、`builtin_flag`、`asset_hash_text`、`customized_flag`、`sort_order`。

接口：`GET /prompt/list|/prompt/detail/:PromptULID`、`POST /prompt/resolve|save|delete`（save/delete 需 `prompt:manage`）。

**实现要点**

`service/prompt_service.go`：`SeedDefaults` 先 `dropRetiredBuiltins`（编码不在当前清单或种类不是 `command` 的内置行删除），再按 `ai.BuiltinDomains()` 的 9 个流程共 22 条播种：`market`（`topic_eval`、`book_package`）、`plan`（`outline`、`chapter_plan`）、`character`（`character_card`、`world_rule`）、`draft`（`chapter`、`continue`）、`revise`（`polish`、`deai`）、`check`（`review`、`summary`）、`deconstruct`（`deconstruct_chapter`、`deconstruct_opening`）、`breakdown`（`breakdown_character`、`breakdown_structure`、`breakdown_style`、`breakdown_craft`、`breakdown_worldview`、`breakdown_overall`）、`adapt`（`to_short_drama`、`to_storyboard`）。`seedOne` 以 `ai.PromptAssetHash` 指纹判断：缺失插入，指纹变化且 `customized_flag=false` 覆盖正文，作者改过则保留。

`Save`：作用域缺省 `global`；项目作用域必须带 `project_ulid` 且经 `mustProjectAccess`（只校验项目存在，不校验创建者）；`validatePromptPlaceholders` 要求占位符都在 `ai.BuiltinPlaceholders`（`user_input`/`chapter_content`/`context`/`prompt_code`）内；`command` 编码不得占用写作台保留动作 `help/clear/new/attach/copy/check/focus/snapshot`（`domain.IsReservedActionCode`）；同作用域同项目编码唯一，冲突 `ERR_CONFLICT`；内置行不允许改编码、作用域与种类，保存时用指纹比对回写 `customized_flag`。

`List`：带 `project_ulid` 时合并「项目提示词 + 全局提示词」，`isOverriddenGlobalPrompt` 给被启用项目提示词覆盖的全局项打 `overridden_flag`。`resolveByCode`/`pickPromptByScope`：启用中的项目提示词优先，其次启用中的全局提示词，都不命中返回 `ERR_BIZ_FAILED`。`Resolve`：`resolveSlashCode` 显式编码优先，否则 `parseSlashToken` 只解析正文**首个 token** 的 `/code`；保留动作编码按自由对话处理。`SystemPromptOf`：显式编码 → `GetDefaultSystem`（启用的全局 `system` 类按 `sort_order, created_at` 最小）→ `ai.BaseSystemPrompt`，再经 `ai.ComposeSystemPrompt` 叠加 `projects.style_text`。

**取舍**

提示词做成数据而不是代码：作者不发版就能调，代价是占位符一致性与编码唯一性必须在保存期校验。作用域覆盖让「全局默认 + 项目特化」成立，代价是列表必须显式标注被覆盖。项目提示词的访问只看项目存在，同项目协作者都能维护，是刻意的协作放宽。内置资产只保留 22 条任务提示词、身份提示词不内置：作者要固定风格需自建 `system` 行，库内没有身份提示词时兜底 `ai.BaseSystemPrompt`，保证系统消息非空。多步骤编排交给工作流，提示词只描述单次任务。

## 9. 工具系统

**职责**

对话期可被模型调用的确定性能力单元：服务端先算出事实（体检、去 AI 味、摘要、角色出场、伏笔回收、设定检索），结果以 `tool` 消息回给模型，避免模型心算或编造。

**数据与接口**

`tools`：`tool_ulid`(TOL_)、`tool_code`（唯一，即模型 function name）、`tool_name`、`tool_type_code`(builtin)、`description_text`、`param_schema_json`、`enabled_flag`、`builtin_flag`、`asset_hash_text`、`customized_flag`、`sort_order`。

接口：`GET /tool/list`、`POST /tool/invoke`（登录即可）、`POST /tool/save|delete`（需 `tool:manage`）。

**实现要点**

`ai/builtin_tools.go` 定义 7 个内置工具与 `ContentHash`：`chapter_check`、`deai_scan`、`chapter_digest`（参数 `content_text`、`max_sentences`）、`character_scan`、`foreshadow_scan`、`lore_lookup`（参数 `query_text` 必填）、`entity_extract`（正文实体识别）。`service/tool_service.go` 的 `SeedDefaults`：按编码查缺补插；指纹变化且未自改则覆盖名称/说明/参数/排序；已下线编码删除。`Save` 编码唯一、内置不允许改编码、按名称/说明/参数比对回写 `customized_flag`；`Delete` 拒绝内置。`Invoke`：取工具 → 校验启用 → `resolveContent`（显式正文 > 指定章节（校验项目归属）> `ERR_INVALID_PARAM`）→ `execute` 分发，结果统一截断到 `toolResultMaxRunes=4000` 并回填耗时与 `metric_map`。

`service/tool_executor.go`：`chapter_check`/`deai_scan` 复用 `ai/check.Analyze`；`chapter_digest` 取每段首句（默认 8 句、上限 30）加章末句；`character_scan` 统计角色姓名与逗号分隔别名在正文的出现次数，并提示缺席主角；`foreshadow_scan` 用中文双字片段粗匹配未回收伏笔（`hook_status_code` 为 `open`/`planted`/空），放置超 `toolHookStaleDays=30` 天提示优先回收；`lore_lookup` 按关键词查设定、`stripHTMLTags` 后截断 300 字、最多 `toolLoreLookupLimit=5` 条。

下发：`ToolDeclarations` 只取启用工具转 `ai.ToolSpec`，`ai.ToolInfos` 把参数一律声明为字符串、说明截断 120 字。模型自行决定调不调、调哪个、传什么参数，服务端不按关键词猜测；`tool_code_list` 只在 `done` 事件与消息头回显本轮实际调用。对话期 `invokeModelToolCall` 补齐工作区上下文：模型未给章节时用当前章，正文缺省用当前章正文，检索词缺省用作者原话。

**取舍**

只支持内置类型：自定义工具需要服务端实现，所以新建入口仅管理员可见且 `tool_type_code` 固定 `builtin`。工具全部只读，不写章节、消息或统计；调用不校验权限码，只看 `enabled_flag`。把可机检的门禁放进代码，换取结果可复现、可单测、零模型成本，代价是规则改动需要发版，阈值集中在 `ai/check/chapter_check.go` 顶部常量。工具只做「发现问题」，改稿由提示词完成。

## 10. 模型生态

**职责**

三层结构：供应商（网关地址 + 加密凭据）→ 模型目录（可分配的最小单位，含采样与输出参数）→ 授权（角色 × 模型、用户 × 模型）。

**数据与接口**

`model_providers`：`provider_ulid`(MPR_)、`provider_name`（唯一）、`protocol_code`(openai/anthropic)、`base_url`、`api_key_cipher`（AES-256-GCM）、`enabled_flag`、`last_test_status_code`(untested/success/failed)、`last_test_message`、`last_test_at`。

`model_catalogs`：`model_ulid`(MDL_)、`provider_ulid` + `model_name`（唯一索引 `uk_model_catalog_provider_name`）、`model_label`、`temperature`、`max_tokens`、`context_window_count`、`enabled_flag`、`default_flag`、`sort_order`、`last_test_*`。

`model_role_grants`(MGR_)/`model_user_grants`(MUG_)：`model_ulid` × `role_ulid`/`user_ulid`。

接口：`GET /model/capability`；`POST /model/provider/list|save|delete|test`、`POST /model/catalog/list|save|delete|test|set_default|grant`（需 `system:model:manage`）。

**实现要点**

`service/model_provider_service.go`：`SeedDefault` 按 `provider_name` 或 `base_url` 判重（同名或同网关已存在即跳过），插入供应商 + 默认模型并授权给全部内置角色；`MigrateLegacyModels` 只把「仍带旧列 `chat_model_name` 且目录无行」的供应商补成目录行。`SaveProvider` 去尾斜杠，Anthropic 额外剥掉尾部 `/v1`；首次创建必须填 Key，更新时 Key 传空表示不变；`DeleteProvider` 其下仍有模型时拒绝。`TestProvider` 取其下首个启用模型，`TestModel` 取指定模型，二者都走 `probe`：`specOf` 构造 `ProviderSpec` 后 `gateway.Probe` 跑一次极小对话，结果回写 `last_test_*`。

`service/model_catalog_service.go`：`SaveModel` 温度缺省 0.7（`temperatureOf`），标签空则用模型名，设默认先 `ClearDefaultModel`；同供应商同名触发唯一冲突返回 `ERR_CONFLICT`；`RoleULIDList`/`UserULIDList` 非 nil 时整体覆盖授权。`DeleteModel` 拒绝默认模型并先删授权；`SetDefaultModel` 要求启用；`GrantModel` 同时覆盖两张授权表。

`service/model_access_service.go`：`usableModelList` 管理员（拥有 `*`）看全部「模型启用且供应商启用」的模型，其他用户取「角色授权 ∪ 用户直授」再过滤；`pickModel` 依次尝试指定 ULID、`default_flag`、第一个；`ChatSpecOf` 无可用模型 `ERR_AI_PROVIDER`、指定未授权 `ERR_FORBIDDEN`、供应商停用 `ERR_AI_PROVIDER`；`DefaultChatSpec` 只取系统默认模型（供检索重排等后台链路）；`Capability` 返回可用模型选项、默认模型与提示文案。

启动去重 `service/model_catalog_dedupe.go` 的 `DedupeModelCatalogs`：单事务内合并同名/同网关供应商、按 `(provider_ulid, model_name)` 去重、迁移授权与默认标记、收敛默认模型、删除空供应商；`cmd/server/main.go` 在 AutoMigrate 前、唯一索引失败重试前、迁移后各跑一次。

**取舍**

「供应商承载凭据与网关、模型是最小使用与授权单位」，一个 Key 下挂多个模型是常态，代价是管理端要维护三张表与多个抽屉。授权每次请求实时计算，改授权立即生效、无需重新登录，管理流量低所以可接受。密钥用 JWT 密钥派生的对称密钥封存，避免额外密钥管理服务，代价是轮换 JWT 密钥会让已存密钥无法解密（读取时回显「无法解密，请重新填写」）。只支持对话协议，不接 embedding；测试结果只是快照，真正可用性看 `enabled_flag` 与授权。

## 11. 用量分析

**职责**

按「日期 × 供应商 × 模型 × 调用类型」聚合模型调用次数、成功/失败、token 与耗时，供管理端分析成本与稳定性。

**数据与接口**

`model_usage_stats`：`usage_stat_ulid`(MUS_)、`stat_date`、`provider_ulid`、`provider_name`（快照）、`model_name`、`call_type_code`(chat)、`call_count`、`success_count`、`fail_count`、`prompt_tokens`、`completion_tokens`、`total_tokens`、`unknown_usage_count`、`latency_ms_sum`；唯一索引 `uk_mus_dim` 覆盖四个维度列。

接口：`GET /model/usage/overview`（需 `system:usage:read`），query `from_date`/`to_date`。

**实现要点**

`service/model_usage_service.go`：`RecordUsage` 在内存 map 中按 `日期|供应商|模型|调用类型` 累加，`sync.Mutex` 保护；`flushLoop` 每 `usageFlushInterval=5s` 调 `Flush`，ctx 取消时做最后一次落库；`Flush` 先整体换出新 map 再逐条 `UpsertIncrement`，单条失败只告警并丢弃该批。`Overview` 先 `Flush`，`resolveUsageRange` 缺省近 14 天、非法日期回退默认、起止倒置自动交换，`fillUsageDaily` 补零，`weightedAvgLatency` 按每日调用数加权，成功率 = `(调用-失败)/调用`。

记账口径：一次模型调用一条记录；流式调用在流结束（正常读完或出错）时上报，`ai.StreamUsage` 取各分片 `ResponseMeta.Usage` 的最大值，网关全程未返回用量时 `unknown_usage_count+1` 且 token 记 0，从数据上区分「网关不给用量」与「记账漏 token」。上报通过 `ai.UsageRecorder` 接口注入（`main.go` 的 `aiClient.SetUsageRecorder(usageService)`），`ai` 不依赖存储层。

前端 `views/Admin/Usage.vue` 提供 7/30/90 天快捷区间、六张指标卡（含「未返回用量」）、双轴趋势图与按模型/供应商两张分布表；`views/Models/components/UsagePanel.vue` 在模型页内嵌同源概览。

**取舍**

内存缓冲 + 批量 upsert 把高频小请求的写放大压到 5 秒一次，代价是弱持久性：进程崩溃丢失最近一个刷新周期的用量，多实例部署时各实例各自缓冲、同维度无法合并。`Flush` 失败直接丢弃该批，不做重试队列。按天聚合让表体量恒定、查询便宜，代价是丧失事后按任意维度重算的能力。调用类型只有 `chat`，连通性探测与检索重排内部也走 `Generate`，因此同样计入，无法区分「用户对话」与「系统自用」；不做用户维度统计。

## 12. 数据总览

**职责**

只读聚合：项目数、累计字数、今日净增、AI 累计产出与近 30 天趋势，供工作台首页展示。

**数据与接口**

读取 `projects.total_word_count` 与 `word_count_stats`（`word_delta` 人工净增、`ai_word_delta` AI 产出）。接口：`GET /stats/overview`，query `project_ulid`（空为全局）。

**实现要点**

`service/stats_service.go` 的 `Overview`：`project_ulid` 非空先 `mustOwnProject`；随后五次查询取项目数、累计字数、今日净增、AI 累计与趋势。`trendList` 取 `trendDayCount=30` 天区间内有数据的日期，再按天循环补零，保证 30 个点连续。`repo/stats_repo.go` 的字数查询都 `JOIN projects` 并按 `user_ulid` 过滤，`SumDailyBetween` 按日 `GROUP BY` 后由服务层补零。前端 `views/Dashboard/index.vue` 展示四张指标卡（项目数/总字数/今日新增/AI 产出），`components/TrendChart.vue` 用 ECharts 画双折线（`word_delta`、`ai_word_delta`，近 30 天）。

**取舍**

不做实时重算与缓存，数值完全信任 `projects.total_word_count` 与 `word_count_stats`；任何绕过服务层的写入都会让统计漂移。用「写入时记账 + 读取时求和」替代「读取时扫章节表」：趋势查询只碰一张窄表，30 天数据量恒定，代价是写路径必须维护两处账。补零放服务层而非 SQL，让没有数据的那天也返回完整序列。`ai_word_delta` 只统计对话生成的字数，不含「插入章节」后的正文。

## 13. 运行状态

**职责**

实时探测外部依赖与 AI 能力，给出进程信息与面向运维的结论；不落库、不做历史。

**数据与接口**

接口：`GET /system/status`（需 `system:status:read`）。返回 `SystemStatusVO`：`server_started_at`、`server_uptime_sec`、`go_version_text`、`build_version_text`、`dependency_list`、`chat_ready`、`hint_text`；`DependencyHealthVO`：`dependency_code`、`dependency_name`、`status_code`(up/down/degraded)、`message_text`、`latency_ms`。

**实现要点**

`service/system_status_service.go` 的 `Status`：固定五项探针（`postgres` 必需，`redis`/`rabbitmq`/`minio`/`manticore` 非必需）放进 `sync.WaitGroup` 并发执行，结果按下标写回保证顺序；随后调 `providerSvc.Capability` 追加一条 `model` 健康项（`chat_ready=false` 记 `down`）。`probeDependency`：探针为 `nil` 记 `degraded`「未配置」；成功记 `up` 并记耗时；失败时必需依赖记 `down`、其余记 `degraded`，错误文本截断 200 字。探针由 `cmd/server/main.go` 以闭包注入（`SystemProbeDeps`），service 不持有中间件客户端。

前端 `views/Admin/Status.vue`：手动「刷新状态」，四张概要卡（构建版本、Go 运行时、已运行、对话链路）+ 依赖卡片（状态徽标、结论、按 `dependency_code` 给的排查提示、延迟）。

**取舍**

探测失败不影响接口本身：`Status` 永远返回 200 与完整清单，与 `/health`（只回存活）、`/ready`（Ping PostgreSQL，失败返回 `ERR_STORAGE`）分工不同。并发探测把总延迟压到最慢一项，代价是每次刷新同时打六个外部依赖，因此前端坚持手动刷新、不轮询。只给三态而不做更细的错误分类，是让运维一眼看出「能不能用」；没有历史与告警。

## 14. 正文实体识别

**职责**

把正文里出现的角色、地点、物品、规则与事件识别成带 rune 偏移的区间索引（`entity_mentions`），供编辑器高亮、伏笔章节定位回填与对话工具共用。完整机制见 [entity.md](entity.md)。

**数据与接口**

`entity_mentions`：`mention_ulid`(ENT_)、`project_ulid`、`chapter_ulid`、`surface_text`、`entity_type_code`(character/world/rule/item/place/event/note)、`entity_ulid`、`start_offset`/`end_offset`(rune，左闭右开)、`confidence_value`、`source_quote_text`。

接口：`POST /entity/extract`、`POST /entity/list`；工具 `entity_extract`；工作流步骤类型 `extract`。

**实现要点**

`service/entity_service.go` 的 `Extract`：`mustOwnProject` → 取章节（`content_text` 可覆盖）→ `buildEntityLexicon` 从角色卡（姓名 0.9 / 别名 0.75）与设定条目（跳过 `note`，0.9）装配词表 → `ai.ExtractEntityMentions` 最长名优先、非重叠匹配 → `use_model_flag` 为真时调用模型补齐未命中专名（`ai.ParseModelEntityItems` + `ai.MergeModelMentions`，置信度 0.6）→ `EntityRepo.ReplaceByChapter` 整章覆盖写回 → `backfillHookChapters` 用命中表面名回填伏笔的 `setup_chapter_ulid`/`payoff_chapter_ulid`（只补空字段并推进 `planned→planted→echoed`）。项目与章节删除时同事务清理提及。

**取舍**

词表优先、模型补充：规则结果可复现、零成本、失败降级，代价是词表外专名要靠模型开关或作者补角色卡。只记录区间与实体 ULID，不自动改写角色关系或时间事实账本。

## 15. 拆书流水线与创作资产

**职责**

把一本书逐章拆解后汇总为人物、结构、文风、技巧、世界观与全貌六个维度，并沉淀为可跨项目复用的创作资产（`craft_assets`）。完整机制见 [breakdown.md](breakdown.md)。

**数据与接口**

`breakdown_runs`(BKR_)、`breakdown_chapters`(BKC_)、`craft_assets`(AST_)。接口：`POST /breakdown/run/create|list|pause|resume|cancel|retry`、`GET /breakdown/run/detail/:RunULID`、`POST /craft/asset/list|save|delete|apply`。

**实现要点**

`service/breakdown_service.go` 负责创建运行、列表、详情、暂停/继续/取消/重试与重启恢复；`breakdown_engine.go` 负责逐章并发拆解（并发 2、单章重试 2 次、已成功章节跳过）、六维汇总（拼接成功章节拆解后逐维调用 `breakdown_*` 提示词）与资产沉淀；`breakdown_asset_service.go` 负责资产 CRUD 与应用（文风资产写目标项目 `style_text`，其余记录应用计数）。执行器用 `activeSet` 去重，运行参数固化在 `config_json`。

**取舍**

产出为可读文本报告而非结构化图谱：便于作者直接阅读复制，代价是不能做维度间自动关联查询。资产不随源项目删除，来源字段是快照；文风应用直接覆盖目标项目 `style_text`（截断 1000 字）。

## 16. 发布导出

**职责**

把库内作品按番茄发布口径规整成「贴上去就能发」的整书发布包：发布要素、逐章标题与纯文本正文、全本 TXT、发布体检清单。只读，不改作品数据。

**数据与接口**

读取 `projects`（`project_name`/`genre_code`/`synopsis_text`/`project_status`）、`volumes`（`volume_name`）、`chapters`（`chapter_name`/`content_text`/`chapter_status`/`chapter_order`）；不写任何表。

接口：`GET /publish/genre/list` → `[]PublishGenreVO`（23 条：男频 14 + 女频 9）；`POST /publish/export` → `PublishExportVO`。请求 `PublishExportREQ`：`project_ulid` 必填，`author_name` 可选（缺省用登录名），`chapter_ulid_list` 可选（空为全书）。

**实现要点**

`domain/publish.go` 定义 `PublishExportREQ/VO`、`PublishChapterVO`、`PublishIssueVO`、`PublishGenreVO` 与 `PublishGenreOptions()`（唯一分类事实源），级别常量 `PublishIssueError/Warn/Info`。

`service/publish_service.go` 的 `Export`：`mustOwnProject` → `exportChapters`（指定清单时 `ListByULIDList` 后过滤本项目并按 `chapter_order` 排序，空则 `ListByProject`）→ `volumeNameMap` → 逐章 `normalizePublishText` + `formatPublishChapterTitle` + `pkg.CountWords` → `buildPublishIssues` → `buildPublishFullText`。标题正则 `publishChapterTitlePattern` 剥掉开头已有的「第N章」（含全角数字与中文数字），空名退化为「第N章」。正文规整：CRLF 归一、全角空格转半角并裁行首尾、代码围栏整段剔除、空行剔除、行首 `#` 去符号留文字、去 `**`，一段一行。阈值常量：书名 4-16 字、简介 80-200 字、单章 2000 字。

`api/publish_api.go` 两个处理器：`GenreList` 直接返回 `GenreList()`，`Export` 绑定 JSON 后调服务。

**取舍**

规整只发生在导出视图，`chapters` 表原样保留，作者原稿可回溯；代价是每次导出都要重算标题与正文。分类表由后端单点定义，项目编辑的分类选择器与导出文案、体检判定共用，代价是新增分类要发版。`full_text` 与逐章正文有意重复，格式只在后端定义一处，前端直接下载，避免两处拼装漂移。体检只提示不硬拦，导出永远可用，发布决策留给作者；`chapter_ulid_list` 支持部分导出但前端只导出全书。完整口径见 [publish.md](publish.md)。
