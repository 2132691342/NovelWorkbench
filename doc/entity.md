# 正文实体识别

## 1. 定位与边界

正文实体识别把「正文里出现了谁、什么物品、什么地点」变成一份可查询的区间索引（`entity_mentions`），供编辑器高亮、伏笔章节定位回填与后续关系发现共用。抽取分两步：服务端按项目角色卡与设定条目的名称/别名做确定性最长匹配，必要时再由模型补齐未命中的专名。

明确不做：

| 不做 | 原因与代价 |
| --- | --- |
| 独立 NER 模型 | 不引入额外模型与部署依赖；确定性词表匹配可复现，模型只做补全且失败即降级 |
| 自动改写关系表 / 事实表 | 只回填伏笔的埋设/回收章节定位（只补空字段），角色关系与时间事实仍由作者维护 |
| 跨章节实体消歧 | 同名异人、同一人物的不同称呼不做归并；实体 ULID 只指向词表里精确命中的角色卡或设定条目 |

## 2. 核心机制

### 2.1 词表装配

`service/workflow_extract.go` 的 `buildEntityLexicon` 从两张表构造词表（抽取接口与工作流 `extract` 步骤共用）：

| 来源 | 表面名 | 类型 | 置信度 |
| --- | --- | --- | --- |
| `characters.character_name` | 姓名 | `character` | 0.9 |
| `characters.alias_text`（按 `,`、`，`、`、`、`;`、`；` 拆分） | 每个别名 | `character` | 0.75 |
| `lore_settings.lore_name`（跳过 `note`） | 设定名 | `lore_type_code` 原值（`world`/`rule`/`item`/`place`/`event`） | 0.9 |

角色与设定都指向各自 ULID（`character_ulid` / `lore_ulid`）。创作笔记（`note`）不进入词表——它是作者私人内容，不应被识别进正文索引。

### 2.2 确定性匹配

`ai/entity_extract.go` 的 `ExtractEntityMentions`：

1. 词表按表面名 rune 长度降序、类型升序、文本升序排序，保证最长名优先（「林澈之母」不被「林澈」截断）。
2. 从正文第 0 个 rune 起逐个位置尝试命中；命中即记录区间并跳过该段长度，保证**非重叠**。
3. 偏移一律按 **rune** 记录（`start_offset` 含、`end_offset` 不含），与 CodeMirror 文档偏移的换算在前端 `entityHighlight.ts` 完成。
4. 每条提及带原文上下文短引（前后各 12 个 rune，`source_quote_text`）。

### 2.3 模型补齐

`EntityService.Extract` 在 `use_model_flag=true` 时调用模型补齐规则未命中的专名：

1. 取当前用户默认模型（`ChatSpecOf`），90s 超时。
2. 提示词列出已命中名称（要求不重复），正文截断 12000 rune，要求输出 JSON 数组 `[{"surface_text","entity_type_code","quote_text"}]`。
3. `ai.ParseModelEntityItems` 容忍代码围栏与前后解释，把中文类型名（角色/地点/物品/规则/体系/事件/世界）归一为编码，非法 JSON 返回空列表。
4. `ai.MergeModelMentions` 把新专名按原文定位并入：跳过与既有区间重叠或已存在的项，置信度 0.6，未命中词表的项 `entity_ulid` 为空。
5. 模型调用失败只记告警，保留规则匹配结果（`model_used_flag=false`）。

### 2.4 持久化与伏笔回填

`Extract` 默认 `persist_flag=true`：`EntityRepo.ReplaceByChapter` 单事务删该章旧提及并插入新列表（空列表等价清空）。写入后调用 `backfillHookChapters`：

- 伏笔 `description_text` 包含任一命中表面名（rune 长度 ≥ 2）即视为相关；
- `setup_chapter_ulid` 为空且状态为 `planned` → 写入本章并推进为 `planted`；
- `payoff_chapter_ulid` 为空且状态为 `planted`/`echoed` → 写入本章并推进为 `echoed`；
- 已有值不覆盖（人工填写优先）。

