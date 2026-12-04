# 提示词资产

内置任务提示词 = **8 个创作流程 × 2 条 = 16 条**，全部是 `command` 类，不内置身份提示词。注入顺序与占位符规则见 [ai.md](ai.md)；多步编排见 [workflow.md](workflow.md)。

## 1. 流程与清单

`builtinDomainList`（`backend/internal/ai/prompt_assets.go`）按创作作业顺序排列八个流程，每个流程在独立文件里定义：

| 流程编码 | 流程名 | 排序 | 文件 |
| --- | --- | --- | --- |
| `market` | 选题立项 | 5 | `ai/domain_market.go` |
| `plan` | 开书规划 | 10 | `ai/domain_plan.go` |
| `character` | 角色设定 | 15 | `ai/domain_character.go` |
| `draft` | 写正文 | 20 | `ai/domain_draft.go` |
| `revise` | 修问题 | 30 | `ai/domain_revise.go` |
| `check` | 质检 | 40 | `ai/domain_check.go` |
| `deconstruct` | 拆书萃取 | 50 | `ai/domain_deconstruct.go` |
| `adapt` | 改编转化 | 60 | `ai/domain_adapt.go` |

| 编码 | 名称 | 流程 | 分类 | 排序 | 正文 rune 数 | 主要引用方 |
| --- | --- | --- | --- | --- | --- | --- |
| `topic_eval` | 选题评估 | `market` | `outline` | 5 | 1686 | 提示词库、`/` 菜单 |
| `book_package` | 书名简介标签 | `market` | `other` | 6 | 1658 | 提示词库、`/` 菜单 |
| `outline` | 搭大纲 | `plan` | `outline` | 10 | 1400 | 提示词库、`/` 菜单 |
| `chapter_plan` | 拆章纲 | `plan` | `outline` | 20 | 865 | 提示词库、`/` 菜单 |
| `character_card` | 角色卡 | `character` | `setting` | 15 | 1502 | 提示词库、`/` 菜单 |
| `world_rule` | 世界观规则卡 | `character` | `setting` | 16 | 1351 | 提示词库、`/` 菜单 |
| `chapter` | 写整章 | `draft` | `write` | 30 | 1082 | `chapter_draft` 起草步骤 |
| `continue` | 续写正文 | `draft` | `write` | 40 | 648 | 写作台「AI 续写」 |
| `polish` | 润色文字 | `revise` | `revise` | 50 | 811 | 写作台「AI 润色」、`chapter_polish` 起草与修订步骤 |
| `deai` | 去 AI 味 | `revise` | `revise` | 60 | 1258 | 体检面板「让 AI 修」、`chapter_deai` 起草步骤 |
| `review` | 章节复审 | `check` | `review` | 70 | 1136 | `chapter_draft` 复审步骤 |
| `summary` | 章节摘要 | `check` | `other` | 80 | 482 | 写作台「AI 梗概」、`chapter_draft` 摘要步骤 |
| `deconstruct_chapter` | 章节拆解 | `deconstruct` | `other` | 90 | 1728 | 提示词库、`/` 菜单 |
| `deconstruct_opening` | 开篇拆解 | `deconstruct` | `other` | 100 | 2002 | 提示词库、`/` 菜单 |
| `to_short_drama` | 转短剧剧本 | `adapt` | `write` | 110 | 1684 | 提示词库、`/` 菜单 |
| `to_storyboard` | 转分镜提示词 | `adapt` | `other` | 120 | 2032 | 提示词库、`/` 菜单 |

正文 rune 数按 `PromptText` 字面量逐字符统计（含段落标题与换行）；代码里没有硬编码长度上限，`TestBuiltinAssetChain` 只断言每份含 `【输入】` 与 `【输出格式】`、占位符合法、编码与流程归属一致（清单在测试里以 `builtinCommandCodeMap` 独立维护，新增流程必须同步该表，否则编码契约失去守门）。

### 1.1 蒸馏来源

每条提示词都是从方法论技能蒸馏来的「完整大提示词」，不是一句话指令。蒸馏口径：保留判据、模板骨架、纪律与反模式，删掉只有交互式技能才需要的部分（目录约定、脚本调用、文件落盘、多轮确认、参考文件按需加载）。源技能目录：`C:\Users\LIKX\.workbuddy\skills`（38 个技能）。

