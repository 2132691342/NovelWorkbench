# AI 子系统

## 1. 定位与边界

AI 能力按「单轮可控生成 + 服务端确定性校验」设计：用户给出意图，服务端装配最小充分上下文，模型流式产出，作者显式决定是否采纳。

| 维度 | 内容 |
| --- | --- |
| 协议 | OpenAI 兼容（`ai.ProtocolOpenAI` = `openai`）、Anthropic 原生（`ai.ProtocolAnthropic` = `anthropic`） |
| 调用形态 | 非流式生成、流式生成（可带工具声明）、连通性探测、候选重排、开书方案 |
| 业务能力 | 续写/整章、大纲与章纲、润色、去 AI 味、章节复审、章节摘要、开书方案、章节体检等工具 |
| 检索 | Manticore CJK ngram 词法双通道 + RRF 融合 + 可选对话模型重排 |

明确不做：

| 不做 | 原因与代价 |
| --- | --- |
| 向量检索 / embedding | 代码中没有 embedding 调用路径，只接对话协议。取舍：同义改写、跨语言查询召回弱；换来索引可全量重建、无额外模型成本、每次召回可解释 |
| AI 产出自动写入正文 | 模型输出只落 `chat_messages`；写入章节由前端显式触发，工作流则由 `apply` 步骤或人工审核触发 |

## 2. 模型网关

### 2.1 组成

| 符号 | 位置 | 职责 |
| --- | --- | --- |
| `ai.Client` | `backend/internal/ai/client.go` | 按 `ProviderSpec` 构造/复用 eino 对话组件，统一上报用量 |
| `ai.ProviderSpec` | 同上 | 单次调用所需的供应商快照；`APIKey` 明文只存在于内存 |
| `ai.UsageRecorder` / `ai.UsageRecord` | `backend/internal/ai/usage.go` | 用量上报接口，由 `service.ModelUsageService` 实现 |
| `ai.AssembleContext` / `ai.CondenseBlock` / `ai.RenderPrompt` / `ai.ComposeSystemPrompt` | `backend/internal/ai/prompt.go` | 上下文装配、单块收敛、模板渲染、系统消息组合 |
| `ai.BuiltinDomains` / `ai.BuiltinCommandCodeSet` / `ai.BuiltinCommandHashOf` | `backend/internal/ai/prompt_assets.go` + `domain_<流程>.go` | 22 条内置任务提示词、下线集合与出厂指纹 |
| `ai.ExtractEntityMentions` / `ai.ParseModelEntityItems` / `ai.MergeModelMentions` | `backend/internal/ai/entity_extract.go` | 正文实体词表匹配与模型补齐合并（见 [entity.md](entity.md)） |
| `ai.BaseSystemPrompt` | `backend/internal/ai/prompt_base.go` | 无身份提示词时的内置作者人格（704 字） |
| `ai.ToolSpec` / `ai.ToolInfos` / `ai.DecodeToolArguments` | `backend/internal/ai/toolcall.go` | 工具声明构造与参数解码 |

`ProviderSpec` 字段：`ProviderULID`、`ProviderName`、`ProtocolCode`、`BaseURL`、`APIKey`、`ChatModelName`、`Temperature`、`MaxTokens`、`Timeout`。密钥由 `ModelProviderService.specOf` 解封后传入，`ai` 包不接触存储。

### 2.2 实例缓存

`ProviderSpec.cacheKey()` 的格式串为 `%s|%s|%s|%s|%s|%.2f|%d|%d`，八个维度依次是：

```
providerULID | protocolCode | baseURL | chatModelName | sha256(apiKey)[:8] | temperature | maxTokens | timeout(ms)
```

密钥以摘要入键而非明文：换密钥后键变化，旧实例自然失效。`Client.chatModelOf` 用 `sync.RWMutex` 保护 `map[string]*providerModels`；缓存项 `chat == nil` 视为构造失败，下次重建。`StreamWithTools` 的 `WithTools` 返回新实例，**不写回缓存**，避免带工具与不带工具的请求互相污染。

### 2.3 协议适配

| 协议 | 常量 | eino 组件 | 备注 |
| --- | --- | --- | --- |
| OpenAI 兼容 | `openai` | `eino-ext/components/model/openai` | 适配 `/v1/chat/completions` 网关 |
| Anthropic 原生 | `anthropic` | `eino-ext/components/model/claude` | 保存时剥离 `base_url` 末尾 `/v1`（`ModelProviderService.SaveProvider`），SDK 自行拼 `/v1/messages` |

