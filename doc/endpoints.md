# 接口清单

`backend/internal/api/router.go` 共注册 **147 条路由**：`/api/v1` 下 **145 条**业务接口 + **2 条**探针（`/health`、`/ready`，挂在 `/api/v1` 之外、不经鉴权）。本文按模块分组逐条列出，每组表末给出条数，各组合计 145。

通用约定、响应包络、业务码、中间件链、权限码与特殊端点见 [api.md](api.md)。表中「权限码」为空表示登录用户即可访问，数据范围由归属校验收窄；「说明」只写接口职责与关键规则，字段级定义以 `backend/internal/domain/*.go` 为唯一事实源。

## 1. 探针（2 条，不计入 145）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/health` | — | 存活探针，恒返回 `{"status":"up"}`，不检查依赖 |
| GET | `/ready` | — | 就绪探针，Postgres Ping 失败返回 `ERR_STORAGE` / 503「依赖未就绪」 |

## 2. 认证与个人中心（6 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| POST | `/auth/login` | — | 登录名或邮箱登录，返回 JWT 与 `UserVO`；账号不存在与密码错误同一文案；唯一免鉴权业务接口 |
| GET | `/auth/profile` | — | 当前登录用户 `UserVO`（含角色编码） |
| POST | `/auth/logout` | — | 把当前令牌写入 Redis 吊销名单，TTL 为令牌剩余有效期 |
| GET | `/profile/detail` | — | 个人中心资料 `UserProfileVO`（含角色名、权限码并集、备注） |
| POST | `/profile/update` | — | 改邮箱/头像/备注；`user_name` 不可改，邮箱冲突返回 `ERR_CONFLICT` |
| POST | `/profile/password/change` | — | 校验旧密码后改密，`pwd_epoch+1` 并使旧令牌失效，返回新令牌 |

## 3. 站内通知（5 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| POST | `/notification/list` | — | 分页查询当前用户通知，按已读状态、类型、关键字过滤 |
| GET | `/notification/unread_count` | — | 未读条数 `NotificationUnreadCountVO` |
| POST | `/notification/read` | — | 批量标记已读，1–100 条 |
| POST | `/notification/read_all` | — | 当前用户全部标记已读 |
| POST | `/notification/delete` | — | 删除单条通知（按 `user_ulid` 隔离） |

## 4. 项目与 AI 开书（8 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| POST | `/project/create` | — | 创建项目，状态固定 `draft`，自动化参数取默认值（2500 字 / 80 分 / 保留审核） |
| POST | `/project/update` | — | 更新项目；可编辑字段为指针三态（缺省不改、空串清空），含四个 `auto_*` 自动化默认值 |
| POST | `/project/delete` | — | 单事务级联删除项目下全部子数据，提交后清理 MinIO 原文与 Manticore 切片（失败只告警） |
| POST | `/project/list` | — | 分页查询当前用户项目，名称模糊 + 状态过滤，回填卷数与章节数 |
| GET | `/project/detail/:ProjectULID` | — | 项目详情 `ProjectVO`（含卷数/章节数） |
| GET | `/project/tree/:ProjectULID` | — | 目录树：卷列表 + 每卷章节摘要（不含正文） |
| POST | `/project/bootstrap/plan` | — | AI 开书方案生成，只生成不落库；模型输出经 `normalizeBootstrapPlan` 收敛 |
| POST | `/project/bootstrap/apply` | — | 把（可修改后的）方案落库，单事务创建项目、卷、章节、角色、设定与两级大纲 |

