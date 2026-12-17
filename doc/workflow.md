# 自动化工作流

## 1. 定位

工作流把「提示词 + 上下文 + 确定性校验 + 人工审核」编排成有状态任务，解决「这一批章节怎么稳定产出」。

| 维度 | 单轮对话 | 工作流 |
| --- | --- | --- |
| 执行者 | 人反复提问、复制、粘贴 | 执行器连续跑，人只在审核点决定 |
| 质量约束 | 靠作者临时写在提示词里 | 字数、体检分、复审结论作为门禁 |
| 可追溯 | 会话历史 | 每章每步恰好一条 `workflow_steps` 记录 |
| 失败处理 | 人重说一遍 | 步骤失败可重试，整轮可从断点继续 |

状态与步骤记录落 PostgreSQL 三张表：`workflow_templates`、`workflow_runs`、`workflow_steps`。执行器是进程内 goroutine（`workflowRunner`），步骤定义是代码里的数组，不引入外部编排引擎。

## 2. 模板与步骤类型

### 2.1 内置模板

`workflowTemplateSeedList`（`service/workflow_template.go`）定义三条：

| 模板编码 | 名称 | 排序 | 步骤序列 |
| --- | --- | --- | --- |
| `chapter_draft` | 逐章成稿 | 10 | 写正文(`draft`,`chapter`) → 量化体检(`check`) → 按问题修订(`revise`,`polish`,`skip_when_pass`) → AI 复审(`review`,`review`) → 人工审核(`human_review`) → 定稿入库(`apply`) → 生成摘要(`summary`,`summary`) → 实体抽取(`extract`) |
| `chapter_polish` | 存量打磨 | 20 | 润色改写(`draft`,`polish`) → 量化体检(`check`) → 按问题修订(`revise`,`polish`,`skip_when_pass`) → 人工审核(`human_review`) → 定稿入库(`apply`) → 实体抽取(`extract`) |
| `chapter_deai` | 批量去 AI 味 | 30 | 去 AI 味改写(`draft`,`deai`) → 量化体检(`check`) → 人工抽检(`human_review`) → 定稿入库(`apply`) → 实体抽取(`extract`) |

`SeedDefaults` 按 `template_code` 同步：不存在则插入（`builtin_flag=true`）；存在且 `step_schema_json`、名称、说明任一不同则覆盖三者与排序号。**模板结构由代码定义**，数据库里的旧模板不会与执行引擎错配。

### 2.2 步骤类型

`domain.WorkflowStepType*`：

| 编码 | 常量 | 执行者 | 作用 | 消耗模型 |
| --- | --- | --- | --- | --- |
| `draft` | `WorkflowStepTypeDraft` | AI | 取提示词 + 上下文，生成正文写入 `candidate_text` | ✅ |
| `check` | `WorkflowStepTypeCheck` | 服务端 | `ai/check.AnalyzeWithRules` 确定性体检（含工艺规则库覆盖值），产出分数与结论 | — |
| `revise` | `WorkflowStepTypeRevise` | AI | 与 `draft` 同一条代码路径，`skip_when_pass=true` 时达标跳过 | ✅ |
| `review` | `WorkflowStepTypeReview` | AI | 输出严格 JSON 结论（`parseReviewVerdict` 容错） | ✅ |
| `human_review` | `WorkflowStepTypeHumanReview` | 人 | 阻塞运行，等待通过或退回 | — |
| `summary` | `WorkflowStepTypeSummary` | AI | 生成摘要写入 `chapter_summaries`（`pending`） | ✅ |
| `apply` | `WorkflowStepTypeApply` | 服务端 | 候选正文写回章节（覆盖前留快照） | — |
| `extract` | `WorkflowStepTypeExtract` | 服务端 | 章节当前正文实体抽取（词表匹配），写回 `entity_mentions`；未配置仓储时跳过不阻断 | — |

步骤定义 `WorkflowStepDefDTO` 字段：`step_type_code`、`step_name`、`prompt_code`、`max_attempts`、`skip_when_pass`、`human_gate_flag`。执行器按 `step_type_code` 分支，`prompt_code` 为空时回退到运行参数或默认编码（`firstNonEmpty(stepDef.PromptCode, params.DraftPromptCode, "chapter")`）。`max_attempts` 与 `human_gate_flag` 是模板上的声明字段：执行器不按 `max_attempts` 自动重试（失败即 `failRun`，重试走 `POST /workflow/run/retry`），门禁判定只看 `step_type_code == human_review` 与 `review_gate_flag`；落库的 `attempt_count` 恒为 1。