其他编码在 `buildChatModel` 返回 `unsupported protocol: <code>`。

缺省参数（`client.go` 常量）：`defaultMaxTokens = 2048`、`ceilingMaxTokens = 32000`（超填时钳制）、`defaultTemperature = 0.7`、`defaultTimeout = 120s`。

### 2.4 五种调用

| 方法 | 行为 | 用量上报 |
| --- | --- | --- |
| `Generate` | 非流式，返回 `*schema.Message` | `generateWith` 内一次 `record`：次数 + token + 耗时同一条 |
| `Stream` / `StreamWithTools` | 只取 `*schema.StreamReader`，不记账 | 流结束后调用方调 `RecordStreamUsage` / `RecordStreamFailure` 各一次 |
| `Probe` | 30s 超时，系统「你是连通性探针，只回复两个字。」+ 用户「回复：通」，回前 40 rune | 走 `Generate`，正常计费 |
| `Rerank` | 对话模型按候选 ID 重排，要求严格 JSON | 走 `Generate`，正常计费 |
| `GenerateBootstrapPlan` | 流式累积全文后一次性解析 JSON | 走 `Stream`，流结束补记 token |

「一次调用一条记录」是硬约定：`streamWith` 刻意不记账，避免出现「有调用次数、token 全为 0」的伪统计（`TestModelGatewayChain` 断言取流阶段 0 条记录）。

### 2.5 超时分层

推理模型思考常超过 2 分钟，任何「整体请求超时」都会把长流拦腰切断，因此按环节分层：

| 环节 | 约束 | 位置 |
| --- | --- | --- |
| `http.Client.Timeout` | 不设（该字段含读 body） | `newStreamHTTPClient` |
| 连接与首包 | 拨号 15s、TLS 10s、`ResponseHeaderTimeout` = 供应商超时 | 同上 |
| 连接池 | `MaxIdleConns=32`、`MaxIdleConnsPerHost=8`、`IdleConnTimeout=90s`、`KeepAlive=30s` | 同上 |
| `Generate` | `context.WithTimeout(callTimeout(spec))`：`spec.Timeout` 或 `defaultTimeout` | `generateWith` |
| `Stream` | 无单次超时，仅首包超时；生成时长由调用方 `ctx` 控制 | `streamWith` |
| 对话流空闲看门狗 | `chatStreamIdleTimeout = 6min` 无任何分片判网关已断 | `chat_stream.go` |
| 工作流单步 | `workflowStepTimeout = 10min` | `workflow_engine.go` |
| 开书方案 | `bootstrapPlanTimeout = 300s`、`bootstrapPlanMaxTokens = 8000` | `service/bootstrap_service.go` |

### 2.6 重排解析

`parseRerankIDs`（导出为 `ai.ParseRerankIDs` 供测试复用）：

