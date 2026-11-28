# 前端设计

本文说明 NovelWorkbench 前端（`frontend/`）的工程结构、设计系统、状态与数据流、路由与权限、页面实现与构建发布。

工程骨架采用「根应用 + 内部包」的 pnpm workspace 单仓：布局外壳、`Menu` 的 ElMenu 渲染、TagsView、Breadcrumb、ContentWrap、CountTo、LocaleDropdown、ContextMenu、Backtop 等通用件集中在 `src/components/` 与 `packages/`，只承载与业务无关的通用能力；业务页面全部留在 `src/views/`。`packages/styles` 是品牌令牌的唯一改造点，其余组件保持 Element Plus 默认行为。

## 1. 工程结构与构建

### 1.1 目录职责

前端是 pnpm workspace 单仓：根应用 + 4 个内部包。内部包只承载与业务无关的可复用能力，业务代码全部留在 `src/`。

| 路径 | 职责 |
| --- | --- |
| `src/main.ts` | 入口：Pinia → 导航/鉴权 → i18n → 全局组件 → Element Plus → 路由 → 挂载 |
| `src/App.vue` | 根组件：`ConfigGlobal` 包裹 `RouterView`；用 `useMediaQuery`（≤767px）同步 `appStore.mobile`，窄屏自动切抽屉导航并在路由变化时收起 |
| `src/api/` | `http.ts`（get/post 薄封装）、`contracts.ts`（后端 VO 类型）与各业务模块 |
| `src/request/` | 请求实例：注入令牌、解包包络、401 会话过期 |
| `src/layout/` | `Layout.vue`（四种布局外壳）、`components/`（`PrimaryNav`、顶栏布局切换、项目切换、通知铃铛）、`menuIcons.ts` |
| `src/router/` | 常量路由表（登录 / 404 / 业务外壳）；业务页面由后端菜单动态注册 |
| `src/permission.ts` | 唯一全局守卫：登录态、动态路由注册、项目作用域补全、页面权限码 |
| `src/store/modules/` | `user`（含导航树与权限码）、`permission`（路由表）、`project`、`app`、`locale`、`tagsView`、`notification` |
| `src/components/` | 通用组件（`Menu`、`ContentWrap`、`CountTo`、`Footer`、`LocaleDropdown`、Logo、Breadcrumb、TagsView、ContextMenu、Collapse、Echart、ConfigGlobal、UserInfo、Backtop、Error） |
| `src/views/` | 业务页面目录 |
| `src/views/Workflow/components/` | 工作流页的 7 个组件：`WorkflowReadinessPanel.vue`（九项就绪度）、`WorkflowCreateDialog.vue`（三步向导）、`WorkflowConstraintStep.vue`（第 3 步约束表单）、`WorkflowRunCard.vue`（运行卡片）、`WorkflowRunDrawer.vue`（运行详情抽屉）、`WorkflowReviewPanel.vue`（待审核时的候选正文与通过/退回）、`WorkflowStepTimeline.vue`（按章分组的时间线） |
| `src/views/Workspace/` | 写作台：`index.vue`（三栏装配与顶栏动作）、`WorkspaceTree.vue`（卷章目录树）、`ChapterEditor.vue`（CodeMirror）、`ChapterCheckPanel.vue`（体检结果）、`AiPanel.vue` + `ChatComposer.vue` / `ChatMessage.vue` / `ComposerPopup.vue` / `ThinkingPanel.vue`（AI 面板与输入区）、`SnapshotDialog.vue`（快照）、`PublishExportDrawer.vue`（发布导出：要素/体检/章节/全本预览）、`chatStream.ts` / `composerCommands.ts` / `useChatRefs.ts` / `wordCount.ts`（流式解析、斜杠注册表、引用装配、字数） |
| `src/composables/` | `usePageQuery.ts`（分页列表状态）、`useSSE.ts`（流式请求） |
| `src/views/Workspace/useChatSessions.ts` | AI 面板的会话与历史装配（会话列表、当前会话、消息加载与增删） |
| `src/utils/` | `storage.ts`、`time.ts`、`table.ts`（表格行类型还原）、`routerHelper.ts` |
| `src/locales/` | 界面壳文案（`zh-CN.ts`），业务文案由后端数据提供 |
| `packages/components` | `Icon`（按名称渲染已注册图标）与 `ThemeSwitch`（明暗切换）、图标注册表 |
| `packages/hooks` | `useForm` 与校验器（表单状态机） |
| `packages/request` | `createRequest`：axios 实例工厂，含前置钩子、响应解包与错误转交（只实现业务用到的 GET / POST） |
| `packages/styles` | 品牌令牌、Element Plus 变量桥接、按钮五态与页面骨架类（唯一改造点） |