步骤状态 `domain.WorkflowStepStatus*`：`queued`、`running`、`success`、`failed`、`skipped`、`rejected`。

关键设计：

- **候选正文与章节正文分离**。AI 产出落在 `workflow_runs.candidate_text`，只有 `apply` 步骤或审核通过才写回 `chapters`。
- **体检确定性**。同一段正文永远得到同一分数，作者可自行验证门禁。
- **修订按需触发**。`skip_when_pass=true` 且上一步体检分 ≥ `gate_score` 时记 `skipped`，不浪费模型调用。
- **起草类只收正文**。`draft`/`revise` 用 `workflowBodyOnlySystemPrompt` 作系统消息；`review`/`summary` 用 `workflowGenericSystemPrompt`。

## 3. 一次运行的推进

```mermaid
stateDiagram-v2
  [*] --> queued: 创建运行
  queued --> running: 执行器取到任务
  running --> running: 本章步骤推进
  running --> waiting_review: 到达人工审核门禁
  waiting_review --> queued: 审核通过（先入库，步骤下标 +1）
  waiting_review --> queued: 审核退回（下标归零，带意见重跑）
  running --> succeeded: 全部章节完成
  running --> failed: 步骤失败或章节不存在
  running --> paused: 步骤边界响应暂停
  paused --> queued: 继续
  queued --> canceled: 取消
  running --> canceled: 取消
  waiting_review --> canceled: 取消
  paused --> canceled: 取消
  failed --> queued: 重试
  failed --> canceled: 取消
```

状态名与 `domain.WorkflowRunStatus*` 一致：`queued` / `running` / `waiting_review` / `succeeded` / `failed` / `canceled` / `paused`。`isWorkflowRunActive` 只把 `queued`、`running`、`waiting_review` 视为活跃（可暂停）。

`Cancel` 的判据是「非 `succeeded` 且非 `canceled`」：它直接写 `canceled` + `finished_at` 并落审计，不等执行器；执行器在下一次 `stopRequested` 检查时看到 `cancel_requested_flag` 后退出，已入库章节保留。`Pause` 则只置 `pause_requested_flag`，状态变更由执行器在步骤边界完成。

推进细节：

1. **创建**：`POST /workflow/run/create` → `mustOwnProject` → 模板存在且启用 → `normalizeWorkflowParams` → `resolveChapterList` → 落库运行（`trace_id` 取 `X-Request-ID`，缺省新建 `TRC_`）→ `auto_start_flag` 为真时 `runner.start`。
2. **总时长**：`workflowRunMinTimeout = 60min` + 章节数 × `workflowRunPerChapter = 20min`，`context.WithTimeout` 包住整次执行。
3. **逐章**：`executeRun` 从 `current_index` 循环；`runChapter` 从 `current_step_index` 开始（审核恢复时不清零），每完成一步更新 `current_step_index`，本章全部完成后 `current_index + 1`、`finished_chapter_count` 前进、清空 `candidate_text` 与 `feedback_text`。
4. **审核门禁**：到达 `human_review` 且 `review_gate_flag` 为真时，`enterReviewGate` 插入一行 `running` 步骤并置运行 `waiting_review`，执行器 `return`（不占 goroutine）。`review_gate_flag` 为假时该步 `continue` 跳过。
5. **审核通过**：`Approve` → `applyCandidate`（留快照 + 写回 + 字数账目）→ `closeGateStep` 把门禁行原地改 `success` → 置 `queued`、`current_step_index + 1`、清 `candidate_text` → `runner.resume`。
6. **审核退回**：`Reject` → `closeGateStep` 改 `rejected` 并写退回意见 → 置 `queued`、`current_step_index = 0`、写 `feedback_text`、清候选与 `error_message` → `runner.start`。下一轮起草把意见拼进 `user_input`：「审核退回意见（必须解决）：…」。
7. **完成**：`finishRun` 置 `succeeded`、`finished_chapter_count = total_chapter_count`、写 `finished_at`，发站内通知（`notification_type_code = task`，`ref_type_code = workflow_run`）。

同一运行不并发执行：`workflowRunner.activeSet` 去重，重复 `start` 直接忽略。