## 5. 卷与章节（11 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| POST | `/volume/create` | — | 创建卷，`volume_order` 传 0 取项目内最大值 +1 |
| POST | `/volume/update` | — | 更新卷，`volume_order` 传 0 表示不调整 |
| POST | `/volume/delete` | — | 删除卷，事务内连带删快照与章节并回补项目字数 |
| POST | `/chapter/create` | — | 创建章节，`chapter_order` 取项目内最大值 +1，状态 `draft` |
| POST | `/chapter/update` | — | 整体覆盖章节；`content_text` / `summary_text` 为指针三态；事务内同步项目字数与当日统计 |
| POST | `/chapter/delete` | — | 删除章节，事务内删快照并回补项目字数 |
| GET | `/chapter/detail/:ChapterULID` | — | 章节详情（含正文、梗概、字数、更新时间） |
| GET | `/chapter/snapshot/list/:ChapterULID` | — | 章节快照列表（全量数组，不含正文） |
| POST | `/chapter/snapshot/create` | — | 为当前正文留一份 `manual` 快照 |
| POST | `/chapter/snapshot/restore` | — | 回滚到指定快照；回滚前先为当前正文再留一份快照 |
| POST | `/chapter/check` | — | 量化体检，返回字数/段落/对话占比/破折号/词表命中/章末钩子与综合分；`content_text` 优先于库内正文 |

## 6. 发布导出（2 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/publish/genre/list` | — | 番茄分类表：男频 14 类 + 女频 9 类，顺序稳定 |
| POST | `/publish/export` | — | 整书或指定章节导出：要素、逐章规整正文、全本 TXT、发布体检清单；不分页，响应体可达数 MB |

## 7. 角色、设定与关系图（9 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| POST | `/character/save` | — | 保存角色卡，`character_ulid` 为空即新建 |
| POST | `/character/delete` | — | 删除角色，事务内连带删除其关系边 |
| POST | `/character/list` | — | 项目内角色列表，按类型与关键字过滤（全量数组） |
| GET | `/character/graph/:ProjectULID` | — | 关系图节点 + 边，供图编辑器渲染 |
| POST | `/character/relation/save` | — | 保存关系边，拒绝自环，两端角色须同属本项目 |
| POST | `/character/relation/delete` | — | 删除关系边 |
| POST | `/lore/save` | — | 保存设定或笔记（`lore_type_code='note'`），`content_mode_code` 空则保持原值 |
| POST | `/lore/delete` | — | 删除设定 |
| POST | `/lore/list` | — | 项目内设定列表，按类型与关键字过滤（全量数组） |

## 8. 知识库（8 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| POST | `/knowledge/upload` | — | `multipart/form-data`（`project_ulid`、`doc_name`、`file`），扩展名限 `txt`/`md`/`docx`/`pdf`，写 MinIO 后落库 `pending` 并投递索引任务 |
| POST | `/knowledge/list` | — | 分页查询项目文档，按索引状态过滤 |
| POST | `/knowledge/delete` | — | 删 MinIO 原文 → 删 Manticore 行 → 事务删切片与文档行 |
| POST | `/knowledge/search` | — | 检索并返回结果与可解释的检索过程（`query_terms` / `query_expr` / 候选数 / 是否重排 / 入选 ID） |
| POST | `/knowledge/reindex` | — | 重投索引任务，仅 `indexed` / `failed` 文档可用；先把文档置 `pending` |
| GET | `/knowledge/chunk/list/:DocULID` | — | 分页查询文档切片（query 传 `page_num` / `page_size`） |
| GET | `/knowledge/content/:DocULID` | — | 输出原文二进制（非包络），按类型给 Content-Type，`inline` 展示 |
| GET | `/knowledge/stats/:ProjectULID` | — | 项目知识库概览：文档总数、已索引/待处理/失败数、切片总数 |

## 9. 提示词与工具（9 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/prompt/list` | — | 提示词列表；项目内提示词与全局提示词合并返回，被覆盖项带 `overridden_flag` |
| GET | `/prompt/detail/:PromptULID` | — | 提示词详情（含正文与出厂指纹状态） |
| POST | `/prompt/resolve` | — | 解析输入：请求体 `prompt_code` 优先，否则解析正文首个 token 的 `/code`，返回命中提示词与剥离命令后的正文 |
| POST | `/prompt/save` | `prompt:manage` | 新建/更新提示词；占位符限 `user_input` / `chapter_content` / `context` / `prompt_code`；保留动作编码（`/help` 等）被拒 |
| POST | `/prompt/delete` | `prompt:manage` | 删除提示词，内置不可删 |
| GET | `/tool/list` | — | 工具列表（含参数声明与 `customized_flag`） |
| POST | `/tool/invoke` | — | 试运行工具：按登录用户做归属校验，`content_text` 为空时回落 `chapter_ulid` 的库内正文；结果只读 |
| POST | `/tool/save` | `tool:manage` | 新建/更新工具；内置工具不可改编码，改动推导 `customized_flag` |
| POST | `/tool/delete` | `tool:manage` | 删除工具，内置不可删 |