### 1.2 样式加载顺序

`src/main.ts` 与 `packages/styles/src/index.less` 决定层叠优先级，后加载者覆盖先加载者：

1. `element-plus/dist/index.css`：组件库基础样式。
2. `virtual:uno.css`：UnoCSS 原子类（`header-action` 等快捷方式在 `uno.config.ts`）。
3. `@novelworkbench/styles` → `var.css`：品牌五色 + Element Plus 变量桥接 + 语义令牌 + 明暗两套。
4. `@novelworkbench/styles` → `button.css`：按钮五态体系。
5. `@novelworkbench/styles` → 其余：`index.less` 内配置项重置与 `.nw-page` / `.nw-toolbar` / `.nw-badge` 骨架类。
6. `element-plus/theme-chalk/dark/css-vars.css`：暗色变量。

### 1.3 构建配置

| 项 | 值 | 来源 |
| --- | --- | --- |
| 包管理 | pnpm 10 workspace（`packages/*`） | `pnpm-workspace.yaml` |
| 依赖版本 | `vue` 3.5.41、`element-plus` 2.14.4、`typescript` | `pnpm-workspace.yaml` 的 `catalog` |
| 别名 | `@` → `./src` | `vite.config.ts` |
| 插件 | `@vitejs/plugin-vue`、`-jsx`、`UnoCSS`、`@intlify/unplugin-vue-i18n` | `vite.config.ts` |
| dev 端口 | 4000 | `vite.config.ts` |
| dev 代理 | `/api` → `NW_DEV_PROXY_TARGET`（默认 `http://127.0.0.1:8080`） | `vite.config.ts` |
| 构建分包 | `vendor-vue`、`vendor-element`、`vendor-editor`、`vendor-canvas`、`vendor-doc` | `vite.config.ts` 的 `codeSplitting.groups` |
| 构建产物 | `dist` | `.env.pro` 的 `VITE_OUT_DIR` |
| 构建脚本 | `vue-tsc --noEmit && vite build --mode pro` | `package.json` 的 `scripts.build` |
| 类型严格度 | `strict`、`noUnusedLocals`、`noUnusedParameters`、`noEmit` | `tsconfig.json` |

分包目标：首屏只加载 `index` + `vendor-vue` + `vendor-element`；CodeMirror、ECharts/X6、docx/pdf/marked 各自独立，进入对应页面才下载。

### 1.4 组件注册约定

- **Element Plus 全量注册**（`app.use(ElementPlus)`）：业务页直接写 `<ElButton>`、`<ElTable>`，不逐页维护 import 清单，也不会因漏注册而渲染失败。全量样式在入口统一引入。
- **图标按需注册**：`src/icons.ts` 登记实际用到的 `mdi:*` 图标，`Icon` 组件全局可用；新增图标在此追加一行 import + 一条映射。
- **业务菜单图标**：后端只存语义编码（`dashboard` / `book` / `tree`…），前端在 `src/layout/menuIcons.ts` 映射为具体图标，未登记编码回落到通用文件图标。

## 2. 设计系统

### 2.1 品牌五色

品牌五色是唯一色源，页面内禁止硬编码替代色值（`packages/styles/src/var.css`）：

| 变量 | 值 | 角色 |
| --- | --- | --- |
| `--saas_dashboard-color-1` | `#6366f1` | 主色（按钮描边、激活态、图表主序列） |
| `--saas_dashboard-color-2` | `#818cf8` | 主色亮阶（悬停、暗色主色） |
| `--saas_dashboard-color-3` | `#e0e7ff` | 主色浅阶（按下底、选中底） |
| `--saas_dashboard-color-4` | `#f8fafc` | 页面底色 |
| `--saas_dashboard-color-5` | `#1e293b` | 正文字色 |

### 2.2 语义令牌

业务样式只使用语义令牌，令牌再指回品牌色，换肤只需改一处：

