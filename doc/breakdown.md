# 拆书流水线与创作资产

## 1. 定位与边界

拆书流水线把一本书的章节批量拆解，汇总为人物、结构、文风、技巧、世界观、全貌六个维度，并把汇总产物沉淀为可跨项目复用的**创作资产**（`craft_assets`）。运行状态与章节明细落 PostgreSQL 三张表：`breakdown_runs`、`breakdown_chapters`、`craft_assets`。

| 能力 | 做法 |
| --- | --- |
| 逐章拆解 | 每章调用 `deconstruct_chapter` 提示词；`include_opening_flag=true` 且章序 ≤ 3 时改用 `deconstruct_opening`；并发上限 2，单章失败重试 2 次 |
| 六维汇总 | 全部成功章节的拆解正文拼接后（总上限 24000 rune），逐维调用 `breakdown_*` 提示词生成 |
| 资产沉淀 | 每个汇总维度生成一条 `craft_assets`（`save_asset_flag=false` 时记为 `archived`） |
| 资产应用 | 文风资产应用时把正文截断 1000 字写入目标项目 `style_text`；其余资产记录应用次数与最近应用项目 |
| 运行治理 | 断点续跑（已成功章节跳过）、暂停/继续/取消/重试、重启恢复（`running` 退回 `queued`）、站内通知、AI 调用审计 |

明确不做：剧本/分镜/视频生产、榜单数据接入、多专家圆桌；拆书只产出文本资产，不自动改写目标项目正文。

## 2. 核心机制

### 2.1 维度与提示词

`service/breakdown_service.go` 的 `breakdownDimensionList` 定义六个汇总维度，提示词定义在 `ai/domain_breakdown.go`（流程域 `breakdown`，排序 55）：

| 维度编码 | 维度名称 | 汇总提示词编码 | 沉淀资产类型 |
| --- | --- | --- | --- |
| `character` | 人物档案 | `breakdown_character` | `character` |
| `structure` | 结构节拍 | `breakdown_structure` | `structure` |
| `style` | 文风画像 | `breakdown_style` | `style` |
| `craft` | 创作技巧 | `breakdown_craft` | `craft` |
| `worldview` | 世界观分析 | `breakdown_worldview` | `worldview` |
| `overall` | 全貌评估 | `breakdown_overall` | `overall` |

加上两个章级维度 `chapter`（章节八维拆解）与 `opening`（开篇四层拆解），共 8 个拆书维度；提示词库共 22 条内置任务提示词（9 个流程域）。

文风画像提示词要求产出三段式：`【硬约束】`、`【执行模板】`、`【反面典型】`，使资产可直接复制为写作指引。

### 2.2 执行流程

```mermaid
flowchart LR
  C["CreateRun<br/>解析章节 + 落库运行与明细"] --> R["startRun<br/>后台 goroutine"]
  R --> P["逐章并发拆解<br/>并发 2 / 重试 2 次 / 跳过已成功"]
  P --> A["stage=aggregate<br/>拼接成功章节拆解"]
  A --> D["逐维汇总<br/>breakdown_* 提示词"]
  D --> S["沉淀 craft_assets"]
  S --> F["succeeded + 通知 + 审计"]
```

- 运行状态：`queued` / `running` / `succeeded` / `failed` / `canceled` / `paused`；阶段 `stage_code`：`chapter` / `aggregate` / `done`。
- 章节状态：`pending` / `running` / `success` / `failed`。
- 单步模型调用 `breakdownStepTimeout = 10min`，输出上限抬到 8000 token；流式累积后一次性取文本。
- 每次模型调用通过 `recordAICall` 写一条 `ai_call` 审计（动作码 `breakdown/<维度>`，挂在运行的 `trace_id` 下）。
- 同一运行不并发执行：`activeSet` 去重；`RecoverInterrupted` 启动时把 `running` 退回 `queued` 并重新调度。
- 失败或完成后给发起人发站内通知（`ref_type_code = breakdown_run`）。

### 2.3 运行配置

`BreakdownRunConfigDTO`（固化在 `breakdown_runs.config_json`）：

| 字段 | 缺省 | 作用 |
| --- | --- | --- |
| `chapter_ulid_list` | 空 | 指定章节，空则全书按章序 |
| `max_chapter_count` | 0 | 最多拆解章数，0 不限 |
| `include_opening_flag` | false | 前三章改用开篇拆解提示词 |
| `model_ulid` | 空 | 指定模型，空用账号默认模型 |
| `save_asset_flag` | true | 是否沉淀为可用资产（false 时状态 `archived`） |
| `dimension_code_list` | 空 | 要生成的汇总维度，空则六维全做 |

