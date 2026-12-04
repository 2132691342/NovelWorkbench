# 发布导出

把库内作品规整成可直接贴进番茄作家后台的整书发布包：发布要素、逐章「第N章 标题 + 纯文本正文」、全本 TXT、发布体检清单。只读作品数据，不改 `chapters` 一个字。

实现：`domain/publish.go`（结构与分类表）、`service/publish_service.go`（规整与体检）、`api/publish_api.go`（两个处理器）、`frontend/src/views/Workspace/PublishExportDrawer.vue`（抽屉）。

## 对齐约定

| 要素 | 番茄口径 | 本系统实现 |
| --- | --- | --- |
| 分类 | 男频 14 类 + 女频 9 类，共 23 个 | `domain.PublishGenreOptions()` 是唯一事实源，项目编辑的分类选择器、导出文案与体检共用 |
| 书名 | 4-16 字在手机书城一行展示 | 体检按 rune 数给 `info`，不改书名 |
| 简介 | 80-200 字，前 60 字放钩子 | 空简介 `warn`；偏短/偏长 `info`；原文进导出头，不代写 |
| 章节标题 | 「第N章 标题」 | 导出时按全书顺序统一重编，旧编号剥掉 |
| 单章字数 | 建议 2000 字以上 | 少于 2000 字 `warn`；项目 `auto_target_word_count` 缺省 2500 供起草用 |
| 正文 | 纯文本，一段一行，无 Markdown 痕迹 | `normalizePublishText` 去痕 |

标题重编由 `formatPublishChapterTitle` 完成，正则 `publishChapterTitlePattern = ^第[0-9０-９一二三四五六七八九十百千两零]+章[\s：:、.．\-—]*` 只匹配**开头**的编号，剥掉后按导出序号重编；剥完为空则退化为纯「第N章」。例：`第2章：旧码头` → `第2章 旧码头`，`第三章 无名` → `第3章 无名`。

正文规整 `normalizePublishText`：CRLF 归一为 LF → 全角空格 `　` 转半角并 `TrimSpace` → 代码围栏（``` 行）整段剔除（含围栏内内容）→ 空行剔除 → 行首 `#` 去符号留文字 → 去 `**` → 一段一行，末尾不留空行。

## 接口

| 方法 | 路径 | 请求 | 响应 data |
| --- | --- | --- | --- |
| GET | `/publish/genre/list` | 无 | `[]PublishGenreVO`（23 条，男频在前，组内按 `sort_order`） |
| POST | `/publish/export` | `PublishExportREQ` | `PublishExportVO` |

`PublishExportREQ`：`project_ulid`（必填，≤40）、`author_name`（可选，≤64，缺省用登录名 `user_name`）、`chapter_ulid_list`（可选，≤500 项，空为全书）。归属校验走 `mustOwnProject`，与项目接口同口径。指定章节时先 `ListByULIDList` 再过滤 `project_ulid` 并按其 `chapter_order` 排序。

`PublishExportVO`：`project_ulid`、`book_name`、`author_name`、`genre_code`、`genre_name`（认不出时回显编码）、`channel_name`（未分类为空）、`project_status`、`project_status_name`、`synopsis_text`、`total_word_count`（导出正文合计）、`volume_count`、`chapter_count`、`full_text`、`chapter_list`、`issue_list`。

`PublishChapterVO`：`chapter_ulid`、`chapter_index`（从 1 起，与标题编号一致）、`chapter_title`、`volume_name`、`content_text`（已规整）、`word_count`（规整后正文按 `pkg.CountWords` 计）、`chapter_status`。

`PublishIssueVO`：`level_code`（`error`/`warn`/`info`）、`issue_text`、`suggestion_text`、`chapter_ulid`（书级问题为空串）。

## 全本 TXT

由 `buildPublishFullText` 生成，后端是唯一拼装点（前端只下载或复制 `full_text`）：

```
《雾港往事》
作者：半山客
分类：悬疑灵异
状态：连载中
简介：
一句话简介。

第1章 雾港来客
段落一。
段落二。

第2章 旧码头
段落三。
```

规则：书名固定 `《…》` 一行；`作者：`、`分类：`、`状态：` 各一行；`分类` 仅 `genre_name` 非空时输出；`简介：` 换行后接原文，简介为空时整段省略；每章以空行起、标题行、正文行依次输出，正文为空只留标题。状态名映射：`serial`→连载中、`completed`→已完结、其他→草稿。