## 10. 菜单、配置与总览（9 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/menu/nav` | — | 当前用户导航树 + 权限码集合；隐藏页仍下发以便前端注册路由 |
| GET | `/menu/list` | `system:menu:manage` | 管理端平铺菜单列表，含禁用与隐藏项 |
| GET | `/menu/detail/:MenuULID` | `system:menu:manage` | 菜单详情（含上级名称） |
| POST | `/menu/save` | `system:menu:manage` | 新建/更新菜单；`group` 不可配路由，权限码全局唯一，上级不能是自己或下级 |
| POST | `/menu/delete` | `system:menu:manage` | 删除菜单；有下级时拒绝，删除后从角色剔除悬挂权限码 |
| GET | `/menu/permission/catalog` | `system:perm:read` | 权限目录，按首段分组并附引用角色名 |
| GET | `/setting/list` | — | 应用配置列表，附带值类型、默认值与合法区间 |
| POST | `/setting/update` | `system:setting:manage` | 更新配置；键须在白名单，值须为整数并落在区间内 |
| GET | `/stats/overview` | — | 数据总览：项目数、累计字数、今日新增、AI 累计与近 30 天趋势；`project_ulid` 空为全局 |

## 11. AI 对话（5 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| POST | `/chat/send` | — | 流式对话（SSE）：提示词解析 → 上下文装配 → 工具往返 → 流式生成 → 落库与用量记账 |
| POST | `/chat/history` | — | 会话历史，`created_at ASC` 全量返回，包在 `PageDTO` 里（伪分页） |
| POST | `/chat/session/create` | — | 创建会话，名称缺省取首条消息前 20 字 |
| POST | `/chat/session/list` | — | 项目内会话列表（按更新时间倒序，全量数组） |
| POST | `/chat/session/delete` | — | 删除会话，事务内连带删除消息 |

## 12. 自动化工作流（14 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/workflow/template/list` | — | 模板列表（含步骤定义，供前端预览流程） |
| GET | `/workflow/readiness/:ProjectULID` | — | 开跑就绪度：检查项、阻塞项数量、就绪分与补齐路由 |
| POST | `/workflow/run/create` | — | 创建运行；`chapter_ulid_list` 为空时按「项目内空白章 → 按 `new_chapter_count` 新建」解析目标章节 |
| POST | `/workflow/run/quick_start` | — | 一键开跑：只给项目，参数从项目 `auto_*` 取；模板留空时按目标章节现状自动选 |
| POST | `/workflow/run/list` | — | 分页查询当前用户运行，按项目、状态、关键字过滤 |
| GET | `/workflow/run/pending` | — | 待审核收件箱：当前用户停在人工审核门禁的运行 |
| GET | `/workflow/run/detail/:RunULID` | — | 运行详情：步骤时间线、候选正文与库内正文、体检分与复审结论 |
| GET | `/workflow/run/stats` | — | 运行概览：执行中/待审核/已完成/失败数；`project_ulid` 可选 |
| POST | `/workflow/run/approve` | — | 审核通过：候选正文写回章节（覆盖前自动留快照）并继续下一章 |
| POST | `/workflow/run/reject` | — | 审核退回：清空候选正文，`feedback_text` 注入下一轮起草 |
| POST | `/workflow/run/pause` | — | 请求暂停，当前步骤结束后停下 |
| POST | `/workflow/run/resume` | — | 恢复暂停的运行 |
| POST | `/workflow/run/cancel` | — | 请求取消 |
| POST | `/workflow/run/retry` | — | 从失败步骤重试 |