| 编码 | 蒸馏来源 | 保留了什么 | 去掉了什么 |
| --- | --- | --- | --- |
| `topic_eval` | `tomato-viral-novel`、`qimao-viral-novel`、`fanqie-bestseller`、`tomato-palace-master`、`tomato-web-novel-master`、`novel-engine` | 淘汰线一票否决六条、14 维加权评分表（合计 100）、门槛 85/75/60 与封顶规则、势能三跃升点、风险清单、最短提分路径 | 平台后台操作、榜单抓取、脚本与落盘、多轮追问 |
| `book_package` | 同上 | 书名 13 种公式与四问筛选、10 分制点击力、简介长/短两版与六种结构、标签三层与反同质化、一句话卖点与封面钩子 | 投稿流程、后台类目操作、文件落盘 |
| `outline` | `novel-outline`、`serial-novel-architect` | 六层结构（卖点/世界观/主线/人物/分卷/章纲）、每层判据、四格卖点模板、规则卡三列、升级路径四选一、卷末翻牌四选一 | 七步交互流程、双份交付文件、目录与脚本 |
| `chapter_plan` | `novel-outline` 第 6/7 步、`webnovel-write` | 章纲七列、钩子轮换、黄金三章、钩子=问题+选择、环境信号不算钩子 | 章纲文件落盘、追踪表维护 |
| `character_card` | `my-novel-writer`、`serial-novel-architect`、`novel-engine`（角色卡/声音/成长）、`cn-novel-craft`、`novel-writing-assistant` | 位置四格、动机三层、弧光三节点与三向选择、致命缺陷、说话方式五项（遮名可辨）、标志物与出场方式、关系定位四列与五阶段、专属钩子、已知与未知边界 | 模板文件落盘、目录约定、脚本、多轮确认 |
| `world_rule` | `my-novel-writer`（worldbuilding）、`novel-engine`（世界观）、`serial-novel-architect`、`cn-novel-craft` | 规则三列（规则/边界/代价）、力量阶梯五列与禁跳级、规则冲突与唯一优先级、掌握程度三分、打破后果可验证、设定纪律 | 设定集文件落盘、参考文件按需加载、多轮确认 |
| `chapter` | `webnovel-write`、`novel-polish` | 单章结构三段、两次转折带代价、对话占比区间、爽点密度、前一百字进冲突、新名词上限 | 体检脚本调用、四行交付格式、项目脚手架 |
| `continue` | `novel-polish`、`webnovel-write` | 断点识别四类、文风衔接、承接物件与伤势、段内必须有新阻碍 | 追踪表读取、续写线分流 |
| `polish` | `novel-polish`、`fiction-polish-distill` | 三档强度、收敛闸（两轮无改动即停、全文三轮）、被动语态找执行者、体裁纪律 | bible 文件读取、C1–C10 校验分工说明 |
| `deai` | `deai-rewriter`、`novel-deai-rewriter` | 十一类特征、五类高频套路、保护项（真实数据与专业术语）、删后字数不涨 | 强度分档交互、参考文件按需加载、自检清单输出 |
| `review` | `final-review`、`webnovel-review` | 五维评分、毒点一票否决七条、证据引用、覆盖声明、最多八条 | 隔离声明流程、台账审计、报告文件落盘 |
| `summary` | `webnovel-write`、`novel-writing-assistant` | 四段事实摘要、只写明写信息、人物状态具体化、专名照抄 | 追踪表结构、C 系列信号编码 |
| `deconstruct_chapter` | `novel-deconstruction`、`story-short-analyze`、`novel-engine`（钩子/章法/量化闸） | 八维拆解（场景功能、冲突五格、信息投放、钩子七类、爽点十二类与密度、对白功能、情绪曲线、技法 S/A/B/C 分级）、一页配方 | 报告文件落盘、词典加载、脚本调用、多轮确认 |
| `deconstruct_opening` | `novel-deconstruction`（开篇拆解）、`tomato-palace-master`（开篇工程）、`tomato-web-novel-master`（黄金三章） | 前 300 字句群级功能标签、第一章得失账、前三章承诺—兑现率、弃书风险七查、量化快线、开篇工程手法清单 | 报告落盘、脚本、让作者先补材料 |
| `to_short_drama` | `novel-to-short-drama`、`novel-to-screenplay` | 信息视觉化五级阶梯、爽点切集与单集七项契约、卡点七型不重样、冷开登记、剧本格式要素、台词口径（字数与可表演性两关） | 平台后台操作、导入导出文件、脚本、多轮确认 |
| `to_storyboard` | `script-to-storyboard`、`manju-storyboard`、`minimax-h3-prompt` | 换镜判据与碎镜合并、镜头数与时长换算、景别/角度/运镜/焦距/光线词表、对话机位三选一、提示词七段结构与帧率指令 | 视频平台后台操作、参考文件按需加载、多轮确认 |

取舍：源技能面向交互式会话，靠多轮确认与外部文件维持状态；工作台里一次调用就要出结果，因此状态必须来自上下文与提示词正文，交互步骤一律删除。代价是提示词变长（单次输入成本上升约 300–1000 token），换来的是单轮产出质量不依赖作者记得补哪句话。

## 2. 通用规则放在内置人格

