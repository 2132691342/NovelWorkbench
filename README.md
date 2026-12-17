# NovelWorkbench

前后端分离的 AI 长篇小说创作工作台：以「项目 → 卷 → 章节」为写作主线，把大纲、正文、角色、设定、知识资料、提示词资产与自动化工作流收进同一个工作台，同时提供完整的 SaaS 管理能力。账号不开放注册，由管理员创建并分配角色。

设计优先级：**稳定性 > 体验 > 性能**。写入动作由作者显式触发，AI 产出不自动成为权威数据；中间件故障降级而非阻断写作；不接入向量模型，检索基于关键词、结构化权威数据与对话模型重排，结果可解释、索引可重建。

## 能力总表

| 模块 | 能做什么 |
| --- | --- |
| 自动化工作流 | 选项目即开跑（参数取项目默认值、模板按章节现状自动判断：有空白章走「逐章成稿」，全是成稿走「存量打磨」）；三条内置模板「逐章成稿（起草 → 量化体检 → 条件修订 → AI 复审 → 人工审核门禁 → 定稿入库 → 生成摘要）/ 存量打磨 / 批量去 AI 味」；开跑前九项就绪度体检（分数 + 未就绪清单，只提示不硬拦）；待审核收件箱跨项目汇总（最多 10 条）；暂停 / 继续 / 取消 / 重试与重启后自动恢复；每步落一条含耗时、输出与指标的时间线 |
| 写作工作台 | 卷章目录树、CodeMirror 6 正文编辑、实时字数与保存状态、快照留档与回滚、章节量化体检面板；顶栏入口带 `?chapter=` 深链跳到工作流并预选本章 |
| AI 开书 | 一句创意生成开书方案（书名、卖点、简介、文风、卷章梗概、角色卡、世界观规则），逐字段修改后单事务落库为项目 + 卷章 + 角色 + 设定 + 两级大纲 |
| AI 助手 | `/chat/send` SSE 流式对话，含思考过程、15s 心跳与 6 分钟空闲看门狗；系统级注入身份、上下文与任务提示词，历史全量按原生角色注入；`/` 触发 22 条任务提示词与 8 个本地动作，`@` 引用文档 / 章节 / 摘要 / 角色 / 设定 / 历史会话；模型自行决定是否调用工具（往返上限 4 轮）；一键插入章节或替换整章 |
| 素材库与知识库 | 单一入口四页签（角色与 X6 关系图 / 世界观设定 / 笔记 / 文档）；文档上传到 MinIO、经 RabbitMQ 异步索引，Manticore CJK ngram 召回，双词法通道 + RRF + 可选对话模型重排，检索过程可追踪 |
| 提示词资产 | 9 个创作流程共 22 条内置任务提示词（含拆书流水线 6 个汇总维度），全局与项目两级作用域（同编码项目覆盖全局）；占位符白名单保存期校验；内置资产按内容指纹升级，作者改动不被覆盖 |
| 工具资产 | 7 个内置工具（章节体检 / 去 AI 味扫描 / 章节摘要 / 角色出场 / 伏笔回收 / 设定检索 / 正文实体识别）由服务端确定性执行，声明随请求下发、由模型决定调用，结果以 tool 消息回填 |
| 正文实体识别 | 词表（角色名/别名/设定名）最长匹配优先 + 可选模型补齐，写入 `entity_mentions` 区间索引；编辑器按类型高亮与对白高亮，伏笔章节定位自动回填；`entity_extract` 工具与工作流 `extract` 步骤复用同一实现 |
| 拆书与创作资产 | 逐章并发拆解（断点续跑、暂停/继续/取消/重试）→ 六维汇总（人物/结构/文风/技巧/世界观/全貌）→ 沉淀 `craft_assets` 跨项目复用；文风资产应用写入目标项目文风设定 |
| 工艺规则库 | 11 条可量化写作工艺规则（钩子/爽点/悬念间隔、叙事段上下限、惊喜词密度、黄金三章红线、断章位置、对白占比），阈值来自 `configs/craft_rules.json` 与设置页覆盖，体检分数据此扣分 |
| 编辑器体验 | 排版设置（字体/字号/行高/段间距/首行缩进/minimap）、对白高亮、实体高亮样式；12 套内置主题（浅色 7 + 深色 5）与明暗跟随 |
| 创作规划与连续性 | 卷 / 幕 / 故事块 / 章节四级大纲树与场景卡；时序事实复核、伏笔钩子状态流转、章节摘要与 stale 标记 |
| 发布导出 | 对齐番茄口径：整书发布包（书名 / 署名 / 分类 / 状态 / 简介 + 逐章「第N章 标题」+ 去 Markdown 的纯文本正文 + 全本 TXT），23 个分类由 `domain.PublishGenreOptions()` 单表提供（男频 14 + 女频 9）；发布体检清单按 error / warn / info 分级给建议 |
| 用户与角色权限 | JWT 登录（HS256，默认 168 小时，密码版本随改密递增使旧令牌失效）、bcrypt 存储、登出写 Redis 黑名单；用户 / 角色 CRUD，删除用户或角色自动清理授权 |
| 菜单与导航 | 后端驱动菜单树（`GET /menu/nav`），分组 / 页面 / 动作三类，`menus.perm_code` 即权限登记，权限目录由菜单汇总；前端路由按导航动态注册，页面另有 `meta.permCode` 兜底 |
| 审计与登录日志 | 除登录、登出与 `/chat/send` 外的所有 POST 落一条 `http` span 到 Manticore `nw_audit`（请求体与响应体各采样 32KB、凭据脱敏），工作流步骤与 AI 调用另写子 span，`parent_span_code` 串成调用瀑布；留存默认 30 天，每日按 `audit_purge_hour`（默认 03:00）清理，可手动触发 |
| 模型生态 | OpenAI 兼容与 Anthropic 双协议；供应商 → 模型目录 → 角色授权 / 用户直授；密钥 AES-256-GCM 封存且仅回显掩码；连通性测试、系统默认模型、按日聚合用量 |
| 用量与运行状态 | 调用数 / token / 延迟 / 成功率按供应商、模型、调用类型聚合（5 秒批量落库）；运行状态页并发探测 PostgreSQL、Redis、RabbitMQ、MinIO、Manticore 与模型可用性 |
| 任务中心与通知 | `jobs` 状态机 `queued → running → success / failed`，失败可重试；站内通知按用户隔离，含索引完成与工作流结果提醒 |