1. 回复以 Markdown 代码围栏 ```` ``` ```` 开头 → 直接失败（拒绝包裹输出）。
2. 取首个 `{` 到末个 `}` 之间文本，`json.Unmarshal` 为 `{"ids":[...]}`。
3. ID 必须属于候选集且不重复，否则整体失败。
4. 模型未返回的候选按原顺序补在尾部，保证不丢候选。

失败即 fail-open：返回原顺序并给出说明 `rerun unavailable: <err>`（调用失败）或 `rerun fallback: <err>`（解析失败）。

### 2.7 开书方案

`GenerateBootstrapPlan` 不用 `Generate`：书名 + 卖点 + 卷章 + 角色 + 设定的结构化长输出在非流式下长时间不返回响应头，会被首包超时打断。改为流式累积后，首包很快到达，总时长由 `bootstrapPlanTimeout` 控制。

`ParseBootstrapPlan` 容忍代码围栏与前后解释，但要求 JSON 对象含 `project_name` 与至少一卷 `volume_list`。`BootstrapService.GeneratePlan` 在失败且章节数大于 `bootstrapMinChapterCount = 3` 时把规模缩半重试一次；`normalizeBootstrapPlan` 再按 `bootstrapMaxVolumeCount = 3`、`bootstrapMaxCharacterCount = 8`、`bootstrapMaxLoreCount = 10` 截断。方案先给作者预览，`/project/bootstrap/apply` 才在同一事务内落库。

## 3. 上下文装配

### 3.1 块优先级与预算

`buildContextBlocks`（`service/chat_context.go`）产出块，`ai.AssembleContext` 按优先级降序稳定排序：

| 优先级 | 常量 | BlockKey | 来源 | 单块上限（rune） |
| --- | --- | --- | --- | --- |
| 100 | `PriorityCurrentChapter` | `current_chapter` | `ref_chapter_ulid_list` 的第一项（当前编辑章） | 20000 |
| 90 | `PriorityExplicitRef` | `ref_chapter` / `ref_doc` / `ref_summary` / `ref_character` / `ref_lore` / `ref_session` | 其余 @ 引用 | 20000 |
| 70 | `PriorityRAG` | `rag` | 知识库召回切片 | 6000 |
| 60 | `PriorityChapterSummary` | `chapter_summary` | `loadNeighborSummaries`：当前章按 `chapter_order` 的相邻前/后章的 `chapters.summary_text` | 6000 |
| 50 | `PriorityCharacter` | `character` / `lore` | 项目全量角色卡与设定（`note` 排除） | 6000 |

上限常量：`blockRunesExplicit = 20000`、`blockRunesDefault = 6000`，判定条件为 `priority >= PriorityExplicitRef`。

历史**不进**上下文块：它以原生角色消息追加到消息序列，两处同时注入会让模型看到两份对话。工具结果同样不进块：它以原生 `tool` 消息回给模型。

两处「梗概」数据源不同，不可混用：对话的 `chapter_summary` 块取 `chapters.summary_text`（`ChatRepo.ListChapterMetaByProject` 只 `Select` 该列）；工作流的【前情摘要】取 `chapter_summaries` 表（`stepSummary` 写入）。改一处不会影响另一处。

### 3.2 收敛规则

`ai.AssembleContext(blocks)`：

1. `sort.SliceStable` 按优先级降序，同优先级保持输入顺序，输出确定。
2. 块间以 `\n\n` 分隔；`TrimSpace` 为空的块直接跳过。
3. **不按总预算丢弃**：所有非空块都进上下文，只在单块超上限时收敛。
4. 返回被收敛的 `BlockKey` 列表，`ChatService.Send` 据此打日志 `condensed_keys`。
5. `ai.CondenseBlock(content, priority)` 保留 `limit*3/5` 开头 + 省略标注 + `limit*2/5` 结尾；未超上限一个字符都不改。

取舍：上下文长度交给模型窗口与供应商计费承担，不换取「每块都缩成摘要」的信息损失——小说素材里被删掉的一句设定，模型就会编。

### 3.3 块文本格式

| 块 | 格式 |
| --- | --- |
| `current_chapter` / `ref_chapter` | `【当前章节】` / `【引用章节】` + 章节名 + 换行 + 正文 |
| `ref_doc` | `【引用文档】` + 文档名 + 换行 + 全量切片拼接 |
| `ref_summary` / `chapter_summary` | `【引用章节摘要】` / `【章节梗概】` + 摘要逐行拼接 |
| `ref_character` / `character` | `【角色卡】` + 每条 `姓名：{名}｜性格：{性格}｜背景：{背景}` |
| `ref_lore` / `lore` | `【设定条目】` + 每条 `设定名：{名}｜内容：{内容}` |
| `ref_session` | `【引用历史会话】` + 每条 `《{会话名}》` + 逐条归档 |
| `rag` | `【知识库召回】` + 每条 `《{文档名}》{切片}` |

### 3.4 单项截断

| 常量 | 值 | 作用 |
| --- | --- | --- |
| `characterPersonalityRunes` | 120 | 角色性格 |
| `characterBackgroundRunes` | 200 | 角色背景 |
| `loreContentRunes` | 300 | 设定条目内容 |
| `sessionNameRunes` | 20 | 会话名为空时用当前消息前 20 字回填 |

角色卡与设定这类「一行一条」的素材按上表收紧；章节正文与文档全文走首尾保留，不按此表截。

### 3.5 历史注入

历史**不按条数截取、不按 token 预算丢弃、不换摘要替代原文**，整段会话按原生角色逐条进消息序列。

`condenseHistory` 只处理单条超长正文：调用 `ai.CondenseText` → `ai.CondenseRunes(text, condenseHeadRunes, condenseTailRunes)`。

| 参数 | 值 | 含义 |
| --- | --- | --- |
| `condenseHeadRunes` | 2400 | 超长单条保留开头 |
| `condenseTailRunes` | 1600 | 超长单条保留结尾 |
| 阈值 | 4000 | 不超过 4000 rune 时原样注入 |

返回被收敛的条数供日志观测；原消息不被改写（测试断言 `longList[0].ContentText` 不变）。

### 3.6 @历史会话归档

`ref_session_ulid_list` 指向历史会话时，`loadSessionArchive` 用 `ai.ArchiveHistory` 导出逐条编号记录：

```
【历史会话归档】共 42 条，按时间顺序完整保留
1. 作者（2026-11-25T10:00:00+08:00）
这章开头太闷，重写
2. AI（2026-11-25T10:00:12+08:00）［工具：chapter_check］
……
```

角色标签由 `archiveRoleLabel` 映射：`assistant` → `AI`、`system` → `系统`、其余 → `作者`。引用当前会话自身返回 `ERR_INVALID_PARAM`「不能引用当前会话自身」。

## 4. 消息序列

### 4.1 顺序

`buildChatMessages(chatMessageInput)`（`service/chat_context.go`）：

| 顺序 | 角色 | 内容 |
| --- | --- | --- |
| 1 | `system` | `ai.ComposeSystemPrompt(systemPromptText, styleText)`：身份提示词 + 可选「本项目文风约束」段 |
| 2 | `system` | `【上下文】\n{contextText}`，为空整条省略 |
| 3 | `system` | 命中的任务提示词渲染结果，为空整条省略 |
| 4… | 原生角色 | 历史逐条，`chatRoleOf` 映射 |
| 末 | `user` | 去掉斜杠命令后的正文 |

`chatRoleOf`：`assistant` → `Assistant`；`system` → `System`；其余（含未知值）→ `User`。

关键约束：**注入内容一律系统级，用户输入一律用户级**。约束与要求因此可区分，界面也不会把上下文误显示成作者发言。

### 4.2 工具往返

`streamChat` 最多 `chatToolRoundLimit = 4` 轮：

```
streamOnce → 无 tool_calls → 落库，done.tool_code_list = 本轮全部编码
           → 有 tool_calls → 执行 → assistant(tool_calls) + tool(result) 追加 → 再流一轮