通用禁则与判据只写一次，放在 `ai.BaseSystemPrompt`（`ai/prompt_base.go`，704 字）。它由 `PromptService.SystemPromptOf` 在**对话链路**作为第一条系统消息下发；库内没有可用的全局身份提示词时它就是兜底人格。

工作流步骤不走这条路径：`draft`/`revise` 用 `workflowBodyOnlySystemPrompt`（只交正文），`review`/`summary` 用 `workflowGenericSystemPrompt`（按给定格式输出）。因此工作流侧的文风约束来自提示词正文、上下文里的【文风要求】与项目整体要求，而不是内置人格。取舍：工作流输出要能被机器解析（JSON、纯正文），系统消息必须窄；代价是内置人格里的禁则不会自动作用于工作流，需靠任务提示词与体检门禁兜住。

| 内容 | 放在哪 | 判据 |
| --- | --- | --- |
| 文风禁则、AI 味清单、结构判据、事实锁定 | `BaseSystemPrompt`（对话）与任务提示词 / 体检门禁（工作流） | 换一条任务它还成立 |
| 这一单活的输入、步骤、交付格式 | 任务提示词 | 只对这一单成立 |
| 多步骤编排、门禁、重试 | 工作流 | 由代码保证，不依赖作者记得按顺序点 |
| 长参考资料、范文、素材 | `@` 引用与知识库 | 塞进模板会让每次调用变慢变贵 |

`BaseSystemPrompt` 的五个小节与代表规则：

| 小节 | 关键规则 |
| --- | --- |
| 【交付标准】 | 只交可直接使用的文本；不解释、不自评、不写客套话；材料不足时明说缺什么 |
| 【文风禁则（AI 味清单）】 | 不写定性、不写对称排比与三段式、不用万能词、不用解释腔交代背景、不写只换景色的空转段落、情绪不直述 |
| 【对白与信息】 | 每句对白争夺信息/权力/关系；随机删三句对白若剧情不受影响则无效 |
| 【结构与节奏】 | 开场两百字内进具体场景、单章至少两次转折且付代价、章末停在未闭合处、一章不引入三个以上新设定名词 |
| 【事实与一致性】 | 改稿只改表达不动事实、人物只知他该知道的事、专有名词照抄原文 |

`TestBuiltinAssetChain` 逐条断言 `BaseSystemPrompt` 含「不写定性」「对称排比」「万能词」「章末」「能力边界」；`TestPromptAssetChain` 断言 `pickSystemPromptText` 在「无库内行」「查询失败」「正文空白」三种情况下都回退到它。

## 3. 编码契约

编码同时是 `/命令`、前端入口与工作流步骤引用的键，改名即失效。

| 编码 | 硬引用点 | 改名后果 |
| --- | --- | --- |
| `continue` | `views/Workspace/index.vue` → `openAiWithPrompt('continue')` | 「AI 续写」按钮点了没反应 |
| `polish` | 写作台「AI 润色」按钮；`workflow_template.go` 的 `chapter_polish` 起草与修订步骤 | 润色入口与打磨模板失败 |
| `summary` | 写作台「AI 梗概」按钮；`chapter_draft` 摘要步骤 | 摘要步骤取不到正文 |
| `deai` | 体检面板 `askAiWithPrompt` 默认编码；`chapter_deai` 起草步骤 | 去 AI 味入口失效 |
| `chapter` | `chapter_draft` 起草步骤 | 逐章成稿无法出稿 |
| `review` | `chapter_draft` 复审步骤 | 复审步骤失败 |

`outline` 与 `chapter_plan` 只出现在提示词库与 `/` 菜单，不构成硬编码依赖，但同属内置清单（播种、下线清理、分组展示都按编码认）。

工作流就绪度检查（`readinessPromptCodeList = ["chapter", "polish", "deai"]`）把这三个编码作为硬约束：缺一个，对应模板的某一步就取不到正文。

保留动作编码：`domain.IsReservedActionCode` 覆盖 `help`/`clear`/`new`/`attach`/`copy`/`check`/`focus`/`snapshot`，保存同编码任务提示词返回 `ERR_INVALID_PARAM`。动作在客户端就地执行、不消耗模型；任务提示词以系统级消息注入。

## 4. 构造规则

每条任务提示词只用固定段落，顺序与标题受测试约束（`TestBuiltinAssetChain` 断言 `【输入】`、`【输出格式】` 存在）：

| 段落 | 作用 |
| --- | --- |
| 开场一句边界 | 这一单活是什么、明确不做什么 |
| `【输入】` | 占位符各是什么、冲突时以谁为准 |
| 做法 / 要满足 | 可核对的执行顺序或交付要点 |
| `【输出格式】` | 交付结构（表格 / JSON / 纯正文），写作类明确「只输出正文」 |
| `【不做】` | 不该做的事。`continue` 不设此段：禁则（不重写、不修正、不补充解释）已写进开场句与 `【输出格式】` |