| 组 | 令牌 |
| --- | --- |
| 主色 | `--nw-primary`、`--nw-primary-soft`、`--nw-primary-light` |
| 文本 | `--nw-ink`、`--nw-text-secondary`、`--nw-text-muted` |
| 表面 | `--nw-surface`、`--nw-surface-subtle`、`--el-fill-color-light` |
| 描边 | `--nw-border`、`--nw-border-soft` |
| 状态 | `--nw-success`、`--nw-warning`、`--nw-danger`、`--nw-info` |
| 圆角 | `--nw-radius-sm`(4) / `base`(6) / `md`(8) / `lg`(10) / `xl`(12) |

圆角只有五档，控件 6、输入与按钮 8、卡片 10、弹层 12，不做大圆角设计。

### 2.3 Element Plus 变量桥接与暗色

`html:root` 把 Element Plus 的主色、背景、描边、文本变量指向品牌色；`html:root.dark` 提供整组暗色值（主色切到 `--saas_dashboard-color-2`，表面切到 `#151e30` / `#0b1120`）。
主题切换由 `useAppStore().isDark` 驱动 `useTheme()` 切换根节点的 `dark` class，`ConfigGlobal` 的 `ElConfigProvider` 保证组件语言包与断点一致。

### 2.4 按钮五态（镂空线条风格）

`packages/styles/src/button.css` 同时覆盖 `.el-button` 与业务自定义按钮 `.nw-button`。默认态是「透明底 + 1px 描边 + 主色字」的镂空形态，只有悬停与按下才填底色，一屏几十个按钮不会糊成色块。

| 状态 | 表现 | 实现 |
| --- | --- | --- |
| DEFAULT | 透明底、描边、主色字 | `--nw-btn-*` 变量组 |
| HOVER | `scale(1.05)` 放大 + 淡底 + 描边提亮 + 浮起投影 | `transform: scale(var(--nw-btn-hover-scale))` |
| PRESSED | `scale(0.95)` 缩小 + 底色加深 + 投影收敛 | `:active`，过渡压到 0.08s |
| DISABLED | 透明度 0.45、`not-allowed`、无缩放 | `.is-disabled` / `:disabled` |
| LOADING | 转圈 + 微光扫过、保持底色不闪烁 | `.is-loading::after` 渐变扫动 |

图标按钮与小尺寸按钮放大到 `1.08` / 按下 `0.92`，小尺寸需要更大相对位移才可感知。全局 `prefers-reduced-motion` 下关闭缩放与扫光。

### 2.5 页面骨架类

业务页统一用全局类，避免每页各写一套间距：`.nw-page`（纵向栅格 + 入场动画）、`.nw-toolbar`（工具条）、`.nw-grid`、`.nw-hint`、`.nw-badge` 及四个色调变体。

### 2.6 回到顶部与滚动容器

`components/Backtop` 绑定内容区滚动容器 `.v-layout-content-scrollbar > .el-scrollbar__wrap`，与应用外壳的 `ElScrollbar` 类名同源。
`ElBacktop` 的 `target` 选择器找不到元素时会在 `onMounted` 抛错（`target does not exist`），而它和页面组件在同一个
调度队列里 flush：抛错会中断本轮渲染，页面数据已经请求回来但 DOM 永远不更新，且控制台只有一条 Element 的 `throwError`。
改外壳类名时必须同步这里，否则表现为「接口 200、页面空白/数字全是 0」。

### 2.1 输入区弹层的键盘可达性

写作台的 `/` 与 `@` 弹层最高 300px，候选多时会超出可视区。`ComposerPopup.vue` 用 `scrollActiveIntoView` 在 `commandActiveIndex` / `refActiveIndex` 变化时把当前项滚进弹层可视区（上下留 6px 余量），因此纯键盘上下选择时高亮项始终可见，不需要鼠标滚轮介入。弹层只接管 `↑ ↓ ← → Enter Tab Esc`；光标前没有触发词时（点「@ 引用」钉住的弹层）方向键仍归正文光标。

## 3. 状态与数据流

### 3.1 七个 Store

| Store | 职责 | 持久化 |
| --- | --- | --- |
| `user` | 令牌、当前用户、导航树、权限码；`login` / `logout` / `fetchProfile` / `loadNav` / `clearSession` | 仅 `token`（`nw-session-v2`） |
| `permission` | 后端导航树生成的路由表；`generateRoutes` / `setIsAddRouters` / `reset` | 否 |
| `project` | 当前项目、项目选项；`selectProject` / `syncFromRoute` / `loadProjectOptions` | 仅 `currentProjectUlid`（`nw-project-v1`） |
| `app` | 折叠、暗色、移动端断点、页面 loading、布局模式 | `collapse` / `layout` / `isDark` |
| `locale` | 界面语言（当前仅 zh-CN） | `lang` |
| `tagsView` | 多页签与 keep-alive 缓存名单 | 否 |
| `notification` | 未读数与最近一条通知 | 否 |