## 3. 数据与接口

### 3.1 表结构

`breakdown_runs`：

| 列 | 说明 |
| --- | --- |
| `run_ulid` | 主键，`BKR_` 前缀 |
| `project_ulid` / `user_ulid` | 来源项目与发起用户（均带索引） |
| `run_status_code` | 运行状态（索引） |
| `stage_code` | 当前阶段 |
| `config_json` | 运行配置 JSON |
| `total_chapter_count` / `finished_chapter_count` / `current_index` | 进度 |
| `trace_id` | 链路 ID |
| `error_message` | 失败原因 |
| `pause_requested_flag` / `cancel_requested_flag` | 暂停/取消请求标记 |
| `started_at` / `finished_at` | 起止时间 |

`breakdown_chapters`：

| 列 | 说明 |
| --- | --- |
| `detail_ulid` | 主键，`BKC_` 前缀 |
| `run_ulid` / `project_ulid` / `chapter_ulid` | 归属（均带索引） |
| `chapter_index` / `chapter_name` | 章序与章名快照 |
| `chapter_status_code` | 章节状态（索引） |
| `dimension_json` | 该章维度元信息 JSON |
| `output_text` | 拆解正文（截断 20000 字） |
| `error_message` / `attempt_count` / `latency_ms` | 失败原因、尝试次数、耗时 |

`craft_assets`：

| 列 | 说明 |
| --- | --- |
| `asset_ulid` | 主键，`AST_` 前缀 |
| `asset_type_code` | 资产类型（索引）：`style` / `structure` / `character` / `craft` / `worldview` / `overall` / `opening` |
| `asset_title` / `content_text` | 标题与正文（资产正文即提示词三段式或分析文本） |
| `source_project_ulid` / `source_project_name` / `source_run_ulid` | 来源快照（源项目删除后资产仍存活） |
| `apply_count` / `apply_project_ulid` | 应用次数与最近应用项目 |
| `asset_status_code` | `active` / `archived` |

### 3.2 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/breakdown/run/create` | 创建拆书运行（`auto_start_flag` 为真立即执行） |
| POST | `/breakdown/run/list` | 分页查询运行，按项目与状态过滤 |
| GET | `/breakdown/run/detail/:RunULID` | 运行详情：章节明细、汇总产物、热力图（每章产出字符数） |
| POST | `/breakdown/run/pause` | 请求暂停（活跃运行） |
| POST | `/breakdown/run/resume` | 继续暂停的运行（重置为 `queued` 并重新调度） |
| POST | `/breakdown/run/cancel` | 取消运行（写 `canceled` + `finished_at`） |
| POST | `/breakdown/run/retry` | 重试失败的运行（失败章节重置 `pending` 后重新入队） |
| POST | `/craft/asset/list` | 创作资产列表（类型、状态、关键词过滤） |
| POST | `/craft/asset/save` | 新建/更新资产 |
| POST | `/craft/asset/delete` | 删除资产（幂等） |
| POST | `/craft/asset/apply` | 应用到项目；`apply_mode_code` 空时文风走 `style_prompt`，其余 `asset_copy` |

### 3.3 前端入口

`views/Craft/index.vue`（菜单「拆书与创作资产」，`/craft`，AI 资产分组）两个页签：

- **拆书运行**：一键拆解当前项目、状态过滤、运行表格（暂停/继续/取消/重试/详情）、详情抽屉（章节拆解折叠列表、热力图色块、六维汇总折叠列表）、运行中 4 秒轮询。
- **创作资产库**：按类型过滤、关键词搜索、资产卡片（复制正文 / 应用到当前项目 / 编辑 / 删除）、新建与编辑弹窗。

## 4. 边界情况与取舍

- 项目删除时 `ProjectCascadeDeps.BreakdownRepo` 删除该项目的运行与章节明细；`craft_assets` 不删除（资产跨项目复用，来源信息是快照）。
- 汇总阶段某一维度生成失败只记告警并跳过该维度，不使整次运行失败；全部章节拆解失败才判运行失败。
- 运行参数在创建时固化到 `config_json`，执行期只读，避免中途改配置造成前后标准不一致。
- 拆书产出是文本资产而非结构化 JSON 图谱：提示词输出为可读报告，便于作者直接阅读与复制；代价是不能做维度间自动关联查询。
- 文风资产应用直接覆盖目标项目 `style_text`（截断 1000 字），不做合并；这是「一键套用」的取舍，作者可在项目编辑里再调整。
- 执行器是进程内 goroutine，单实例重启会中断正在进行的运行；靠 `RecoverInterrupted` 续跑已成功章节之外的剩余部分。