## 4. 参数与项目默认值

### 4.1 运行参数

`WorkflowRunParamsDTO`，`normalizeWorkflowParams` 收敛：

| 字段 | 缺省 | 合法区间 | 作用 |
| --- | --- | --- | --- |
| `target_word_count` | `workflowDefaultTargetWords = 2500` | 300–20000 | 拼进起草 `user_input`：「本章目标 N 字左右。」 |
| `gate_score` | `workflowDefaultGateScore = 80` | 60–100 | 体检分达此值则 `skip_when_pass` 的修订步骤跳过 |
| `review_gate_flag` | `true`（nil 时补 true） | — | 是否保留人工审核门禁 |
| `new_chapter_count` | 0 | 0–50 | 无空白章时新建几章 |
| `chapter_ulid_list` | 空 | — | 显式指定目标章节，优先于自动探测 |
| `extra_requirement_text` | 空 | 截断 1000 字（`pkg.TruncateText`） | 作者补充要求 |
| `model_ulid` | 空 | — | 空则用发起人默认模型 |
| `system_prompt_code` | 空 | — | 定义在参数里，执行引擎当前不读取（起草/修订固定用 `workflowBodyOnlySystemPrompt`，复审与摘要用 `workflowGenericSystemPrompt`） |
| `draft_prompt_code` | 空 | — | `draft`/`revise` 步骤的兜底提示词编码（步骤自带 `prompt_code` 时优先） |
| `revise_prompt_code` | 空 | — | 定义在参数里，执行引擎当前不读取（修订步骤走 `stepDef.PromptCode`，为空时回退 `draft_prompt_code` 再回退 `chapter`） |
| `review_prompt_code` | 空 | — | `review` 步骤的兜底提示词编码 |

参数在创建时固化到 `params_json`，执行期只读——中途改参数会让已完成章节与后续章节标准不一致。

### 4.2 目标章节解析

`resolveChapterList` 按模板用途分流（`templateNeedsWrittenChapter`）：

| 模板 | 未显式指定章节时 | 都没有时 |
| --- | --- | --- |
| `chapter_draft` | 项目内空白章（`content_text` 为空） | 按 `new_chapter_count` 新建；为 0 报错「项目内没有空白章节」 |
| `chapter_polish` / `chapter_deai` | 项目内已有正文的章节 | 报错「项目内还没有写好的章节：本模板处理已有正文」 |

`createBlankChapters` 把新章挂到最后一卷（无卷则先建「第一卷」），章名 `第 N 章`、`chapter_status = draft`。

显式传入的 `chapter_ulid_list` 先校验每个章节属于该项目，否则 `ERR_INVALID_PARAM`「章节不属于该项目」。

### 4.3 项目级默认值

`projects` 表四个 `auto_*` 字段：`auto_target_word_count`（默认 2500）、`auto_gate_score`（默认 80）、`auto_review_gate_flag`（默认 true）、`auto_requirement_text`（≤1000 字）。

`QuickStart` 用 `quickStartParamsOf` 组装：请求显式字段覆盖项目默认；`mergeRequirementText` 把项目长期要求放前、本次追加要求放后（「本次额外要求：…」）。请求参数**不写回项目**。

### 4.4 一键开跑

`POST /workflow/run/quick_start`（`WorkflowQuickStartREQ`）是创建逻辑的薄封装：只需 `project_ulid`。

`resolveQuickTemplate` 决定模板：显式 `template_code` 优先；否则统计空白章与成稿数——有空白章或 `new_chapter_count > 0` → `chapter_draft`；只有成稿 → `chapter_polish`；都没有则报错「项目内还没有章节：请到创作规划加几章，或指定新建章节数」。手选章节时按选中章节的现状判断。

返回 `WorkflowQuickStartVO`：`run_vo`、`template_code`、`chapter_count`、`ready_flag`、`blocking_count`、`blocking_hint_list`（未就绪阻塞项前 3 条建议）。素材缺口不阻塞开跑，只把缺口带回。

## 5. 上下文装配

`chapterContextText`（`service/workflow_context.go`）为每步现装，每块独立取数、独立限长，取不到就跳过。