```

防打转四道机制：

1. 轮数上限 4，超限时若已有正文则照常交付并停止继续调用工具，无正文则发 `error`「工具调用次数过多，已中止本轮生成」。
2. `toolCallSignature` 记录上一批调用的 `名称 + 参数`；同一签名再次出现说明模型原地打转，置 `toolInfoList = nil` 逼它用已有事实作答。
3. 同一轮里「相同工具 + 相同参数」只执行一次，其余复用首次结果（`seenMap`）。
4. 模型看不到章节 ULID，`invokeModelToolCall` 由服务端补齐：未给章节则用当前章，正文缺省用当前章正文，检索词缺省用作者原话。

单个工具失败不中止对话：失败原因写进 `tool` 消息，由模型自行说明。

### 4.3 提示词解析

`PromptService.Resolve` → `resolveSlashCode`（`service/prompt_helper.go`）：

1. 请求体 `prompt_code` 非空 → 直接用它，正文原样保留（含斜杠）。
2. 否则 `parseSlashToken`：trim 后须以 `/` 开头，取到首个空白符为止，返回编码与剥离后的正文。
3. 编码属于写作台保留动作（`domain.IsReservedActionCode`：`help`/`clear`/`new`/`attach`/`copy`/`check`/`focus`/`snapshot`）→ 按自由对话处理，正文原样保留。
4. 编码解析失败（不存在或已停用）→ 返回业务错误「提示词不存在或已停用: {code}」，不会静默降级成自由对话。

边界：命令后必须跟空白。`parseSlashToken` 在 `end < 0` 时返回空编码与空正文，因此单独一条 `/polish` 不命中提示词，按自由对话处理（提示词侧正文为空串，库内用户消息仍保存原始输入）。

## 5. 提示词

### 5.1 两类

| 种类 | `prompt_kind_code` | 是否内置 | 下发位置 |
| --- | --- | --- | --- |
| 身份提示词 | `system` | 不内置，作者自建 | 消息序列第 1 条，经 `ComposeSystemPrompt` 与项目文风合并 |
| 任务提示词 | `command` | 内置 22 条 | 消息序列第 3 条，渲染后独立下发 |

`PromptService.SystemPromptOf` 的解析顺序：请求显式 `system_prompt_code` → 启用的全局默认身份提示词（`GetDefaultSystem`：`scope_code='global' AND prompt_kind_code='system' AND enabled_flag=true`，`ORDER BY sort_order ASC, created_at ASC`）→ `ai.BaseSystemPrompt`。`pickSystemPromptText` 对「查询失败」「正文空白」同样回退内置人格，绝不返回空串。

作用域：`resolveByCode` 先查 `(project, code)`，再查 `(global, code)`，`pickPromptByScope` 只认启用行；都未命中返回「提示词不存在或已停用」。列表页用 `isOverriddenGlobalPrompt` 给被项目版覆盖的全局提示词打 `overridden_flag`。

### 5.2 占位符

白名单 `ai.BuiltinPlaceholders` 四个键：`user_input`、`chapter_content`、`context`、`prompt_code`。

- `RenderPrompt` 用包级预编译正则 `\{\{\s*(\w+)\s*\}\}` 替换，缺失键替换为空串。
- 保存时 `validatePromptPlaceholders` 调 `ai.TemplatePlaceholders`，白名单外占位符直接 `ERR_INVALID_PARAM`——渲染成空串等于静默丢上下文，必须保存期拦下。
- 作者要注入长资料用 `@` 引用，不把资料塞进模板正文。

### 5.3 播种与指纹

`PromptService.SeedDefaults` 先 `dropRetiredBuiltins` 再逐条 `seedOne`：

| 情况 | 处理 |
| --- | --- |
| `(global, "", code)` 不存在 | 插入，`builtin_flag=true`、`enabled_flag=true`、写入 `asset_hash_text` |
| `customized_flag = true` | 不动（作者改过的行不被冲掉） |
| `asset_hash_text` 与出厂指纹一致 | 不动 |
| 其余 | 覆盖名称/种类/域/分类/说明/正文/排序号，并写新指纹 |

`ai.PromptAssetHash` 以 `\x1f` 连接 `prompt`、`prompt_code`、`prompt_name`、`prompt_kind_code`、`category_code`、`description_text`、`sort_order`、`prompt_text` 后取 sha256 十六进制。

`isRetiredBuiltin` 判据：编码不在 `BuiltinCommandCodeSet()` 中，**或**种类不是 `command`——内置身份提示词因此会在播种时被清掉，作者自建行不受影响。清理范围是 `ListBuiltin` 的查询口径：`scope_code = 'global' AND builtin_flag = true`。内置提示词不可删（`Delete` 返回「内置提示词不允许删除，可停用」），编码/作用域/种类不可改；正文改回出厂内容会把 `customized_flag` 重新置回 `false`。

## 6. 无向量检索

### 6.1 前提与取舍

| 原则 | 落地 |
| --- | --- |
| 权威原文在 PostgreSQL 与 MinIO | Manticore 索引是可重建投影，可全量回灌 |
| CJK ngram 解决中文子串与专名 | `ngram_len='1' ngram_chars='cjk'` |
| 模型只在候选有限时参与重排 | `maybeRerank` 全链路 fail-open |
| 检索过程可解释 | `domain.KnowledgeSearchTrace` 输出查询词、候选数、入选 ID、通道、重排说明 |

代价：纯词法对「换个说法问同一件事」召回弱；缓解手段是 2-gram 切分 + 双通道 + 可选重排，而非引入 embedding。

### 6.2 索引链路

```mermaid
flowchart LR
  U["上传文档"] --> M["MinIO 原文<br/>object_key = doc_ulid"]
  M --> D[("knowledge_documents<br/>pending")]
  D --> Q["RabbitMQ 索引队列"]
  Q --> X["提取文本 txt/md/docx/pdf"]
  X --> S["滑窗切片"]
  S --> H["sha256 内容哈希<br/>同哈希复用 chunk_ulid"]
  H --> P[("knowledge_chunks")]
  H --> MC["Manticore nw_chunks"]
  MC --> I["status=indexed"]