## 13. 创作规划与连续性（13 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| POST | `/outline/node/save` | — | 保存大纲节点；`sort_order=0` 取同级最大值 +1 |
| POST | `/outline/node/delete` | — | 删除大纲节点；有子节点时返回 `ERR_CONFLICT` |
| POST | `/outline/list` | — | 大纲树（节点递归带 `children`） |
| POST | `/outline/scene/save` | — | 保存场景卡；`sort_order=0` 取同一大纲节点下最大值 +1 |
| POST | `/outline/scene/delete` | — | 删除场景卡 |
| POST | `/outline/scene/list` | — | 场景卡列表，`outline_ulid` 空为项目内全部 |
| POST | `/continuity/fact/save` | — | 保存时间事实，状态空值写 `candidate` |
| POST | `/continuity/fact/review` | — | 事实复核，只接受 `confirmed` / `superseded` / `stale` |
| POST | `/continuity/fact/list` | — | 事实列表，按状态与章节过滤 |
| POST | `/continuity/hook/save` | — | 保存伏笔钩子，重要程度空值写 `medium` |
| POST | `/continuity/hook/list` | — | 伏笔列表，按状态过滤 |
| POST | `/continuity/summary/save` | — | 保存章节摘要；不带 `summary_ulid` 时按 `(project, chapter)` 覆盖 |
| POST | `/continuity/summary/list` | — | 摘要列表，按状态与章节过滤 |

## 13.1 正文实体识别（2 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| POST | `/entity/extract` | — | 抽取章节正文实体：规则词表最长匹配优先，`use_model_flag` 为真时模型补齐未命中专名；`persist_flag` 缺省写回 `entity_mentions` 并回填伏笔章节定位 |
| POST | `/entity/list` | — | 查询章节已落库实体提及，可按类型过滤，回填实体名称 |

## 13.2 拆书流水线与创作资产（11 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| POST | `/breakdown/run/create` | — | 创建拆书运行：解析目标章节 → 落库运行与章节明细 → `auto_start_flag` 立即执行 |
| POST | `/breakdown/run/list` | — | 分页查询拆书运行，按项目与状态过滤 |
| GET | `/breakdown/run/detail/:RunULID` | — | 运行详情：章节拆解明细、六维汇总产物与热力图 |
| POST | `/breakdown/run/pause` | — | 请求暂停拆书运行（活跃状态） |
| POST | `/breakdown/run/resume` | — | 继续暂停的拆书运行 |
| POST | `/breakdown/run/cancel` | — | 取消拆书运行 |
| POST | `/breakdown/run/retry` | — | 重试失败的拆书运行（失败章节重置后重新入队） |
| POST | `/craft/asset/list` | — | 创作资产列表，按类型、状态、关键词过滤 |
| POST | `/craft/asset/save` | — | 新建/更新创作资产 |
| POST | `/craft/asset/delete` | — | 删除创作资产（幂等） |
| POST | `/craft/asset/apply` | — | 把资产应用到目标项目：文风资产写入项目 `style_text`，其余记录应用计数 |

## 14. 模型生态与运行状态（13 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| GET | `/model/capability` | — | 当前用户可用能力：`chat_ready`、默认模型、可用模型选项与提示文案（按授权过滤） |
| POST | `/model/provider/list` | `system:model:manage` | 供应商列表（密钥只回掩码与「是否已配置」） |
| POST | `/model/provider/save` | `system:model:manage` | 新建/更新供应商；`api_key_text` 空表示保持原值，密钥 AES-256-GCM 封存 |
| POST | `/model/provider/delete` | `system:model:manage` | 删除供应商；其下仍有模型时拒绝 |
| POST | `/model/provider/test` | `system:model:manage` | 供应商连通性测试（用其下首个启用模型探测），结果写回 `last_test_*` |
| POST | `/model/catalog/list` | `system:model:manage` | 模型目录列表，`provider_ulid` 空查全部，含角色与用户授权回显 |
| POST | `/model/catalog/save` | `system:model:manage` | 新建/更新模型；`role_ulid_list` / `user_ulid_list` 保存时整体覆盖授权 |
| POST | `/model/catalog/delete` | `system:model:manage` | 删除模型；默认模型不可删 |
| POST | `/model/catalog/test` | `system:model:manage` | 单模型连通性测试 |
| POST | `/model/catalog/set_default` | `system:model:manage` | 置为系统默认模型（先清其他行的 `default_flag`） |
| POST | `/model/catalog/grant` | `system:model:manage` | 整体覆盖该模型的角色授权与用户直授 |
| GET | `/model/usage/overview` | `system:usage:read` | 用量总览：区间汇总、按日趋势（缺日补零）、按供应商与按模型分布 |
| GET | `/system/status` | `system:status:read` | 运行状态：进程信息 + 五项依赖健康（并行探测）+ 对话可用性结论 |