| 顺序 | 块标题 | 来源 | 上限常量 | 值 |
| --- | --- | --- | --- | --- |
| 1 | `【项目简介】` | `projects.synopsis_text` | — | 全量 |
| 2 | `【文风要求】` | `projects.style_text` | — | 全量 |
| 3 | `【项目整体要求】` | `params.extra_requirement_text` | `workflowContextRequirementMax` | 1000 字 |
| 4 | `【本章】` | `第 N 章 章节名` + 可选 `章节梗概：` | — | 全量 |
| 5 | `【人物关系】` | 关系边「谁—关系（备注）—谁」 | `workflowContextRelationMax` / `workflowContextRelationRunes` | 20 条 / 每条 40 字 |
| 6 | `【世界观设定】` | 按 `lore_type_code` 转中文，跳过 `note` | `workflowContextLoreMax` / `workflowContextLoreRunes` | 8 条 / 每条 120 字 |
| 7 | `【章节要求】` | 匹配本章的大纲章节点；匹配不到退到所属卷纲 | `workflowContextChapterRunes` | 600 字 |
| 8 | `【场景卡】` | 挂在该章节点下的场景卡「地点/冲突/目标/结果」 | `workflowContextSceneMax` / `workflowContextSceneRunes` | 3 条 / 每条 150 字 |
| 9 | `【前情摘要】` | 紧邻本章之前的 `chapter_summaries`，不足补后面 | `workflowContextSummaryMax` / `workflowContextSummaryRunes` | 5 条 / 每条 300 字 |
| 10 | `【待回收伏笔】` | 未回收且未放弃的 `foreshadow_hooks` | 硬编码 5 条 / 120 字 | — |

总量兜底：`condenseContextText` 在超过 `workflowContextTotalMaxRunes = 3000` 时保留首 `3/5` 与尾 `2/5`，中间标注「上下文过长，中间省略 N 字」。各块已单独限长，这一层只兜总量。

进入提示词的正文另受 `workflowChapterMaxRunes = 6000` 控制：`condenseChapterText` 超限时保留首 3/5 与尾 2/5，标注「中间省略 N 字」。前情摘要按**章节排序号距离**挑（`pickNeighborSummaries`）：先取 `order < currentOrder` 的（`before=true`），按距离升序，同距离按输入顺序；章序未知时按输入顺序近者优先。不按创建时间——批量跑中途重做旧章摘要时，「最近创建」会把第 2 章的摘要插进第 40 章的上下文。

上下文滚动：每章每步从库里重新装配，`summary` 步骤把事实写进 `chapter_summaries`（`summary_status_code = pending`），下一章的【前情摘要】自动包含它。规模上限由常量相加得出，不是估算：人物关系 20×40 + 世界观 8×120 + 章节要求 600 + 场景卡 3×150 + 前情摘要 5×300 = 800 + 960 + 600 + 450 + 1500 = 4310 字，仅这五个限长块就已超过 `workflowContextTotalMaxRunes = 3000`。素材齐全的项目必然触发 `condenseContextText`：保留首 1800 字与尾 1200 字，中间约 1300 字被省略。块顺序固定（简介 → 文风 → 整体要求 → 本章 → 人物关系 → 世界观 → 章节要求 → 场景卡 → 前情摘要 → 伏笔），被省略的中段落在靠后的块上：素材越齐，越可能丢「章节要求」「场景卡」与「前情摘要」的前几条。取舍：`condenseContextText` 只兜总量、不按重要性重排，保证同一项目每次装配结果一致；代价是后段信息可能被首尾保留吞掉，靠各块单独限长把损失限制在可接受范围。

数据源边界：工作流的【前情摘要】只读 `chapter_summaries`；对话侧 `chapter_summary` 块读的是 `chapters.summary_text`，两者互不覆盖。

## 6. 就绪度体检

`GET /workflow/readiness/{ProjectULID}` → `Readiness`，九项检查：

| 检查项编码 | 名称 | 判定 | 阻塞 | 补齐路由 |
| --- | --- | --- | --- | --- |
| `project_synopsis` | 项目简介 | 非空 | — | `/dashboard` |
| `project_style` | 文风设定 | 非空 | — | `/dashboard` |
| `character` | 角色卡 | ≥ `readinessCharacterMin = 3` 张 | ✅ | `/material/{项目}?tab=character` |
| `character_relation` | 人物关系 | ≥ `readinessRelationMin = 2` 条 | — | `/material/{项目}?tab=character` |
| `lore` | 世界观设定 | ≥ `readinessLoreMin = 3` 条（`note` 不计） | — | `/material/{项目}?tab=lore` |
| `outline` | 大纲节点 | ≥ `readinessOutlineMin = 1` | ✅ | `/outline/{项目}` |
| `chapter_outline` | 章节要求 | 章节点 + 场景卡 ≥ `readinessChapterMin = 1` | — | `/outline/{项目}` |
| `prompt` | 提示词 | 启用条数 ≥ `readinessPromptMin = 8`，**或** `chapter`/`polish`/`deai` 三编码齐备 | ✅ | `/prompts` |
| `model` | 可用模型 | 当前用户 `Capability.ChatReady` | ✅ | `/models` |