`menu` store 已并入 `user`：导航树与权限码只在登录态存在，拆成两个 store 会导致登出时清理顺序耦合。

### 3.2 请求层

`src/request/index.ts` 基于 `@novelworkbench/request` 的 `createRequest` 构造实例：

1. `beforeRequest` 注入 `Authorization: Bearer <token>`（令牌来自 `localStorage`，SSE 与普通请求同源）。
   请求体是 `FormData` 时**不写 `Content-Type`**：必须交给浏览器生成带 boundary 的 `multipart/form-data`，
   写死 `application/json` 会让后端 `ShouldBind` 收不到任何字段（表现为上传接口 400「project_ulid 不能为空」）。
2. `transformResponse` 解包后端包络：`resp_code === 'SUCCESS'` 时直接返回 `data`，否则抛 `ApiError`（保留 `resp_code` / `resp_message` / `trace_id` / `http_status`）。
3. 统一出口 `send()`：写动作（路径末段命中写动作白名单）自动附加 `Idempotency-Key`，并把「相同 URL + 相同请求体」的在途请求合并为一次；查询类 POST 不带键、不合并。401 视为会话过期，清本地会话并跳登录（登录接口自身的 401 是凭据错误，单独放行）；其余失败按 `silent` 决定是否弹 `ElMessage`。

`src/utils/idempotency.ts` 只提供 `newActionId()`（26 位 ULID，时间有序）；在途合并与按键注入都在 `request/index.ts`，其 `WRITE_ACTION_FLAGS` 必须与后端 `idempotentActionVerbs` 保持同一份末段清单，任一侧新增写接口都要同步。

### 3.2.1 等待中的行内动作

表格行内的删除等动作统一用 `composables/useRowAction.ts`：同一时刻只允许一个行内动作在飞，`isPending(rowKey)` 把加载态精确落在被点击那一行，`busyFlag` 让其余行按钮同时置灰，避免连点造成重复请求。弹窗内的提交仍由各自 `saving` 状态驱动按钮 `:loading`。

`src/api/http.ts` 是业务模块唯一依赖的薄封装：`get<T>` / `post<T>` 返回解包后的数据，`silent_error: true` 静默失败，支持 `timeout` / `responseType` / `onUploadProgress`。

### 3.3 SSE

`composables/useSSE.ts` 用 `fetch` + `ReadableStream`（axios 不支持流式响应）：`parseSseBuffer` 只消费完整行，跨 chunk 断行与多事件粘包都能处理；`useSSE()` 暴露 `streamingFlag` / `startStream` / `stopStream`（AbortController 中止）。

### 3.4 写作台会话装配

`views/Workspace/useChatSessions.ts` 把「有哪些会话、当前是哪个、消息有哪些」从面板里拆出来：
`useChatSessions(projectUlid, onLoaded)` 返回会话列表、当前会话 ULID、消息列表、加载态与 `loadHistory` / `loadSessions` / `createSession` / `deleteSession`。
后端消息视图对象到面板展示态的转换（补 `reference_list`、清 `streaming_flag`）也在该文件内，面板只管流式渲染与结果处置。

### 3.5 写作台 AI 面板

输入区两个触发符共用同一个弹层，语义按「谁执行」划分：

| 触发符 | 内容 | 执行方 | 是否耗模型 |
| --- | --- | --- | --- |
| `/` | 本地动作（8 个）+ 任务提示词（8 条，按流程分组） | 前端就地执行 / 后端注入系统级消息 | 否 / 是 |
| `@` | 素材库（角色/设定/章节/摘要/文档）+ 历史会话 | 后端按 ULID 装配进上下文块，会话逐条归档 | 否 |

- **斜杠动作**：`composerCommands.ts` 是唯一事实来源，`/help` `/clear` `/new` `/attach` `/copy` `/check` `/focus` `/snapshot` 共 8 个。
  动作编码在客户端保留，后端 `domain.IsReservedActionCode` 同步拒绝同编码的任务提示词保存（否则同一句 `/help` 会依实现顺序走向两个分支）。
  弹层里动作排在前、标「本地」；任务提示词排在后、标「注入」，按创作流程（开书规划 / 写正文 / 修问题 / 质检）分组，每条带「什么时候用」，一眼可辨该点哪条、哪条会调用模型。