约束写法：

- **字数区间写进正文**：`chapter` 未指定时 2000–2500 字，`continue` 未指定时 800 字左右，`chapter_plan` 未指定章数按 15–25 章、单章 2000–2500 字预算。
- **禁则只写本条特有的**：通用禁则在人格里，任务提示词不重复。
- **占位符只用四个**：`{{context}}`、`{{chapter_content}}`、`{{user_input}}`、`{{prompt_code}}`；`validatePromptPlaceholders` 拦下其余键。

### 4.1 写作类只交正文

`chapter` / `continue` / `polish` / `deai` 的输出会被原样写进章节正文，因此一律硬约束「只输出正文，不写标题、不列命中清单、不写改动说明、不加序号」。

`TestWorkflowContextChain` 遍历这四个编码（`draftOutputPromptCodeSet`），断言正文不含 `先列`、`再输出改写`、`输出格式：`、`1. 先` 这类要求先输出过程的正面指令。工作流侧另有一道：起草步骤用 `workflowBodyOnlySystemPrompt`（「只输出可直接入库的正文。不要输出分析、清单、改动说明、标题、序号或任何过程文字。」）作系统消息。

### 4.2 复审输出严格 JSON

`review` 的输出被 `parseReviewVerdict` 解析：

```json
{"verdict_code":"pass|revise|block","score_value":0-100,
 "issue_list":[{"level_code":"P0|P1|P2","issue_text":"...","quote_text":"...","fix_text":"..."}]}
```

提示词内的判定纪律：每条判定必须引原句，给不出原句的判定删掉；有 P0 分数不高于 40，有 P1 不高于 75；没有问题时 `issue_list` 为空数组。

解析容错：取首个 `{` 到末个 `}` 之间文本 `json.Unmarshal`，失败则整段按纯文本、结论降级为 `revise`、分数 0，不中断运行。

### 4.3 摘要只记事实

`summary` 输出四段固定小标题：发生 / 变化 / 遗留 / 位置，每段一到三行。这份文本写入 `chapter_summaries`（`summary_status_code = pending`），并作为后续章节的【前情摘要】注入——写进评价等于把评论当事实喂给下一章，因此提示词禁止评价、推测、补写正文外信息与添加对白。

## 5. 指纹与覆盖

- **指纹算法**：`ai.PromptAssetHash` 以 `\x1f` 连接 `prompt`、编码、名称、种类、分类、说明、排序号、正文后取 sha256 十六进制；`BuiltinCommandPrompt.ContentHash()` 是同一算法对代码资产的自调用。
- **升级判据**（`PromptService.seedOne`）：不存在则插入；`customized_flag=true` 跳过；`asset_hash_text` 与出厂指纹一致跳过；否则覆盖名称/种类/域/分类/说明/正文/排序号并写新指纹。
- **自改标记**：`Save` 时若内置行的内容指纹 ≠ `ai.BuiltinCommandHashOf(code)`，置 `customized_flag=true`；改回出厂内容自动置回 `false`。
- **下线清理**：`dropRetiredBuiltins` 遍历 `ListBuiltin`（`scope_code='global' AND builtin_flag=true`），删除其中 `isRetiredBuiltin` 为真的行——编码不在 `BuiltinCommandCodeSet()`，或种类不是 `command`。用户自建行不受影响。
- **不可变字段**：内置行的 `prompt_code`、`scope_code`、`prompt_kind_code` 修改返回「内置提示词不允许修改编码、作用域与种类」；删除返回「内置提示词不允许删除，可停用」。
- **作用域**：`global` / `project` 两级，同编码项目版覆盖全局版；`PromptService.PromptTextOf` 是工作流取正文的唯一入口，与对话期 `resolveByCode` 共用 `pickPromptByScope` 的优先级。

## 6. 与工具、工作流的分工

| 场景 | 提示词 | 工具 | 工作流 |
| --- | --- | --- | --- |
| 要产出新文本 | ✅ | — | — |
| 要核对门禁、统计、检索既有数据 | — | ✅ | — |
| 结果必须可复现 | — | ✅ | — |
| 多步骤 + 人工审核点 | — | — | ✅ |

工具不由命令注入：对话开始前 `ToolService.ToolDeclarations` 把启用工具的声明随请求下发，模型自行决定调不调。工作流里的体检步骤直接调用 `ai/check.Analyze`，与 `chapter_check` 工具共用同一份实现，两处判定一致。

提示词与工作流的接缝是 `WorkflowStepDefDTO.PromptCode`：模板里写编码，执行时 `PromptTextOf` 取正文、`ai.RenderPrompt` 注入四个占位符。因此改提示词正文立即影响下一次运行，而改模板步骤属于代码变更（`SeedDefaults` 按 `step_schema_json` 覆盖同步）。