## 技术栈

| 层 | 选型与版本 |
| --- | --- |
| 后端 | Go 1.24 + Gin 1.11 + GORM 1.31（pgx）+ Viper 1.21 + Zap 1.28 + eino 0.9.23（OpenAI 兼容 / Anthropic 组件）；`CGO_ENABLED=0`，构建标签 `netgo osusergo`，禁 cgo |
| 前端 | Vue 3.5 + TypeScript 6 + Vite 8.2 + Element Plus 2.14 + Pinia 4 + Vue Router 5 + UnoCSS + ECharts + AntV X6 + CodeMirror 6 + Vue I18n；pnpm workspace 单仓（根应用 + 4 个内部包） |
| 中间件 | PostgreSQL 16（pgvector 镜像）、Redis 8、RabbitMQ 4、MinIO、Manticore（HTTP SQL API） |
| 部署 | Docker Compose / Podman Compose；后端静态二进制 + 前端 nginx（反代 `/api`、关闭 SSE 缓冲）；GitHub Actions CI 与 tag 发布 GHCR |

## 快速开始

前置：Go 1.24、Node 22 + pnpm 10.34.9、Docker（或 Podman）与 Compose。

```bash
# 1. 环境变量：compose 从 .env 读取，模板内全是占位值
#    必须替换：NW_JWT_SECRET、NW_POSTGRES_PASSWORD、NW_REDIS_PASSWORD、
#    NW_RABBITMQ_URL、NW_MINIO_ACCESS_KEY/SECRET_KEY、NW_MANTICORE_BASE_URL、
#    NW_APP_ADMIN_PASSWORD（compose 用 :? 强制校验，缺一项直接拒绝启动）
cp .env.example .env

# 2a. 全栈容器（额外拉起 postgres / redis / rabbitmq / minio / manticore）
docker compose --profile infra up -d --build
#   http://localhost:14399 为唯一对外入口（前端 nginx 反代 /api）

# 2b. 仅应用容器（中间件用已有实例，先按 .env 填好地址）
docker compose up -d --build
```

启动行为：PostgreSQL 连接失败即退出；Redis 未配置即退出；RabbitMQ / MinIO / Manticore 失败只告警降级。自动迁移 40 张表（`audit_logs` 启动即删，PG 实际存活 39 张），播种 22 条内置提示词、7 个工具、3 个工作流模板、15 项默认配置（含 11 项工艺规则阈值）、2 个内置角色、30 行内置菜单；用户表为空时用 `NW_APP_ADMIN_PASSWORD` 创建管理员 `admin`（缺省 `Admin@123456`，生产必改）。

本地开发（后端读 `backend/configs/config.yaml`，缺省值由 `NW_*` 覆盖）：

```bash
# 中间件：只起五个依赖容器
docker compose --profile infra up -d postgres redis rabbitmq minio manticore

# 后端：jwt.secret 与 postgres.host 为启动必填，Redis 未配置会直接退出
cd backend
NW_JWT_SECRET=dev-only-secret \
NW_POSTGRES_HOST=127.0.0.1 NW_POSTGRES_PASSWORD=<db-password> \
NW_REDIS_ADDR=127.0.0.1:6379 NW_REDIS_PASSWORD=<redis-password> \
go run ./cmd/server

# 前端：开发服务器 4000 端口，/api 反代到 http://127.0.0.1:8080
cd frontend
corepack enable && corepack prepare pnpm@10.34.9 --activate && pnpm install && pnpm dev
# 反代目标可用 NW_DEV_PROXY_TARGET 覆盖
```