## 发布体检

`buildPublishIssues` 在导出时同步产出，每条都带 `suggestion_text`。空书提前返回，只给一条 error，不再做书级检查。

| 触发条件 | 级别 | `issue_text` | 建议要点 |
| --- | --- | --- | --- |
| `chapter_count == 0` | error | 没有可导出的章节 | 先在写作台创建章节并写入正文 |
| 某章 `word_count == 0` | error | 第 N 章是空白章 | 补写正文或删除后再导出 |
| 某章 `0 < word_count < 2000` | warn | 第 N 章仅 X 字 | 番茄单章建议 2000 字以上，可扩写或与相邻章合并 |
| 规整后标题重复 | warn | 章节标题重复：{标题} | 修改章节名，让每章标题各不相同 |
| 简介为空 | warn | 简介为空 | 必须填简介，80-200 字、前 60 字放钩子 |
| `genre_name == ""` | warn | 未选分类 | 在项目编辑里选番茄分类，分类错配会被限流 |
| 书名 rune 数不在 4-16 | info | 书名字数为 X 字 | 4-16 字在手机书城一行完整展示 |
| 简介 1-79 字 | info | 简介偏短（X 字） | 建议 80-200 字，写清金手指与情绪承诺 |
| 简介 >200 字 | info | 简介偏长（X 字） | 手机书城只展示 3-5 行 |
| 分类编码非空但不在 23 类表内 | info | 分类「X」不在番茄分类表 | 发布时按 23 分类重新选择 |
| 项目状态非 `serial`/`completed` | info | 项目仍是草稿状态 | 发布后同步为连载中 |

阈值常量集中在 `service/publish_service.go` 顶部：`publishTitleMinRunes=4`、`publishTitleMaxRunes=16`、`publishSynopsisMinRunes=80`、`publishSynopsisMaxRunes=200`、`publishChapterMinWords=2000`。

## 前端入口与交互

写作台顶栏「发布导出」按钮：`views/Workspace/index.vue` 的 `openPublish` 先 `editorRef.flushSave()` 把当前编辑落盘，再打开 `PublishExportDrawer`（`ElDrawer`，720px，`destroy-on-close`）。抽屉每次可见时调 `exportPublish`，默认页签为 `issues`（无问题时为 `meta`）。

| 页签 | 内容 |
| --- | --- |
| 发布要素 | 书名、署名（输入框 + 「重新生成」按钮，以新 `author_name` 重拉）、分类与频道、状态、规模（卷/章/字）、简介 |
| 体检清单 | 按级别徽标（必须修/建议修/可优化）逐条列出，带关联章节标题；无问题时显示绿色「发布要素齐备，可以导出上架」 |
| 章节清单 | 序号、发布标题、卷、字数、状态、行内「复制本章」（标题 + 空行 + 正文） |
| 全本预览 | `full_text` 原样 `<pre>` 展示 |

底部动作：关闭、复制全本（`navigator.clipboard`，被拒时提示手动选中）、下载 TXT（前端用 `Blob` 生成本地文件，文件名 `{book_name}_发布稿.txt`）。抽屉顶部汇总条展示书名、分类、状态、`chapter_count`/`total_word_count`，以及 error 数量徽标。

## 边界与取舍

- 导出层规整、不动作品数据：标题重编与正文去痕只发生在导出视图，原稿永远可回溯；代价是每次导出都要重算标题与正文。
- 分类表单点定义：项目编辑的分类选择器、导出文案、体检判定共用 `PublishGenreOptions()`，不会出现三处口径漂移；代价是增删分类必须发版，认不出的旧编码原样回显并给 info，不猜映射。
- `full_text` 与逐章正文有意重复：格式只在后端定义一处，前端直接下载，避免两处拼装漂移；代价是 payload 翻倍（几十章、百 KB 级，可接受）。
- 体检只提示不硬拦：导出永远可用，发布决策留给作者，与工作流就绪度同一原则；代价是作者可能带着 error 导出。
- 不对接番茄开放平台：发布动作仍在作者后台完成，本能力负责「贴上去就能发」；`chapter_ulid_list` 支持部分导出，但前端只提供全书导出，避免出现「只导了几章却被当成全书」的误用。