`readinessScoreOf(readyNum, total) = readyNum * 100 / total`（整数向下取整）；`blocking_count` 只数「未就绪且 `blocking_flag`」的项；`ready_flag = blocking_count == 0`。

就绪度只做提示不硬拦：`QuickStart` 仍会创建运行，只是把前 3 条阻塞建议随响应带回，前端用 warning 展示。

## 7. 待审核收件箱

`GET /workflow/run/pending` → `ListPendingReview`：`run_status_code = waiting_review` 且 `user_ulid` 为当前用户，按更新时间倒序，上限 `workflowPendingReviewLimit = 10`，回填项目名与当前章节名。

工作台首页用它渲染「待审核任务」区块，点「去审核」跳 `/workflow/{project_ulid}?run={RunULID}`；工作流页读 `?run=` 直接打开运行抽屉并清掉 query。

## 8. 失败与恢复

| 场景 | 行为 |
| --- | --- |
| 步骤失败 | `executeStep` 记一行 `failed`，错误文本经 `pkg.TruncateText(err, 500)` 写进 `output_text`（该行 `error_message` 留空），随后 `failRun` 把运行置 `failed` 并写 `workflow_runs.error_message`（截断 500），发站内通知 |
| 章节被删除 | `runChapter` 发现章节为 nil → `failRun`「目标章节不存在: {ULID}」 |
| 提示词被停用 | `PromptTextOf` 返回「提示词不存在或已停用: {code}」，该步失败 |
| 模板缺失或停用 | 创建时报 `ERR_NOT_FOUND`「工作流模板不存在或已停用」；执行期模板丢失 → `failRun`「工作流模板不存在」 |
| 服务重启 | `RecoverInterrupted` 把 `running` 退回 `queued` 并重新 `start` |
| 暂停 | `Pause` 只置 `pause_requested_flag`；执行器在步骤边界（`stopRequested`）置 `paused` 并返回 |
| 取消 | `Cancel` 立即置 `canceled` 并写 `finished_at` + 审计；执行器边界检查后返回 `chapterOutcomeCanceled` |
| 重试 | `Retry` 仅允许 `failed`：置 `queued`、`current_step_index = 0`、清候选与错误、清暂停/取消标记，重新 `start` |
| 单步超时 | `workflowStepTimeout = 10min`（每个 AI 步骤 `context.WithTimeout`） |
| 审核后卡住 | 通过时步骤下标必须前移、状态必须回 `queued`，否则恢复执行会重新卡在同一门禁 |

模型输出上限：`stepDraft`（`workflow_engine.go`）把 `spec.MaxTokens` 抬到至少 `workflowDraftMaxTokens = 12000`，`stepReview` 抬到至少 `workflowReviewMaxTokens = 4000`；`stepSummary` 不改，沿用运行参数里的模型规格。起草返回空白正文视为失败：「模型没有返回正文」。`MaxAttempts` 不参与自动重试：`stepDraft` 里 `spec.MaxTokens` 只抬不降，任何步骤失败都直接 `failRun`。要重跑整章，走 `POST /workflow/run/retry`（仅 `failed` 可重试）或审核退回（回本章第一步）。

## 9. 可观测性

### 9.1 步骤记录

每章每步恰好一条 `workflow_steps`：`step_ulid`（`WFS_`）、`run_ulid`、`chapter_ulid`、`step_index`、`step_type_code`、`step_name`、`step_status_code`、`prompt_code`、`output_text`（截断 20000）、`metric_json`、`attempt_count`、`latency_ms`、`error_message`、`started_at`、`finished_at`。

`metric_json` 内容按步骤类型：