## 仓库结构

```
backend/            Go 服务：api → service → repo → domain，ai / infra / pkg 为叶子能力层
  cmd/server        装配启动：配置、迁移与自愈、仓储服务、路由、优雅关闭
  configs/          配置模板（凭据留空，由 NW_* 环境变量注入）
  internal/         api 28 / service 52 / repo 31 / domain 25 / ai 18 / infra 6 / pkg 13 个源文件
frontend/           Vue 3 单页应用（pnpm workspace 单仓）
  src/              api、request、router、permission、store、layout、views、composables
  packages/         内部包：@novelworkbench/components、hooks、request、styles
deploy/podman/      Podman 发布资产：预构建产物镜像、编排、deploy.sh 与端口自愈
doc/                架构、模块、平台、AI、提示词、工作流、发布、数据、存储、接口、安全、部署、前端、测试
docker-compose.yml  应用编排 + `infra` profile 本地中间件（对外 14399）
.env.example        环境变量模板（不含真实凭据）
.github/workflows/  ci.yml（vet / build / test / 前端构建）与 release.yml（tag 发布镜像）
```

## 文档

| 文档 | 内容 |
| --- | --- |
| [doc/architecture.md](doc/architecture.md) | 系统定位、总体结构、分层与禁止事项、请求生命周期、启动装配、三条核心链路、前端与部署架构、设计取舍 |
| [doc/modules.md](doc/modules.md) | 创作业务模块：项目卷章、角色设定、大纲连续性、知识库、对话、提示词、工具、模型生态、用量、发布导出 |
| [doc/platform.md](doc/platform.md) | 平台管理：认证、用户角色权限、菜单导航、审计与登录日志、应用配置、通知、任务中心、模块依赖 |
| [doc/ai.md](doc/ai.md) | 模型网关、上下文装配与优先级、消息序列、提示词注入、无向量检索、流式协议、用量与安全边界 |
| [doc/prompts.md](doc/prompts.md) | 22 条内置任务提示词的结构、编码契约、构造规则、指纹升级，以及与工具 / 工作流的分工 |
| [doc/entity.md](doc/entity.md) | 正文实体识别：词表装配、确定性匹配、模型补齐、区间持久化、伏笔回填与编辑器高亮 |
| [doc/breakdown.md](doc/breakdown.md) | 拆书流水线与创作资产：六维汇总、运行治理、资产沉淀与应用、前后端入口 |
| [doc/workflow.md](doc/workflow.md) | 自动化工作流：模板与步骤类型、推进与门禁、运行参数、上下文装配、就绪度、失败恢复、接口 |
| [doc/publish.md](doc/publish.md) | 发布导出与番茄对齐：分类表、标题与正文规整、全本 TXT、发布体检清单、前端入口 |
| [doc/database.md](doc/database.md) | 数据模型：存储分工、命名约定、表结构与枚举 |
| [doc/storage.md](doc/storage.md) | 存储运行时：非关系存储、启动播种与自愈、事务一致性、索引约束、迁移与备份 |
| [doc/api.md](doc/api.md) | 接口契约：统一包络、业务码与 HTTP 映射、中间件链、权限码、探针、分页与前端消费 |
| [doc/endpoints.md](doc/endpoints.md) | 按模块分组的完整接口清单（`/api/v1` 业务路由 + 两条探针） |
| [doc/security.md](doc/security.md) | 认证、授权、密钥封存、审计、上传限制、信任边界、威胁对策与运维清单 |
| [doc/deploy.md](doc/deploy.md) | 容器与镜像、nginx 与 SSE、配置与环境变量、启动顺序、Compose / Podman、CI/CD、自愈 |
| [doc/frontend.md](doc/frontend.md) | 工程结构、设计系统、状态与数据流、路由权限、页面实现、编辑器分工、国际化、构建 |
| [doc/test.md](doc/test.md) | 测试策略、8 个后端文件 14 条用例、1 个前端文件 3 条用例、切分依据与 CI 门禁 |

## 约定

- 依赖方向单向：`api → service → repo → domain`；`ai` / `infra` / `pkg` 不反向依赖上层。
- 主键为带业务前缀的 ULID（`PRJ_` / `CHP_` / `MSG_` …）；业务码是字符串（`SUCCESS` / `ERR_*`），HTTP 状态码仍是 int。
- 业务路由只开放 GET / POST，删除走 `POST /xxx/delete`；路径参数放在末尾（`/menu/detail/{MenuULID}`）。
- 字段带显式后缀（`project_name`、`genre_code`、`created_at`）；时间出参统一 RFC3339 字符串。
- 源文件 ≤500 行；导出符号有注释；文件头一句话说明职责。
- 不引入 cgo；不接入向量模型；不开放注册。