- **动作分发**：输入区自理 `/clear`；`/help` `/new` `/attach` `/copy` 交给 `AiPanel`；`/check` `/focus` `/snapshot` 冒泡到写作台用当前章执行。
  正文以 `/动作` 开头直接回车也会执行动作并保留剩余正文，不进入发送链路。
- **斜杠提示词**：输入 `/` 唤起任务提示词候选（按创作流程分组，按编码与名称过滤，↑↓ 选择，Enter/Tab 确认，Esc 关闭），选中后写成 `/prompt_code` 徽标并清掉触发词。
- **@ 引用**：输入 `@` 唤起选择器，默认「全部」页签跨六类来源聚合检索（名称前缀 > 名称包含 > 说明包含），另有角色/设定/章节/摘要/文档/会话六个分页签；
  `← →` 切页签、`↑ ↓` 选条目、`Enter` 确认，多选后以标签形式挂到输入区，发送时装配为 `ref_*_ulid_list`。
  聚合页签下每条候选标出来源，选中按条目自身来源写回对应列表；触发词被删掉即自动收起，方向键交还正文。
  创作笔记（`lore_type_code=note`）连候选都不出现，后端也拒绝其作为引用入参。
- **历史会话引用**：`@会话` 列出本项目其他会话，注入时把整段对话导出成逐条编号的归档（序号、角色、时间、工具标签、正文），
  条数一条不删，只有单条正文超 4000 字时才保留首尾并标注省略字数；当前会话不出现在候选里，后端也拒绝引用自身。
- **命令速查**：`/help` 或工具栏「/ 速查」把当前可用的动作、提示词与键盘操作摊成一张清单。
- **上下文开关**：「附带当前章节」开启时，当前章自动并入 `ref_chapter_ulid_list`（`/attach` 可直接切换）。
- **流式渲染**：`thinking` 事件累加思考过程（可折叠），`chunk` 累加正文，`done` 用服务端全量覆盖并补召回依据，`error` 落错误文案并提供「重试」（保留原载荷重发）。
- **等待态**：每 200ms 刷新已等待时长，界面始终显示仍在工作。
- **结果处置**：助手回复可复制（`/copy`）、插入编辑器光标处、或替换整章正文（编辑器同一自动保存通道）。
- **工具不可手动点名**：`#` 触发符已移除。服务端把启用的工具声明随请求下发，模型自行决定调不调、调哪个；
  消息头用工具编码徽标标出本轮模型实际调用的工具，历史回看同样保留。
- **历史不压缩**：会话历史全量按原生角色注入，不做条数截取、不做摘要替代；只有单条正文超 4000 字时保留首尾并标注省略字数。
  因此界面上没有「历史条数」选择器，也没有 `/compact` 动作——压缩率刻意做低，为的是不丢作者与模型之间的上下文。
- **体检联动**：写作台「体检」（或 `/check`）打开 `ChapterCheckPanel`，跑完可点「让 AI 修」，把问题清单写入 AI 输入框并预选 `/deai` 与当前章节引用。

## 4. 路由与权限

### 4.1 动态路由：后端菜单即路由

页面组件由后端菜单动态注册，不静态声明在路由表里。`src/router/index.ts` 只保留登录、404 与业务外壳（`Layout` + `redirect` 子路由）；
业务页面全部由 `src/utils/routerHelper.ts` 从 `/menu/nav` 生成：

```
菜单节点 { menu_code, route_path, component_path, icon_code, perm_code, scope_code, child_list }
   ↓ buildRoutes / toRouteRecord
vue-router 记录 { path, name: PascalCase(menu_code), meta: { title, icon, permCode, projectScope }, component: resolveView(component_path) }
   ↓ router.addRoute('Root', …)
侧边栏 / TagsView / 面包屑全部读 permissionStore.routers
```

- 组件解析：`import.meta.glob('../views/**/*.{vue,tsx}')` 构建期收集，`component_path`（如 `views/Workspace/index`）按字符串取懒加载函数；
  找不到组件时路由仍注册但页面显示 404，管理端改错路径不会让整个前端白屏。