## 15. 系统管理（20 条）

| 方法 | 路径 | 权限码 | 说明 |
| --- | --- | --- | --- |
| POST | `/admin/user/list` | `system:user:manage` | 分页查询用户，支持关键字、状态、角色编码过滤（未知角色返回空页） |
| POST | `/admin/user/create` | `system:user:manage` | 创建用户；登录名与邮箱唯一，`role_codes` 空默认挂 `user` |
| POST | `/admin/user/update` | `system:user:manage` | 更新用户；邮箱/头像/备注为指针三态，`role_codes` 整体覆盖 |
| POST | `/admin/user/delete` | `system:user:manage` | 删除用户，连带清角色关联、模型直授、通知；不能删除自己 |
| POST | `/admin/user/reset_password` | `system:user:manage` | 重置密码，`pwd_epoch+1` 使旧令牌失效 |
| POST | `/admin/role/list` | `system:role:manage` | 分页查询角色，回填实时 `user_count` |
| POST | `/admin/role/save` | `system:role:manage` | 新建/更新角色；权限码须已在目录登记，`*` 只允许 `admin` 持有 |
| POST | `/admin/role/delete` | `system:role:manage` | 删除角色；内置不可删，仍有用户挂载时返回 `ERR_CONFLICT` |
| POST | `/admin/audit/list` | `system:audit:read` | 审计记录视图（一行一个 span），分页 + 级别/span/链路/用户/目标/动作/关键字/时间过滤 |
| POST | `/admin/audit/trace/list` | `system:audit:read` | 审计链路视图（一行一次入口请求）：根动作、span 数、AI 调用数、token、耗时、最慢 span |
| POST | `/admin/audit/stats` | `system:audit:read` | 与链路列表同条件的区间概览：链路数/span 数/error 与 warn 链路数/AI 调用/token/平均耗时/慢链路数 |
| GET | `/admin/audit/detail/:AuditULID` | `system:audit:read` | 单条审计详情，含 `request_body` 与 `resp_body` |
| GET | `/admin/audit/trace/:TraceID` | `system:audit:read` | 按链路 ID 拉完整时间线（`created_at_ts` 升序，单次上限 600 个 span） |
| GET | `/admin/audit/action_options` | `system:audit:read` | 动作码下拉选项，带每项条数与中文名 |
| GET | `/admin/audit/retention` | `system:audit:read` | 留存策略现状：天数、清理整点、两类总条数、上次/下次清理时间 |
| POST | `/admin/audit/purge` | `system:audit:read` | 立即执行一次留存清理（审计 + 登录日志），返回删除条数，动作本身落 `system/audit.purge` |
| POST | `/admin/login_log/list` | `system:loginlog:read` | 分页查询登录日志，支持账号/IP 关键字、结果与日期区间过滤 |
| POST | `/admin/job/list` | `system:job:manage` | 分页查询异步任务，回填关联文档名 |
| GET | `/admin/job/stats` | `system:job:manage` | 任务状态概览：排队/执行中/成功/失败数 |
| POST | `/admin/job/retry` | `system:job:manage` | 重试失败任务：任务置 `queued`、`retry_count=0`，文档置 `pending` 后重投队列 |

## 16. 分组条数核对