| 步骤 | metric_json |
| --- | --- |
| `check` | `{"score_value":N,"verdict_code":"...","word_count":N,"issue_count":N}` |
| `review` | `{"verdict_code":"...","score_value":N}` |
| `draft` / `revise` | `{"word_count":N}` |
| `apply` | `{"word_count":N}` |
| `summary` | `{}` |

「恰好一条」靠门禁行原地更新保证：进入 `human_review` 插一行 `running`，通过/退回时 `FindRunningGateStep(run, chapter, step_index)` 定位后 `UpdateStep` 改为 `success`/`rejected`（`gateStepCloseAction` 决定 update 还是 insert 回退），不新增行。

### 9.2 审计链路

一次运行一条 `trace_id`（创建时取 `X-Request-ID`，缺省新建 `TRC_`），全部后台 span 的 `parent_span_code` 都指向常量 `domain.AuditActionWorkflowRunCreate`：

| 动作码 | 写入点 | 级别映射 |
| --- | --- | --- |
| `workflow/run/create` / `workflow/run/quick_start` | HTTP 根 span（审计中间件按路径生成） | 按 HTTP 状态 |
| `workflow/step/<类型>` | `recordStepOf` → `recordStepAudit` | `failed`→error/500；`rejected`→warn/400；其余 info/200（`stepAuditLevelOf`） |
| `ai/workflow/<类型>` | `generateText` → `recordAICallAudit` | 调用失败→error |
| `workflow/gate/success` / `workflow/gate/rejected` | `Approve` / `Reject` → `recordGateAudit` | 退回→warn/400 |
| `workflow/run/succeeded` / `failed` / `canceled` | `finishRun` / `failRun` / `Cancel` → `recordRunAudit` | 失败→error/500，取消→warn/400 |

后台 span 的 `request_path` 为 `workflow://{template_code}`，`request_method` 为 `INTERNAL`；AI 调用 span 的 `request_path` 为 `ai://{action_code}`，只记模型名、提示词字符数、token 与耗时，不落提示词正文（`aiCallRequestBody` / `aiCallRespBody`）。

链路树的组装规则（`toAuditTraceSummaryVO`）：

- 根 span 由 `parent_span_code == ""` 判定，动作码取 HTTP 路径去 `/api/v1/` 前缀（`AuditMiddleware`）：创建运行的根是 `workflow/run/create`，一键开跑的根是 `workflow/run/quick_start`。
- 子 span 的 `parent_span_code` 恒为常量 `domain.AuditActionWorkflowRunCreate`，不随入口变化。因此一键开跑的子 span 在展示上挂到「创建工作流」这个名字下，但根判定只看 `parent_span_code == ""`，不会把 `quick_start` 误当子 span。
- 链路总耗时取「根 span 耗时」与「首末 span 时间跨度」的较大者：入口请求立即返回，真正耗时全在后台上报的 span 里，只报根 span 会让跑了十几分钟的链路显示成几十毫秒。
- 链路级别取所有 span 的最高级别（error > warn > info）。

审计页点链路 ID 打开瀑布图：横轴为整条运行时长，每个 span 一个色块（起点 = 开始时刻，长度 = 耗时）。运行抽屉顶部的链路 ID 可点击跳 `/admin/audit?trace_id={TraceID}`。

### 9.3 运行详情

`GET /workflow/run/detail/{RunULID}` → `Detail`：`WorkflowRunVO` + `step_list`（`ListStepsByRun` 按 `created_at ASC` 返回，前端 `WorkflowStepTimeline` 再按 `chapter_ulid` 分组，当前章分组高亮）+ 当前章库内正文与字数 + `candidate_text` 与候选字数 + 最近一次 `check_score`/`check_verdict_code` 与 `review_verdict_code`/`review_output_text`。

「最近一次」的取法：遍历步骤时只认 `chapter_ulid` 等于当前章的 `check` / `review` 行，后出现的覆盖先出现的，因此同章重跑后展示的是最新那次的结论。

库内正文保持原样（空白章就是空串），不做候选兜底，否则「候选 vs 库内」的字数差永远为 0。

## 10. 前端主路径

页面自上而下就是一条主路径（`views/Workflow/index.vue`）：