- 路径拼接：`pathResolve()` 会合并重复斜杠并去掉**结尾斜杠**。路由表是 `strict: true`，`/workspace/PRJ_x/` 与 `/workspace/PRJ_x` 不匹配同一个记录，尾斜杠会让任何菜单点击都落到 Fallback（回归用例：`src/appChain.test.ts`）。
- 分组节点（`menu_type_code=group`）只生成 children 与 `redirect`，不渲染自身页面。
- 新增页面：写 `.vue` → 在「菜单管理」登记 `component_path` → 刷新即生效，**不需要前端发版**。
- 顶栏入口（如「个人中心」）也必须登记菜单行并置 `visible_flag=false`：菜单即路由，未登记就没有路由，点击只会 404（回归用例：`backend/internal/service/access_control_chain_test.go`）。

### 4.2 唯一全局守卫

`src/permission.ts`：

1. 未登录 → `/login?redirect=…`（`/login` 在白名单）。
2. 已登录访问 `/login` → 回首页。
3. `ensureDynamicRoutes()`：首次拉 `/menu/nav`，生成并注册路由；注册成功后重新导航一次（否则首帧会落到 Fallback）。
4. 项目作用域路由路径仍带 `:project_ulid` 占位时，替换为当前项目（或首个项目）；已含具体 ULID 时原样放行，避免自我重定向死循环。
5. `meta.permCode` 存在且未命中用户权限码 → 跳到第一个有权限的页面。
6. 命中 `Fallback` → `/404`。

导航、路由与页面门禁三者同源：`perm_code` 只写在菜单表里，改权限不需要同时改前后端两处常量。

### 4.3 项目上下文

项目作用域菜单的路由形如 `/workspace/:project_ulid`。`Layout.vue` 用 `substituteProject()` 把菜单树里的占位符替换成
`projectStore.currentProjectUlid` 后再交给 `Menu`，因此菜单 index 与当前 URL 能对上；`watch(route.params.project_ulid)`
调 `projectStore.syncFromRoute()` 把 URL 上的项目同步为当前项目。顶栏项目切换器改选项目时只替换 URL 中的 ULID，停留在同一功能页。

项目已被删除时 `syncFromRoute()` 返回 false，`Layout` 把 URL 上的旧 ULID 替换为 `projectOptions[0]` 并 `router.replace`，
避免分享出去的旧链接整页报「项目不存在」；`loadProjectOptions()` 同样会在当前项目失效时回退，不再把无效 ULID 持久化进会话。

一级菜单高亮按 `route.matched` 的路径集合判定，不用字符串前缀比较：项目作用域路由的登记路径带 `:project_ulid` 占位，
与浏览器里的真实路径永远不相等，前缀比较会让「创作」分组在写作台页面失去高亮、混合/双列布局的二级菜单整列为空。
控制台不报错，只是界面静默错位，属于最难排查的一类缺陷。

### 4.4 后端驱动导航与四种布局

`components/Menu/index.vue` 用 Element Plus `ElMenu` / `ElSubMenu` / `ElMenuItem`：折叠、二级展开、弹层与键盘可达性都沿用组件库行为；`mode="horizontal"` 用于顶栏，`mode="vertical"` 用于侧栏/二级栏。
`meta.icon` 存 `mdi:*` 名称，由 `layout/menuIcons.ts` 把后端短编码（`book`、`tree`…）映射成图标表键。

`layout/Layout.vue` 支持四种布局（`useAppStore().layout`，顶栏「切换布局」即时生效并持久化）：

| 布局 | 结构 | 说明 |
| --- | --- | --- |
| `sidebar` | 顶栏 + 左侧完整菜单 | 默认，层级全部在侧栏展开 |
| `top` | 顶栏横向主菜单（分组下拉）+ 内容 | 适合宽屏，纵向空间全给内容 |
| `mixed` | 顶栏横向一级 + 左侧二级 | 一级切分组、左侧只显示该分组页面 |
| `dual` | 左侧图标栏 + 二级菜单栏 | 一级只显示图标，二级常驻 |

`dual` 与 `mixed` 的一级点击只切换二级菜单（`PrimaryNav` 的 `select` 事件），不跳转；`dual` 默认跟随当前路由的分组。
当前分组由 `route.matched` 的路径集合确定，因此项目作用域页面也能正确高亮。分组没有下级页面时（如「工作台」「系统设置」）
二级栏整列不渲染，避免留下一条空白列。