| 分组 | 条数 |
| --- | --- |
| 认证与个人中心 | 6 |
| 站内通知 | 5 |
| 项目与 AI 开书 | 8 |
| 卷与章节 | 11 |
| 发布导出 | 2 |
| 角色、设定与关系图 | 9 |
| 知识库 | 8 |
| 提示词与工具 | 9 |
| 菜单、配置与总览 | 9 |
| AI 对话 | 5 |
| 自动化工作流 | 14 |
| 创作规划与连续性 | 13 |
| 正文实体识别 | 2 |
| 拆书流水线与创作资产 | 11 |
| 模型生态与运行状态 | 13 |
| 系统管理 | 20 |
| **合计（`/api/v1`）** | **145** |
| 探针（`/health`、`/ready`） | 2 |
| **路由注册总数** | **147** |

## 17. 跨模块规则

| 模块 | 规则 |
| --- | --- |
| 认证 | 登录名或邮箱均可登录（`UserRepo.GetByAccount` 同时匹配两列）；登出后同一令牌访问任意接口返回 401 |
| 个人中心 | `UserProfileUpdateREQ` 只允许改 `user_email`、`avatar_url`、`remark_text`；旧密码不符返回 `ERR_UNAUTHORIZED` |
| 项目 | `project_status` 取 `draft` / `serial` / `completed`，创建固定 `draft`；删除项目覆盖 18 张子表并在事务外清理 MinIO 与 Manticore |
| AI 开书 | `target_chapter_count` 缺省 12；`plan` 不落库，`apply` 单事务落库，生成失败返回 `ERR_AI_PROVIDER`，模型未授权返回 `ERR_FORBIDDEN` |
| 卷与章节 | 卷与章节的排序号传 0 表示取同级最大值 +1；`ChapterUpdateREQ` 是整体覆盖，正文与梗概为指针三态 |
| 角色与设定 | 关系边拒绝自环且两端须同项目；`lore_type_code='note'` 的创作笔记禁止注入 AI 上下文 |
| 知识库 | 上传超限与非法扩展名返回 `ERR_INVALID_PARAM`；`search_mode` 仅 `hybrid` 走双通道，其他值按 `keyword`；`top_k_count` 缺省取应用配置 `rag_top_k` |
| 提示词 | 同编码的项目提示词覆盖全局提示词；模板占位符保存期校验，未登记直接拒绝 |
| 工具 | 内置 7 个工具不可删、不可改编码；工具不在请求体里点名，服务端下发启用工具声明由模型自行决定调用 |
| 菜单与权限目录 | `page` 行承载页面权限码，`action` 行只登记权限码不进导航；隐藏页仍下发以便深链可达 |
| AI 对话 | `@` 引用两类来源（素材库与历史会话）；引用文档须为本项目或全局库，跨项目返回 `ERR_FORBIDDEN` |
| 创作规划 | 大纲节点 `node_type_code` 取 `volume` / `arc` / `storyBlock` / `chapter`；父子成环与「有子节点不可删」由 service 校验 |
| 连续性 | 事实复核不允许退回 `candidate`；一章一条摘要由 `(project_ulid, chapter_ulid)` 先查后写保证 |
| 正文实体 | 偏移按 rune 左闭右开；抽取默认写回并整章覆盖；伏笔回填只补空字段并推进 `planned→planted→echoed` |
| 拆书资产 | 运行状态 `queued/running/succeeded/failed/canceled/paused`；章节明细按章一行；创作资产不随项目删除，应用文风资产覆盖目标项目 `style_text`（截断 1000 字） |
| 模型生态 | 供应商承载网关与凭据，模型是授权最小单位；管理员（含 `*`）可见全部启用模型，其余按角色授权与用户直授并集过滤 |
| 用量与运行状态 | 日期格式 `YYYY-MM-DD`，缺省近 14 天，起止倒置自动纠正；`success_rate_value` 取 0–1 |
| 系统管理 | 用户与邮箱唯一；内置角色 `admin` / `user` 不可删、不可改编码；审计的 `trace_id` 精确匹配，`action_code` 与 `keyword_text` 走全文匹配 |