### 2.5 编辑器高亮

前端 `views/Workspace/entityHighlight.ts` 提供两个 CodeMirror 6 扩展：

| 扩展 | 实现 | 说明 |
| --- | --- | --- |
| 实体高亮 | `StateField` + `EditorView.decorations` | `setEntityMentionsEffect` 注入提及列表，`setEntityHighlightOptionsEffect` 注入开关与样式；rune 偏移经 `runeOffsetToDocOffset` 换算为 UTF-16 文档偏移；按 `entity_type_code` 套 `cm-nw-entity-<类型>` 类，`title` 显示实体名与类型 |
| 对白高亮 | `ViewPlugin` | 正则匹配 `“…”` 与 `「…」` 加 `cm-nw-dialogue` 浅底 |

`ChapterEditor.vue` 在章节载入时调用 `/entity/extract`（默认只跑规则匹配，不调模型），正文变化后 4 秒防抖重抽。顶部梗概区展示实体总数与按类型分组的小徽标。样式项在编辑器「排版」抽屉里可选：下划线 / 底色 / 斜体 / 加粗（`editorSettings.entity_style_code`，落 `localStorage`）。

## 3. 数据与接口

### 3.1 表结构

`entity_mentions`（`domain/entity.go`）：

| 列 | 类型 | 说明 |
| --- | --- | --- |
| `mention_ulid` | `varchar(40)` 主键 | `ENT_` 前缀 |
| `project_ulid` | `varchar(40)` 索引 | 所属项目 |
| `chapter_ulid` | `varchar(40)` 索引 | 所属章节 |
| `surface_text` | `varchar(128)` | 正文中的原始文本 |
| `entity_type_code` | `varchar(16)` 索引 | `character` / `world` / `rule` / `item` / `place` / `event` / `note` |
| `entity_ulid` | `varchar(40)` 索引 | 角色卡或设定条目 ULID（模型补全未命中时为空） |
| `start_offset` / `end_offset` | `bigint` | rune 偏移，左闭右开 |
| `confidence_value` | `decimal` | 置信度 0–1 |
| `source_quote_text` | `text` | 原文上下文短引 |

### 3.2 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/entity/extract` | 抽取章节实体：`project_ulid`、`chapter_ulid` 必填，`content_text` 可覆盖正文，`use_model_flag` 控制是否调模型，`persist_flag` 控制是否写回（缺省写回） |
| POST | `/entity/list` | 查询章节已落库提及，可按 `entity_type_code` 过滤，回填 `entity_name` |

### 3.3 工具与工作流

- 内置工具 `entity_extract`（`ai/builtin_tools.go`，排序 70）：`service/tool_executor.go` 的 `runEntityExtract` 复用词表匹配，列出名称、类型、ULID 与偏移；模型未给章节时由服务端补齐当前章，结果写回 `entity_mentions`。
- 工作流步骤类型 `extract`（`domain.WorkflowStepTypeExtract`）：三个内置模板都在末尾追加了「实体抽取」步骤；`WorkflowService.stepExtract` 对章节当前正文做确定性抽取并写回，失败不阻断运行。

## 4. 边界情况与取舍

- 项目删除时 `ProjectCascadeDeps.EntityRepo` 清 `entity_mentions`；章节删除时 `ChapterService.Delete` 同事务清理该章提及。
- 偏移与原文不一致（例如模型返回的 `surface_text` 在正文中不存在）的项会被 `MergeModelMentions` 直接丢弃；正文被改后旧提及在编辑器里按新文本偏移高亮可能错位，下一次防抖重抽会覆盖修正。
- 抽取只识别词表与模型给出的「专名」，不解析代词与称谓（「他」「师父」），因此不能替代人工核对。
- 选择「词表优先、模型补充」而非纯模型抽取：前者结果可复现、零成本、失败可降级；代价是词表外专名需要模型开关或作者补角色卡/设定。
- 伏笔回填只推进状态、只补空章节字段，避免覆盖作者手工维护的账本。