窄屏（≤767px）强制回落 `sidebar` 并以抽屉形式展开：`App.vue` 用 `useMediaQuery('(max-width: 767px)')` 同步 `appStore.mobile`，
首次进入与每次路由变化时把 `appStore.collapse` 置为 true，点菜单跳转后抽屉自动收起；遮罩点击同样收起。
`appStore.mobile` 未接线时布局永远按桌面渲染，抽屉样式与遮罩全部失效——这是移动端「点了没反应」的典型成因。

## 5. 页面实现

| 页面 | 关键实现 |
| --- | --- |
| 仪表盘 | 统计卡（项目数/总字数/今日新增/AI 产出）+ 近 30 天趋势（ECharts）+ **待审核任务**区块（`GET /workflow/run/pending`，跨项目最多 10 条，点「去审核」带 `?run=` 直达工作流审核抽屉）+ 项目卡片网格（进入写作台/大纲/素材、编辑、删除）+ 分页 + **AI 开书向导**（`views/Dashboard/components/BootstrapDialog.vue`：创意 → 方案预览与逐字段修改 → 一次性落库并进入写作台） |
| 写作台 | 三栏：目录树（卷/章增删改、搜索、折叠）/ CodeMirror 正文编辑器（2s 防抖自动保存、字数实时、梗概折叠）/ AI 面板（模型与会话切换、`/` 提示词、`@` 引用、流式、插入/替换）；顶栏「体检」打开 `ChapterCheckPanel`（量化门禁结果 + 问题清单 + 一键交给 AI 修），另有「AI 复审」（带体检问题清单请编辑复审本章）与「本章开跑」（跳 `/workflow/{project}?chapter={chapter}` 预选该章） |
| 自动化工作流 | 顶部 **就绪度面板**（`WorkflowReadinessPanel.vue`：分数 + 九项未就绪清单 + 「去补齐」）+ 四张状态卡（执行中/待审核/已完成/失败）+ 运行卡片网格（进度条、当前章、错误摘要、暂停/继续/重试）+ **新建任务三步向导**（`WorkflowCreateDialog.vue`：选流程 → 查素材（内嵌就绪度）→ 定约束（`WorkflowConstraintStep.vue`：字数/门禁/审核开关/章节范围））+ **运行详情抽屉**（`WorkflowRunDrawer.vue`：待审核时由 `WorkflowReviewPanel.vue` 直接展示候选正文与通过/退回，下方 `WorkflowStepTimeline.vue` 按章分组的时间线）。支持 `?run=`（直达审核抽屉）与 `?chapter=`（预选该章开跑）两种深链。有运行在跑时每 5 秒自动刷新，无活跃运行即停 |
| 创作规划 | 大纲树 + 场景卡（左侧节点、右侧场景列表与编辑器） |
| 连续性看板 | 三个页签：时间事实（主体+谓词+客体+来源章节，复核确认/推翻）、伏笔台账（计划→埋设→呼应→回收）、章节摘要（可由事实一键起草）；顶部统计待确认事实与未回收伏笔。事实与伏笔的表单在 `views/Continuity/components/EntityDialogs.vue` |
| 素材库 | 单一入口，胶囊分段切换四个子页（`?tab=` 深链直达）：角色（角色表 + X6 关系图谱）、设定（卡片列表 + 搜索 + 抽屉）、笔记（左列表 + 右双栏 Markdown 编辑预览）、文档（统计卡 + 上传/重索引/删除 + 检索 + 切片 + 原文预览）。四个子页首次点开才挂载并保留状态 |
| 角色 / 设定 / 笔记 / 文档（独立入口） | 入口已并入素材库，菜单行 `visible_flag=false`：不进侧边栏，路由仍注册，直接访问旧链接与深链继续可用 |
| 模型供应商 | 能力探测横幅 + 供应商表（协议、密钥掩码、连通性测试）+ 模型目录表（默认、授权角色/用户）+ 授权弹窗（按角色与按用户两个页签）+ 用量面板（ECharts 双轴） |
| 工具管理 | 内置/自建标记 + 启停开关 + 抽屉编辑（说明、参数声明）+ 试运行抽屉（结果文本 + 指标） |
| 提示词库 | 按流程域分组（身份在前、指令在后）+ 种类/作用域过滤器 + 内置/已改/被覆盖标记 + 抽屉编辑（种类、作用域、正文、启停）+ 只读预览 |
| 管理端 | 用户（关键字 + 状态 + 角色筛选、重置筛选、账号点开详情抽屉、编辑抽屉（新建含初始密码强度提示）、重置密码、启用/停用开关（停用二次确认并说明立即无法登录）、删除二次确认；操作列行内 loading，分页只在超过一页时出现）、角色（内置标记、权限数（`*` 记「全部」）、用户数、编辑抽屉（权限按目录分组、组头全选/半选、权限码搜索、已选统计、内置角色禁改编码、`admin` 锁定为通配）、删除内置角色按钮禁用带 tooltip，仍有用户时透出后端原文）、菜单（树形缩进 + 展开折叠 + 全部展开/折叠、可见/启用开关即时保存失败回滚、有下级时删除禁用带 tooltip、编辑抽屉上级树选择排除自身与后代、分组禁用路由/组件、权限码重复登记就地提示）、权限目录（按模块分组、搜索命中数统计、一键复制权限码、展示归属菜单与引用角色）、审计（留存提示条 + 关键字/动作下拉/级别/span 类型/日期筛选 + 详情抽屉（请求体与响应体并列）+ 链路时间线抽屉 + 立即清理，支持 `?trace_id=` 深链自动开时间线）、登录日志、任务中心（统计与重试）、用量分析、运行状态（依赖健康） |
| 系统设置 | 分组卡片（知识库检索 / 写作目标 / 审计留存 / 其他）+ 按 `setting_value_type` 渲染控件（int 数字输入带区间与默认值、bool 开关、其余文本框）+ 顶部「有 N 项未保存」提示条 + 保存全部/放弃修改 + 逐项失败定位（失败项标红并保留草稿）+ `onBeforeRouteLeave` 拦截未保存改动 |
| 个人中心 | 账号信息卡（只读登录名、状态、角色标签云、注册/更新时间、用户标识）+ 资料编辑（邮箱/头像地址/备注）+ 改密（当前密码 + 强度条 + 二次确认，成功后清会话跳登录页）+ 权限只读标签云（`*` 记为全部权限） |
| 通知中心 | 全部/未读切换 + 全部已读 + 单条已读 + 删除二次确认 + 标题旁未读数徽标 + 类型图标/时间/正文摘要，点击摘要展开全文；空态按当前筛选给出对应文案，操作后同步刷新顶栏铃铛 |