```

| 环节 | 位置 | 要点 |
| --- | --- | --- |
| 上传 | `KnowledgeService.Upload` | 原文写 MinIO（对象键 = `doc_ulid`），文档行 `pending`，投递索引任务；落库失败回滚对象 |
| 任务投递 | `enqueueIndexJob` | 先写 `jobs` 行（`queued`）再投递 RabbitMQ；投递失败把该行置 `failed` 并返回 `ERR_STORAGE`，调用方把文档置 `failed` |
| 文本提取 | `extractDocumentText` | txt/md 直读剥 BOM；docx 读 `word/document.xml`；pdf 纯 Go 解析 |
| 切片与复用 | `indexDocument` | 同哈希且未被占用的切片复用原 `chunk_ulid`，否则新建 |
| 落库与索引 | `repo.WithTx` + `syncManticoreChunks` | 事务内先删该文档旧切片再插新切片；Manticore 侧先删该文档全部行再逐条 INSERT |
| 状态 | `UpdateDocument` | 置 `indexed`，写 `chunk_count` 与 `total_token_count` |

失败处理：`handleIndexJob` 先把文档置 `indexing`，然后 `attempt = 0..maxIndexRetryCount`（共 4 次尝试，第 n 次重试前等待 n 秒），仍失败则文档与 `jobs` 行都置 `failed`、原因截断 500 rune、消息 ack（避免毒消息阻塞队列）；文档已删除的滞留消息直接 ack。查询文档时出错则 `return err` 让队列重投。索引成功与失败都给项目所有者发站内通知（成功链 `/knowledge`）。

Manticore 同步失败不阻断索引：`syncManticoreChunks` 出错只记 warn「Manticore 同步失败，keyword 通道降级」，文档仍置 `indexed`——切片已落 PostgreSQL，可用 `rebuildManticoreIndex` 回灌补齐。

### 6.3 切片

`chunkText(text, chunkSize, overlap)`（`service/knowledge_worker.go`）：

- 配置默认 `chunk_size = 800`、`chunk_overlap = 120`（`configs/config.yaml` 的 `app` 段）。
- 以 rune 为单位；窗口 `chunkSize`，步进 `chunkSize - overlap`。
- 边界优先：`lastBoundary` 在窗口内从后往前找 `\n`、`。`、`！`、`？`、`；`、`!`、`?`、`;`，命中位置大于 `chunkSize/2` 时在此断开，否则硬切。
- `end - overlap <= start` 时下一窗起点取 `end`；空片段丢弃。

### 6.4 表结构

`ensureManticoreSchema` 执行：

```sql
CREATE TABLE IF NOT EXISTS nw_chunks(
  chunk_ulid string, doc_ulid string, project_ulid string, chunk_text text
) charset_table='non_cjk,0..9,A..Z->a..z,a..z' ngram_len='1' ngram_chars='cjk'
```

表名取 `manticore.table_chunks`（默认 `nw_chunks`），为空回退 `nw_chunks`。启动时 `SHOW CREATE TABLE` 检查是否含 `ngram_len`，不含则 `DROP` → 重建 → `rebuildManticoreIndex` 从 `knowledge_chunks` 回灌。初始化或回灌失败只记告警，检索降级，不阻断启动。

### 6.5 查询词与双通道

`extractQueryTerms`：CJK 连续串按 2-gram 切分（`0x4e00`–`0x9fff`），拉丁串按字母数字聚合后转小写，去重保序；结果为空时退化为整串。

| 通道 | MATCH 表达式 | 特点 |
| --- | --- | --- |
| `term` | `"词1" | "词2" | …` | 逐词 OR，召回面广 |
| `phrase` | `"完整查询"` | 整串匹配，精度高 |

两条 SQL 恒带 `project_ulid` 过滤；传 `doc_ulid_list` 时追加 `AND doc_ulid IN (…)`；`ORDER BY score DESC LIMIT topK`，`score` 取 `WEIGHT()`。

模式归一（`normalizeSearchMode`）：`hybrid` 走双通道，其余一律按 `keyword`。

### 6.6 融合与重排

`SearchWithTrace`：

1. `keyword` 只跑 `term` 通道，失败直接返回 `ERR_STORAGE`。
2. `hybrid` 跑 `term` + `phrase`，单通道失败降级到另一条，两条都失败返回 `ERR_STORAGE`。
3. RRF 融合（`fuseSearchResults`，`rrfRankConstant = 60.0`）：

   $$score = \sum_{\text{channel}} \frac{1}{60 + rank}$$

   同切片跨通道命中累加得分并标 `source_mode = hybrid`；融合取 `topK + 8` 条作为重排候选。
4. 可选重排（`maybeRerank`）：候选为 `chunk_ulid` + 截断 160 rune 的文本；`context.WithTimeout` 8s；命中项标 `hybrid`。
5. 最终截断 TopK。默认条数 `resolveRAGTopK`：应用配置 `rag_top_k`（`setting_service.go` 播种 6，区间 1–20）> 全局配置 `app.rag_top_k`（缺省 6）。

### 6.7 降级

| 级别 | 触发 | 行为 | `trace.rerank_note` |
| --- | --- | --- | --- |
| 1 | 无候选 / `aiClient` 或 `providerSvc` 为 nil | 按检索得分截断 | 未配置重排模型，按检索得分排序 |
| 2 | `DefaultChatSpec` 失败 | 跳过重排 | 重排跳过：{err} |
| 3 | 调用失败 / JSON 非法 / ID 非法 | 沿用原顺序 | rerun unavailable / rerun fallback |

| 异常 | 行为 |
| --- | --- |
| Manticore 不可用 | 检索返回 `ERR_STORAGE`；对话链路捕获后降级为空 RAG，不阻断生成（`loadContextInput` 只打 warn） |
| 文档未索引完成 | 切片未入 Manticore，不参与召回 |
| 无命中 | 上下文不含 `rag` 块，模型仍基于章节与设定作答 |
| 显式引用读取失败 | 直接报错（用户明确要求，不静默忽略） |

## 7. 流式协议

### 7.1 事件

`domain.ChatStreamEventDTO`（`domain/chat.go`）：

| 字段 | 类型 | 说明 |
| --- | --- | --- |
| `seq` | int64 | 事件序号，从 1 单调递增（`chatEventWriter.seq` 自增） |
| `event_type` | string | `thinking` / `chunk` / `done` / `error` |
| `session_ulid` | string | 会话 ULID |
| `message_ulid` | string | 助手消息 ULID（流开始前即分配，落库复用同一值） |
| `content_text` | string | 增量思考（thinking）、增量正文（chunk）或完整回复（done） |
| `reasoning_text` | string | 完整思考过程，仅 `done` |
| `reference_list` | []KnowledgeChunkVO | RAG 召回依据，仅 `done`；nil 归一为空数组 |
| `tool_code_list` | []string | 本轮实际执行的工具编码，仅 `done`；nil 归一为空数组 |
| `error_message` | string | 错误说明，仅 `error` |

### 7.2 序列

| 阶段 | 事件 |
| --- | --- |
| 思考中 | `thinking`：推理模型 `ReasoningContent` 每片一条，仅模型返回时出现 |
| 生成中 | `chunk`：每片一条，空片跳过 |
| 取流失败 | `error`：`AI 生成启动失败：{err}` |
| 生成中断 | `error`：`AI 生成失败，请稍后重试` |
| 工具调用解析失败 | `error`：`工具调用解析失败，请重试` |
| 空闲超时 | `error`：`模型长时间无响应，请重试或换用响应更快的模型` |
| 助手消息落库失败 | `error`：`回复保存失败，请重试` |
| 正常结束 | `done`：完整文本 + `reasoning_text` + `reference_list` + `tool_code_list` |

### 7.3 错误边界

由 `sseChatWriter.started` 判定（`api/chat_api.go`）：

| 情况 | 表现 |
| --- | --- |
| 流开始前失败（鉴权、项目校验、提示词解析、会话校验、历史读取、上下文装配、供应商不可用） | 响应头未提交 → JSON 错误包络 |
| 流开始后失败 | HTTP 已是 200 → 只能下发 `error` 事件并记服务端日志 |

`ChatService.Send` 约定一致：流前失败返回 error，流后失败返回 nil（只发事件）。

### 7.4 心跳与代理

| 项 | 值 |
| --- | --- |
| 心跳间隔 | `chatPingInterval = 15s`，每个非空 chunk / 思考片 / 工具分片后重置 |
| 心跳格式 | `: ping\n\n` |
| 事件格式 | `data: {json}\n\n` |
| 响应头 | `Content-Type: text/event-stream; charset=utf-8`、`Cache-Control: no-cache`、`X-Accel-Buffering: no` |
| 服务写超时 | `server.write_timeout_sec: 0`（不限） |
| nginx | `/api/` 段关闭 `proxy_buffering`，`proxy_read_timeout 3600s` |

客户端断开 → 请求 `ctx` 取消 → `streamOnce` 返回 `ok=false` → 不落助手消息（用户消息保留），仍按失败调用上报一次用量。

### 7.5 token 估算

`estimateTokenCount(inputRunes, outputRunes) = int((input + output) × 0.75)`。用于用户消息与助手消息的 `token_used_count`；真实用量以供应商返回为准（见 §8）。入参 rune 数由 `countMessagesRunes` 累加消息序列的 `Content`。

## 8. 用量统计

`ai.UsageRecord`：`ProviderULID`、`ProviderName`、`ModelName`、`CallTypeCode`（`ai.CallTypeChat = "chat"`）、`SuccessFlag`、`UsageKnownFlag`、`PromptTokens`、`CompletionTokens`、`LatencyMs`。

流式用量由 `ai.StreamUsage` 汇总：`Add` 吸收每个分片的 `ResponseMeta.Usage`，输入/输出各取**最大值**（末包为最终值）；全程未出现用量则 `TokenUsage()` 返回 nil，调用方按「用量未知」上报。

`ModelUsageService`：

| 环节 | 说明 |
| --- | --- |
| 缓冲键 | `statDate \| providerULID \| modelName \| callTypeCode`（`statDate` 为本地日期 `2006-01-02`） |
| 累加 | `call_count`、`success_count`、`fail_count`、prompt/completion/total tokens、`latency_ms_sum`；`UsageKnownFlag=false` 时另加 `unknown_usage_count`，token 记 0 |
| 刷新 | `usageFlushInterval = 5s`；ctx 取消时最后落库一次 |
| 落库 | `usageRepo.UpsertIncrement` 按唯一维度（`uk_mus_dim`）冲突累加 |
| 失败 | 仅告警，缓冲丢弃，避免无限增长 |

`Overview`（`GET /model/usage/overview`，需 `system:usage:read`）：按日趋势（缺失日期补零）、按供应商、按模型、区间总计、按调用数加权的平均延迟（整数运算）、成功率。查询区间缺省近 14 天，非法日期回退默认，起止倒置自动纠正；查询前先 `Flush`。

耗时口径：流式调用的 `LatencyMs` 取「首包 → 流结束」；未收到任何分片时退回「发起 → 结束」。

## 9. 安全边界

| 项 | 实现 |
| --- | --- |
| 密钥存储 | `pkg.SealSecret` / `pkg.OpenSecret`：AES-256-GCM，密钥材料经 SHA-256 派生，输出 `base64(nonce|密文)` |
| 密钥不外泄 | `ModelProviderDO.APIKeyCipher` 标 `json:"-"`；VO 只给 `api_key_masked` 与 `api_key_configured` |
| 密钥掩码 | `maskSecret`：长度 ≤10 → `****`，否则前 4 + `***` + 后 3；解密失败显示「无法解密，请重新填写」 |
| 明文生命周期 | 仅存在于 `specOf` 解封后的 `ProviderSpec.APIKey` 与 `cacheKey` 的 sha256 摘要中 |
| 写权限 | `/model/provider/*`、`/model/catalog/*` 需 `system:model:manage`；`/model/capability` 对所有登录用户开放 |
| 提示词写权限 | `/prompt/save`、`/prompt/delete` 需 `prompt:manage`；`/prompt/list`、`/prompt/detail`、`/prompt/resolve` 登录即可 |
| 项目隔离 | Manticore 查询恒带 `project_ulid`；检索入口先 `mustOwnProject` |
| 引用归属 | 引用章节/摘要/角色/设定须属当前项目；引用文档须属当前项目或全局库（`project_ulid = "0"`）；引用会话须属当前用户 |
| 私人笔记 | `lore_type_code = note` 不进上下文；显式引用直接返回「创作笔记不能引用给 AI」 |
| 审计 | `ai/chat`、`ai/workflow/<步骤类型>`、`ai/bootstrap/plan` 各一条 `ai_call` span，只记模型名、提示词字符数、token 与耗时，**不落提示词正文** |
| 产出落点 | AI 回复只写 `chat_messages`；写入章节需前端显式操作或工作流 `apply`/审核通过 |