1. **就绪度卡片**（`WorkflowReadinessPanel`）：分数 + 未就绪项清单（每项一句建议 + 「去补齐」跳对应路由），跳回来自动重新体检。
2. **状态卡片**：执行中 / 待审核 / 已完成 / 失败四个计数（`Stats` 只统计 `running`、`waiting_review`、`succeeded`、`failed`）。
3. **一键开跑**（工具栏第一个按钮）：只传 `project_ulid`，成功后直接打开运行抽屉并开始 5s 轮询（有 `running`/`queued` 运行时）。
4. **自定义向导**（`WorkflowCreateDialog`，三步）：`canGoNext` 只在第 1 步要求已选模板，第 2、3 步不拦。
   - 「选流程」：模板卡片写明适用场景，竖向 chip 链展示步骤，消耗模型的步骤单独标记。
   - 「查素材」：内嵌就绪度面板（`compact`）；有未就绪阻塞项时显示 warning「还有 N 项必填素材未就绪」，文案明确「仍然可以继续，但产出很可能偏离你的设定」。
   - 「定约束」：目标字数滑杆 300–20000（常用 1500/2500/3500/5000）、体检通过分 60–100、人工审核开关、额外要求、章节范围（空白章自动 / 手选 / 新建 N 章）。
5. **运行卡片**：状态徽标、进度、当前章名、耗时；待审核时高亮并把主按钮换成「去审核」。
6. **审核抽屉**（`WorkflowRunDrawer`）：状态与进度 → 候选正文只读（候选字数与库内字数差）→ 步骤时间线 → 运行控制。

审核面板（`WorkflowReviewPanel`）的退回意见 = 快捷标签（节奏拖沓 / 人物失真 / AI 味重 / 信息不足 / 钩子太弱 / 字数不符，多选，以「、」连接）+ 自由输入（≤1024 字），以「；」拼接后作为 `feedback_text` 提交。深链：`?run={RunULID}` 打开运行抽屉；`?chapter={ChapterULID}` 打开向导并预选该章（写作台「本章开跑」）。

## 11. 接口一览

| 方法 | 路径 | 处理器 | 说明 |
| --- | --- | --- | --- |
| GET | `/workflow/template/list` | `TemplateList` | 可用模板（含步骤定义） |
| POST | `/workflow/run/create` | `RunCreate` | 创建运行（`auto_start_flag` 可立即执行） |
| POST | `/workflow/run/quick_start` | `RunQuickStart` | 一键开跑 |
| POST | `/workflow/run/list` | `RunList` | 运行分页列表 |
| GET | `/workflow/run/detail/:RunULID` | `RunDetail` | 运行详情（步骤时间线 + 候选正文） |
| GET | `/workflow/run/stats` | `RunStats` | 状态概览 |
| GET | `/workflow/readiness/:ProjectULID` | `Readiness` | 九项就绪度 |
| GET | `/workflow/run/pending` | `RunPending` | 待审核收件箱（≤10 条） |
| POST | `/workflow/run/approve` | `RunApprove` | 审核通过并入库 |
| POST | `/workflow/run/reject` | `RunReject` | 审核退回（带意见重跑） |
| POST | `/workflow/run/pause` | `RunPause` | 请求暂停 |
| POST | `/workflow/run/resume` | `RunResume` | 继续已暂停运行 |
| POST | `/workflow/run/cancel` | `RunCancel` | 取消 |
| POST | `/workflow/run/retry` | `RunRetry` | 重试失败运行 |

全部挂在 `/api/v1` 下，走统一鉴权与审计中间件。运行类接口经 `mustOwnRun` 校验 `run.user_ulid` 归属（不匹配返回 `ERR_FORBIDDEN`「无权操作该运行实例」）；创建与一键开跑经 `mustOwnProject` 校验项目归属。模板列表与就绪度对登录用户开放，不额外要求管理权限。

## 12. 与提示词、工具的关系

- **提示词**只负责「这一单活怎么干」。模板步骤通过 `prompt_code` 引用提示词资产，`PromptTextOf` 按「项目版 > 全局版」取正文，`ai.RenderPrompt` 注入 `user_input`、`chapter_content`、`context`、`prompt_code` 四个占位符。
- **工具**仍是对话期由模型自行调用的确定性能力。工作流里的 `check` 步骤直接调用 `ai/check.Analyze`，与 `chapter_check` 工具共用同一份实现，因此两处判定永远一致；工作流不经过工具声明链路，不产生工具往返。
- 工作流不引入 MCP、不引入外部编排引擎：步骤是代码里的数组，执行器是一个 goroutine，状态在 PostgreSQL 三张表里。