## 6. 编辑器与可视化分工

| 场景 | 选型 | 理由 |
| --- | --- | --- |
| 章节正文 | CodeMirror 6（markdown） | 体积小、可控、行号与历史栈够用 |
| 笔记 | 原生 textarea + `marked` 预览（双栏） | 两种模式（HTML / Markdown）共用同一自动保存通道，不需要富文本工具栏 |
| 关系图谱 | AntV X6（动态加载） | 节点拖拽与边标签开箱可用；卸载时 `dispose` 防泄漏 |
| 趋势与用量 | ECharts（按需注册） | 折线/柱状足以表达字数与调用量 |
| 文档预览 | `docx-preview` / `vue-pdf-embed`（动态加载） | 只在预览 docx/pdf 时下载 |

## 7. 国际化

界面壳文案在 `src/locales/zh-CN.ts`（`common` / `error` / `layout` / `login` / `router` 五组），业务文案（菜单名、提示词名、提示词内容）来自数据库。当前只交付简体中文：`config/locale.ts` 的注册表只登记 zh-CN，新增语言需补齐键位后再开放切换入口。

## 8. 构建与发布

| 场景 | 命令 | 产物 |
| --- | --- | --- |
| 开发 | `pnpm dev`（代理到本机 8080） | — |
| 类型检查 | `pnpm ts:check` | — |
| 单元测试 | `pnpm test` | — |
| 生产构建 | `pnpm build` | `dist/` |
| 容器镜像 | `frontend/Dockerfile`（node22 + pnpm → nginx） | 仅静态资源 + nginx 模板 |

`frontend/Dockerfile` 先复制 `package.json` / `pnpm-lock.yaml` / `pnpm-workspace.yaml` / `packages` 再 `pnpm install --frozen-lockfile`，最后拷源码构建，最大化层缓存命中。nginx 模板把 `/api/` 反代到后端并对 SSE 关闭缓冲（`proxy_buffering off`、`proxy_read_timeout 3600s`）。
