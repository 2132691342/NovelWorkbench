# 前端

`frontend/` 是 pnpm workspace 单仓：根应用 + 4 个内部包。业务页面全部留在 `src/views/`，内部包只承载与业务无关的通用能力；页面由后端菜单动态注册，新增页面不需要前端发版。

## 1. 工程结构与构建

### 1.1 目录职责

| 路径 | 职责 |
| --- | --- |
| `src/main.ts` | 入口，装配顺序固定：`setupStore` → `setupPermission` → `setupI18n` → `setupGlobCom` → `app.use(ElementPlus)` → `setupRouter` → `app.mount('#app')` |
| `src/App.vue` | 根组件：`ConfigGlobal` 包裹 `RouterView`；`useMediaQuery('(max-width: 767px)')` 同步 `appStore.mobile`，窄屏自动置 `collapse=true` |
| `src/api/` | 23 个顶层文件（21 个业务模块 + `http.ts`（`get`/`post` 薄封装）与 `contracts.ts`（后端 VO 类型））+ `login/` 目录（2 个文件） |
| `src/request/index.ts` | 请求实例：令牌注入、包络解包、401 会话过期、幂等键、在途合并 |
| `src/permission.ts` | 唯一全局守卫：登录态、动态路由注册、项目作用域补全、页面权限码 |
| `src/router/index.ts` | 常量路由：`/login`、`/`（`Layout` + `redirect` 子路由）、`/404`、`/:pathMatch(.*)*`（`Fallback`） |
| `src/utils/routerHelper.ts` | 导航树 → 路由记录；`pathResolve`、`routeNameOf`、`resolveView`、`substituteProject` |
| `src/store/modules/` | `user`、`permission`、`project`、`app`、`locale`、`tagsView`、`notification` 七个 store |
| `src/layout/Layout.vue` | 四种布局外壳；`components/` 下 `ToolHeader`（布局切换/折叠/面包屑/项目切换/通知/主题/用户）、`PrimaryNav`、`ProjectSwitch`、`NotificationBell`、`AppView`（`router-view` + `keep-alive`） |
| `src/layout/menuIcons.ts` | 后端 `icon_code` → 图标键，32 条映射，未登记回落 `mdi:file-document-outline` |
| `src/components/` | 15 个通用件：`Menu`、`ContentWrap`、`CountTo`、`Footer`、`LocaleDropdown`、`Logo`、`Breadcrumb`、`TagsView`、`ContextMenu`、`Collapse`、`Echart`、`ConfigGlobal`、`UserInfo`、`Backtop`、`Error` |
| `src/composables/` | `usePageQuery`（分页状态）、`useRowAction`（行级动作锁）、`useSSE`（流式请求） |
| `src/hooks/` | `useTheme`（按主题注册表写根节点 class 与 CSS 变量）、`useTitle`、`useLocale` |
| `src/theme/themes.ts` | 12 套内置主题注册表（浅色 7 + 深色 5）与 `applyTheme` 令牌注入 |
| `src/views/Workspace/editorSettings.ts` | 编辑器排版设置（字体/字号/行高/段间距/缩进/minimap/对白高亮/实体高亮样式），`localStorage` 持久化 |
| `src/views/Workspace/entityHighlight.ts` | CodeMirror 实体高亮 `StateField` 与对白高亮 `ViewPlugin` |
| `src/plugins/` | `echarts`（按需注册）、`vueI18n` |
| `src/icons.ts` | 80 条 `mdi:*` 图标登记表，供全局 `Icon` 按名渲染 |
| `src/locales/zh-CN.ts` | 界面壳文案五组：`common` / `error` / `layout` / `login` / `router` |
| `packages/components` | `Icon`（含 `registerIcons` 注册表）、`ThemeSwitch`、`LocaleDropdown` |
| `packages/hooks` | `useForm` 表单状态机与 `required` 校验器 |
| `packages/request` | `createRequest`：axios 实例工厂，含 `beforeRequest` / `transformResponse` 钩子与 `isCancel` |
| `packages/styles` | `var.css`（品牌五色 + Element Plus 桥接 + 语义令牌 + 明暗两套）、`button.css`（按钮五态）、`index.less`（重置 + 骨架类 + 暗色变量） |

### 1.2 样式加载顺序

`src/main.ts` 先引 `element-plus/dist/index.css` 与 `virtual:uno.css`，再引 `@novelworkbench/styles`（其 `index.less` 顶部 `@import './var.css'`、`'./button.css'`、`'element-plus/theme-chalk/dark/css-vars.css'`）。后加载者覆盖先加载者，因此品牌令牌能压过组件库默认值，暗色变量又在令牌之后落地。

### 1.3 构建配置

| 项 | 值 | 来源 |
| --- | --- | --- |
| 包管理 | pnpm 10 workspace（`packages/*`） | `pnpm-workspace.yaml` |
| catalog 版本 | `vue` 3.5.41、`element-plus` 2.14.4、`typescript`（`npm:@typescript/typescript6`）、`rimraf` | `pnpm-workspace.yaml` |
| 别名 | `@/` → `<root>/src/` | `vite.config.ts` |
| 插件 | `@vitejs/plugin-vue`、`-vue-jsx`、`UnoCSS`、`@intlify/unplugin-vue-i18n`（`include: src/locales/**`） | `vite.config.ts` |
| 构建目标 | `target: 'es2015'`、`cssTarget: ['chrome31']` | `vite.config.ts` |
| 分包 | `vendor-vue`、`vendor-element`、`vendor-editor`、`vendor-canvas`、`vendor-doc` | `vite.config.ts` 的 `rolldownOptions.output.codeSplitting.groups` |
| 产物目录 | `env.VITE_OUT_DIR \|\| 'dist'` | `.env.pro` 设 `dist` |
| dev 端口 / 代理 | 4000；`/api` → `process.env.NW_DEV_PROXY_TARGET`（默认 `http://127.0.0.1:8080`） | `vite.config.ts` |
| 脚本 | `dev`（`--mode base`）、`build`（`vue-tsc --noEmit --skipLibCheck && vite build --mode pro`）、`ts:check`、`lint`（`oxlint src`）、`test`（`vitest run`） | `package.json` |
| 环境变量 | `VITE_APP_TITLE`、`VITE_BASE_PATH`、`VITE_API_BASE_PATH=/api/v1`、`VITE_SOURCEMAP`、`VITE_OUT_DIR`、`VITE_USE_CSS_SPLIT` | `.env.base` / `.env.pro` / `.env.dev` |

分包目标是首屏只加载 `index` + `vendor-vue` + `vendor-element`：CodeMirror、ECharts/X6、docx/pdf/marked 各自独立，进入对应页面才下载。代价是首次进入编辑器/图表页有额外一次请求，换来首屏与写作台正文区更快。

### 1.4 组件注册约定

- Element Plus 全量注册（`app.use(ElementPlus)`）：业务页直接写 `<ElButton>`、`<ElTable>`，不维护逐页 import 清单，也不会因漏注册白屏。代价是包体包含未用组件，由 `vendor-element` 单独成块与 gzip 抵消。
- 图标按需注册：`src/icons.ts` 登记实际用到的 80 个 `mdi:*`，`setupGlobCom` 调 `registerIcons(icons)` 并全局注册 `Icon`；新增图标在此追加一行 import + 一条映射。
- 菜单图标语义化：后端只存 `book`/`tree` 这类短编码，前端在 `menuIcons.ts` 决定图形，改图标不需要改数据库。

## 2. 设计系统

### 2.1 品牌五色

唯一色源，页面内禁止硬编码替代色值（`packages/styles/src/var.css`）：

| 变量 | 值 | 角色 |
| --- | --- | --- |
| `--saas_dashboard-color-1` | `#6366f1` | 主色：按钮描边、激活态、图表主序列 |
| `--saas_dashboard-color-2` | `#818cf8` | 主色亮阶：悬停、暗色主色 |
| `--saas_dashboard-color-3` | `#e0e7ff` | 主色浅阶：按下底、选中底 |
| `--saas_dashboard-color-4` | `#f8fafc` | 页面底色 |
| `--saas_dashboard-color-5` | `#1e293b` | 正文字色 |

### 2.2 语义令牌

业务样式只引用语义令牌，令牌再指回品牌色，换肤改一处：

| 组 | 令牌 |
| --- | --- |
| 主色 | `--nw-primary`、`--nw-primary-hover`、`--nw-primary-soft`（`#eef0fe`）、`--nw-primary-light` |
| 文本 | `--nw-ink`、`--nw-text-secondary`、`--nw-text-muted` |
| 表面 | `--nw-surface`、`--nw-surface-subtle`、`--el-fill-color-light` |
| 描边 | `--nw-border`、`--nw-border-soft` |
| 状态 | `--nw-success`（`#10b981`）、`--nw-warning`（`#f59e0b`）、`--nw-danger`（`#ef4444`）、`--nw-info`（`#3b82f6`） |
| 阴影 | `--nw-shadow-card`、`--nw-shadow-raised` |
| 圆角 | `--nw-radius-sm`(4) / `base`(6) / `md`(8) / `lg`(10) / `xl`(12) |

圆角只有五档：控件 6、输入与按钮 8、卡片 10、弹层 12，不做大圆角。线条统一 1px，靠 `--nw-border` 与 `--nw-border-soft` 区分主次，避免同屏出现两套灰度。

### 2.3 Element Plus 桥接与暗色

`html:root` 把 Element Plus 的主色阶（`--el-color-primary` 及 `light-3/5/7/8/9`、`dark-2`）、背景、填充、描边、文本变量整体指向品牌色；`html:root.dark` 提供整组暗色值（主色切到 `--saas_dashboard-color-2`）。主题由 `useTheme()` 监听 `appStore.isDark` 与 `appStore.themeCode`：`theme/themes.ts` 注册 12 套主题（靛蓝/海蓝/翡翠/琥珀/玫瑰/紫罗兰/石板 + 午夜蓝/黑曜石/墨绿夜/绯红夜/琥珀夜），`applyTheme` 把主色/表面/文字等令牌写到根节点内联变量；默认主题（靛蓝 + 浅色）清空覆盖回到基线令牌。`appStore` 持久化 `isDark` 与 `themeCode`，刷新后不闪回；顶栏调色板按钮切换主题。`ConfigGlobal` 的 `ElConfigProvider` 负责组件语言包与断点，`App.vue` 与 `ConfigGlobal` 都监听 767px 断点，两处必须一致，否则抽屉样式与遮罩会失效。

### 2.4 按钮五态

`packages/styles/src/button.css` 同时覆盖 `.el-button` 与业务自定义 `.nw-button`。默认态是「透明底 + 1px 描边 + 主色字」的镂空形态，只有悬停与按下才填底色，一屏几十个按钮不会糊成色块。

| 状态 | 表现 | 实现 |
| --- | --- | --- |
| DEFAULT | 透明底、描边、主色字；`border-radius: var(--nw-radius-md)`（8px）；过渡 `transform 0.18s cubic-bezier(0.34, 1.4, 0.64, 1)` + 颜色 0.18s | `--nw-btn-bg/text/border` 变量组，`el-button--primary/danger/success/warning` 各自改这三项 |
| HOVER | `scale(1.05)` + 淡底 `--nw-primary-soft` + 描边提亮 + `box-shadow: 0 8px 20px rgb(99 102 241 / 22%)` + `z-index: 2` | `transform: scale(var(--nw-btn-hover-scale, 1.05))`；danger 换红色系阴影与 `#fef2f2` 底 |
| PRESSED | `scale(0.95)` + 底 `--nw-primary-light` + 投影收敛到 `0 1px 2px` + 过渡压到 `0.08s` | `:active` |
| DISABLED | `opacity: 0.45`、`cursor: not-allowed`、`transform: scale(1)`、无阴影 | `.is-disabled` / `.nw-button--disabled` |
| LOADING | `opacity: 0.85`、`cursor: progress`，`::after` 渐变扫光 `nw-btn-shimmer 1.1s linear infinite`，保持底色不闪烁 | `.is-loading::after` |

图标按钮与小尺寸按钮用 `--nw-btn-hover-scale: 1.08` / `--nw-btn-pressed-scale: 0.92`，小元素需要更大相对位移才可感知。`is-link` / `is-text` 悬停只填淡底、不缩放不加阴影。`@media (prefers-reduced-motion: reduce)` 下所有按钮 `transform: none`、扫光 `animation: none`，`.nw-page` 入场动画同样关闭。

### 2.5 页面骨架类

业务页统一用全局类，避免每页各写一套间距：

| 类 | 作用 |
| --- | --- |
| `.nw-page` | 纵向 flex、`gap: 16px`、`nw-page-enter 0.24s ease` 入场（位移 6px + 淡入） |
| `.nw-toolbar` | 横向 flex、可换行、`gap: 10px` |
| `.nw-grid` | `grid-template-columns: repeat(auto-fill, minmax(240px, 1fr))` |
| `.nw-hint` | 12px 次要色说明文字 |
| `.nw-badge` | 胶囊标签（`border-radius: 999px`、11px 字重 600），含 `--success`/`--warning`/`--danger`/`--neutral` 四色与对应暗色变体 |

### 2.6 滚动容器与回到顶部

`components/Backtop` 绑定 `.v-layout-content-scrollbar > .el-scrollbar__wrap`（`Layout.vue` 中内容区 `ElScrollbar` 的类名），`visibility-height=240`。`ElBacktop` 的 `target` 找不到元素时会在 `onMounted` 抛 `target does not exist`，而它与页面组件在同一调度队列 flush：抛错会中断该次渲染，表现为「接口 200、页面空白」，控制台只有一条 Element 的 `throwError`。改外壳类名必须同步这里。

## 3. 状态与数据流

### 3.1 七个 Store

| Store | id | 职责 | 持久化 |
| --- | --- | --- | --- |
| `user` | `user` | 令牌、`userInfo`、`menuTree`、`permCodes`；`login` / `logout` / `fetchProfile` / `loadNav` / `clearSession`；getter `hasPerm`（`*` 通配） | `token` → `nw-session-v2` |
| `permission` | `permission` | `routers`（常量 + 动态）、`addRouters`、`isAddRouters`；`generateRoutes` / `setIsAddRouters` / `reset` | 否 |
| `project` | `project` | `currentProjectUlid`、`currentProject`、`projectOptions`；`selectProject` / `syncFromRoute` / `loadProjectOptions` | `currentProjectUlid` → `nw-project-v1` |
| `app` | `app` | `collapse`、`pageLoading`、`layout`（`sidebar`/`top`/`mixed`/`dual`）、`isDark`、`mobile` | `collapse`/`layout`/`isDark` → `nw-app-v1` |
| `locale` | `locales` | `lang`，getter `currentLocale` 返回 `{ lang, elementLocale }` | `lang` → `nw-locale-v1` |
| `tagsView` | `tagsView` | `visitedViews`、`cachedViews`（keep-alive 名单） | 否 |
| `notification` | `notification` | `unreadCount`、`latestTitle`；`refreshUnreadCount` / `refreshLatest`（失败静默） | 否 |

导航树与权限码放在 `user` 而不是单独的 `menu` store：两者只在登录态存在，拆开会让登出清理顺序耦合。`clearSession` 一次性清令牌、用户、权限、`permissionStore.reset()`、`tagsViewStore.removeAllViews(false)`、`resetRouter()`。

令牌存储两级：`writeToken(token, remember)` 时 `remember=true` 写 `localStorage`，否则写 `sessionStorage`；`readToken()` 会话级优先。SSE 与普通请求共用同一来源。

### 3.2 请求层

`src/request/index.ts` 用 `createRequest` 构造实例，`baseURL` 取 `API_BASE_PATH = '/api/v1'`，`timeout` 取 `REQUEST_TIMEOUT = 120000`：

1. `beforeRequest`：`FormData` 时不写 `Content-Type`（交给浏览器生成带 boundary 的 multipart），否则写 `application/json`；有令牌则加 `Authorization: Bearer <token>`。
2. `transformResponse`：`responseType === 'blob'` 直接返回；包络 `resp_code === 'SUCCESS'` 时返回 `data`，否则抛 `ApiError(resp_code, resp_message, trace_id, http_status)`；非包络（网关 HTML / 空体）归一为 `ERR_INTERNAL`。
3. `send()`：POST 且路径末段命中 `WRITE_ACTION_FLAGS` 时，按 `url + \0 + JSON(body)` 生成签名，在途相同签名复用同一 Promise（`FormData` 不参与合并，避免两次上传被压成一次）；合并路径附带 `Idempotency-Key`（`newActionId()` 生成 26 位 ULID），调用方已传时尊重调用方（重试要复用同一个键）。
4. 错误：`ERR_UNAUTHORIZED` 且非 `/auth/login` → `handleSessionExpired()`（只清一次，避免登出接口 401 递归）+ 跳登录；其余按 `silent` 决定是否 `ElMessage.error`。

`WRITE_ACTION_FLAGS` 共 18 项：`create`、`save`、`update`、`delete`、`restore`、`upload`、`reindex`、`review`、`invoke`、`set_default`、`grant`、`test`、`read`、`read_all`、`apply`、`retry`、`change`、`reset_password`。它必须与后端 `pkg/idempotency.go` 的 `idempotentActionVerbs` 保持同一份末段清单，任一侧新增写接口都要同步。

`src/api/http.ts` 是业务模块唯一依赖的薄封装：`get<T>` / `post<T>` 返回解包数据，`NWRequestConfig` 支持 `silent_error`、`params`、`responseType`、`timeout`、`onUploadProgress`（归一为 0–100 百分比），并导出 `isApiNotReadyError`。

### 3.3 等待中的行内动作

`composables/useRowAction.ts`：`pendingKey` 单一字符串，`run(rowKey, action)` 在已有键时直接返回，`isPending(rowKey)` 把加载态精确落到被点那一行，`busyFlag` 让其余行按钮同时置灰，避免连点重复请求。弹窗内提交仍由各自 `saving` 驱动 `:loading`。

### 3.4 SSE 消费

`composables/useSSE.ts` 用 `fetch` + `ReadableStream`（axios 不支持流式响应），`parseSseBuffer` 是纯函数：只消费以 `\n` 结尾的完整行，`data:` 前缀后 `JSON.parse`，非法 JSON 跳过，`: ping` 注释行忽略，末尾半行留在 `restText`。流结束时对 `restText + '\n'` 再解析一次，兜住最后一行没有换行的情况。`useSSE()` 暴露 `streamingFlag`、`startStream`（重复调用先中止上一条）、`stopStream`（`AbortController.abort`，`AbortError` 静默结束）。URL 固定拼 `/api/v1` 前缀，令牌从 `readToken()` 取。

`views/Workspace/chatStream.ts` 的 `applyStreamEvent` 是事件归并的纯函数：

| 事件 | 处理 |
| --- | --- |
| `thinking` | `reasoning_text += content_text` |
| `chunk` | `content_text += content_text` |
| `done` | 用服务端全量覆盖 `content_text`；`reasoning_text` 为空时保留本地累加值；`reference_list` 覆盖；`tool_code_list` 非空时覆盖（服务端是权威值，关键词自动触发的工具不在本地载荷里） |
| `error` | 写入 `error_message`，缺文案时用界面兜底文案 |
| 其他 | 返回 `false`，不改写消息 |

## 4. 路由与权限

### 4.1 后端菜单即路由

`src/router/index.ts` 只有常量路由；业务页面全部由 `permission.ts` 的 `ensureDynamicRoutes()` 从 `GET /menu/nav` 生成：

```
导航节点 { menu_code, menu_name, menu_type_code, scope_code, route_path, component_path, icon_code, perm_code, visible_flag, child_list }
  → buildRoutes / toRouteRecord
路由记录 { path, name: routeNameOf(menu_code), meta: { title, icon, permCode, projectScope, hidden }, component: resolveView(component_path) }
  → router.addRoute('Root', routeRecord)
侧边栏 / TagsView / 面包屑全部读 permissionStore.routers
```

- `routeNameOf` 把 `menu_code` 按 `/[_\-\s]+/` 切分转 PascalCase（`admin_login_log` → `AdminLoginLog`），菜单编码唯一保证路由名不重复。
- `resolveView` 用构建期 `import.meta.glob('../views/**/*.{vue,tsx}')` 取懒加载函数；找不到时路由仍注册但不带组件，页面显示 404，管理端填错路径不会整站白屏。
- `pathResolve(parentPath, path)`：外部链接（`http:`/`https:`/`mailto:`/`tel:`）与绝对路径原样返回；否则合并后 `replace(/\/+/g, '/')` 并去掉结尾斜杠。路由是 `strict: true`，`/workspace/PRJ_x/` 与 `/workspace/PRJ_x` 不是同一条记录，尾斜杠会让点击全部落到 `Fallback`。
- 分组节点（`menu_type_code=group`）路径取 `pathResolve(parent, '/' + menu_code)`，只生成 children 与 `redirect`（首个 child），无可见 child 时 `meta.hidden = true` 不渲染。
- 页面节点 `meta.hidden = visible_flag === false`：隐藏页不进侧边栏但路由照常注册，深链仍可用（`profile`、`character`、`lore`、`knowledge`、`notes` 都是这种）。
- 新增页面：写 `.vue` → 在「菜单管理」登记 `component_path` → 刷新即生效，不需要前端发版。代价是页面文件缺失时只有运行期 404，由 `TestAccessControlChain` 的「菜单种子组件路径必须存在」兜住。

### 4.2 唯一全局守卫

`src/permission.ts` 的 `router.beforeEach`：

1. 未登录：`NO_REDIRECT_WHITE_LIST`（`/login`）放行，其余跳 `/login?redirect=<fullPath>`。
2. 已登录访问 `/login` → `{ path: '/' }`。
3. `ensureDynamicRoutes()`：`isAddRouters` 为真直接返回 false；否则拉 `/menu/nav`、生成并注册路由、置标记。注册成功后守卫返回 `{ path: to.fullPath, replace: true }` 重新导航一次——首帧若不重导航会落到 `Fallback`。
4. `userInfo === undefined` 时 `fetchProfile()`。
5. 项目作用域补全：`meta.projectScope` 且 `to.path` 仍含 `:project_ulid` 时，取 `currentProjectUlid` 或 `projectOptions[0]`，替换后 `replace` 重定向；已含具体 ULID 则原样放行，避免自我重定向死循环。
6. 页面门禁：`meta.permCode` 非空且 `!userStore.hasPerm(permCode)` → 跳到第一个有权限且有组件的页面。
7. `to.name === 'Fallback'` → `/404`。

`afterEach` 收 NProgress 并清 `appStore.pageLoading`。导航、路由、页面门禁三者同源：`perm_code` 只写在菜单表里，改权限不需要同时改前后端常量。

### 4.3 项目上下文

项目作用域菜单的 `route_path` 形如 `/workspace/:project_ulid`。`Layout.vue` 用 `substituteProject(visibleRoutes, currentProjectUlid)` 把菜单树的占位符替换成当前项目后再交给 `Menu`，菜单 index 才能与 URL 相等；`watch(route.params.project_ulid)` 调 `projectStore.syncFromRoute()` 把 URL 同步为当前项目。

项目已被删除时 `syncFromRoute()` 返回 false，`Layout` 把 URL 上的旧 ULID 替换为 `projectStore.currentProjectUlid` 并 `router.replace`，避免分享出去的旧链接整页报错；`loadProjectOptions()` 在当前项目失效时回退到首个可用项目，不把无效 ULID 持久化进 `nw-project-v1`。

一级菜单高亮按 `route.matched` 的路径集合判定（`matchedPathList.includes(route.path)`），不用字符串前缀比较：项目作用域路由的登记路径带 `:project_ulid` 占位，与浏览器真实路径永远不相等，前缀比较会让「创作」分组在写作台页面失去高亮、混合/双列布局的二级菜单整列为空。

### 4.4 四种布局

`Layout.vue` 支持 `appStore.layout` 四值，顶栏「切换布局」即时生效并持久化：

| 布局 | 结构 | 说明 |
| --- | --- | --- |
| `sidebar` | 顶栏 + 左侧完整菜单 | 默认，层级全在侧栏展开 |
| `top` | 顶栏横向 `Menu mode="horizontal"` + 内容 | 宽屏优先，纵向空间全给内容 |
| `mixed` | 顶栏 `PrimaryNav` 一级 + 左侧二级 `Menu` | 一级切分组，左侧只显示该分组页面 |
| `dual` | 左侧图标栏 `PrimaryNav mode="rail"` + 二级菜单栏 | 一级只显示图标，二级常驻 |

`mixed` / `dual` 的一级点击只切二级菜单（`PrimaryNav` 的 `select` 事件），不跳转；当前分组由 `activePrimary`（`route.matched` 命中）确定。分组无下级页面时（如「工作台」「系统设置」）二级栏整列不渲染。窄屏（`appStore.mobile`）强制回落 `sidebar` 并以抽屉展开，路由变化后自动 `collapse=true`，遮罩点击同样收起。

## 5. 页面实现

| 页面 | 文件 | 关键实现 |
| --- | --- | --- |
| 工作台 | `views/Dashboard/index.vue` + `components/{BootstrapDialog,ProjectFormDialog,TrendChart}.vue` | 统计卡 + 近 30 天趋势（`Echart`）+ 待审核任务区块（`GET /workflow/run/pending`，最多 10 条，点「去审核」带 `?run=` 直达审核抽屉）+ 项目卡网格 + 分页（`usePageQuery`，`page_size` 默认 20）+ AI 开书向导（创意 → 方案预览 → 一次性落库并进入写作台） |
| 写作台 | `views/Workspace/index.vue` 及同级 18 个文件 | 三栏：`WorkspaceTree`（卷章增删改、搜索、折叠）/ `ChapterEditor`（CodeMirror，`SAVE_DEBOUNCE_MS = 2000` 自动保存、实时字数、梗概折叠；「排版」抽屉调字体/字号/行高/段间距/缩进/minimap/对白高亮/实体高亮样式；正文变化 4 秒防抖调 `/entity/extract` 并按类型高亮实体、显示实体徽标）/ `AiPanel`（会话、`/` 提示词、`@` 引用、流式、插入/替换）。顶栏「体检」开 `ChapterCheckPanel`（评分环 + 分级问题 + 「让 AI 修」）、「AI 复审」、「本章开跑」跳 `/workflow/{project}?chapter={chapter}`、「发布导出」开 `PublishExportDrawer` |
| 拆书与创作资产 | `views/Craft/index.vue` | 两个页签：拆书运行（一键拆解、状态过滤、运行表格、暂停/继续/取消/重试、详情抽屉含章节拆解/热力图/六维汇总、4 秒轮询）与创作资产库（类型过滤、搜索、卡片、复制/应用到当前项目/编辑/删除） |
| AI 面板 | `AiPanel.vue` + `ChatComposer` / `ChatMessage` / `ComposerPopup` / `ThinkingPanel` + `chatStream.ts` / `composerCommands.ts` / `useChatRefs.ts` / `useChatSessions.ts` / `wordCount.ts` / `types.ts` | 见 5.1 |
| 自动化工作流 | `views/Workflow/index.vue` + `components/` 7 个组件 | 就绪度面板（`WorkflowReadinessPanel`：`score_value` 进度环 + 未就绪清单 + 「去补齐」`fix_route`）、四张状态卡（`running`/`waiting_review`/`finished`/`failed`）、运行卡网格（`WorkflowRunCard`，暂停/继续/重试）、三步向导（`WorkflowCreateDialog` + `WorkflowConstraintStep`）、运行详情抽屉（`WorkflowRunDrawer`，待审核时 `WorkflowReviewPanel` 展示候选正文与通过/退回，下方 `WorkflowStepTimeline` 按章分组）。有活跃运行时每 5 秒轮询，无活跃运行即停；支持 `?run=` 与 `?chapter=` 深链 |
| 创作规划 | `views/Outline/index.vue` + `components/{OutlineTree,NodeDetail,OutlineNodeDialog,SceneDialog}.vue`、`tree.ts`、`meta.ts` | 左侧大纲树（扁平化遍历做选中与存在性判定），右侧节点详情与场景卡列表/编辑 |
| 连续性看板 | `views/Continuity/index.vue` + `components/EntityDialogs.vue` | 三页签 `fact`/`hook`/`summary`：时间事实（主体+谓词+客体+来源章，复核/推翻）、伏笔台账（计划→埋设→呼应→回收）、章节摘要（可由待确认事实一键起草）；顶部统计「待确认事实」「未回收伏笔」 |
| 素材库 | `views/Material/index.vue` | 胶囊分段四个子页，`?tab=` 深链直达：角色（`views/Character`）、设定（`views/Lore`）、笔记（`views/Notes`）、文档（`views/Knowledge`）。`visitedTabSet` 保证子页首次点开才挂载并保留状态 |
| 角色 | `views/Character/index.vue` + `components/{CharacterFormDrawer,RelationFormDialog,CharacterGraphPanel}.vue` | 列表页签 + X6 关系图谱（`await import('@antv/x6')` 动态加载，卸载时 `graph.dispose()` 防泄漏） |
| 设定 | `views/Lore/index.vue` + `components/LoreDrawer.vue` | 卡片列表 + 搜索 + 抽屉编辑 |
| 笔记 | `views/Notes/index.vue` + `components/NoteEditor.vue` | 左列表 + 右双栏（`textarea` + `marked` 预览），`content_mode_code` 支持 `markdown` 与 `rich` 两种模式，共用同一自动保存通道 |
| 知识库 | `views/Knowledge/index.vue` + `components/{KnowledgeUpload,KnowledgeSearchPanel,ChunkDialog,PreviewDrawer}.vue` | 统计卡（总数/已索引/待处理）+ 状态筛选 + 上传（进度）+ 检索 + 切片查看 + 原文预览 + 重索引 |
| 模型供应商 | `views/Models/index.vue` + `components/{ProviderTable,CatalogTable,ModelFormDrawer,ProviderFormDrawer,GrantRoleDialog,UsagePanel}.vue` | 能力探测横幅（`chat_ready`）+ 供应商表（协议、密钥掩码、连通性测试）+ 模型目录表（默认、授权）+ 授权弹窗（按角色/按用户）+ 用量面板（ECharts 双轴） |
| 工具管理 | `views/Tools/index.vue` + `components/ToolEditDrawer.vue` | 内置/自建标记 + 启停开关 + 抽屉编辑（说明、参数声明）+ 试运行抽屉（默认取当前项目第一章正文，展示结果与指标） |
| 提示词库 | `views/Prompts/index.vue` + `components/{PromptEditDrawer,PromptPreviewDrawer}.vue` | 按 `domain_code` 分组（内置流程固定顺序，自建排最后），身份（`system`）在前、任务（`command`）在后；种类/作用域/仅启用过滤；开关切换回传完整提示词体整体覆盖；只读预览 |
| 管理端 | `views/Admin/*.vue`（9 个页面）+ `components/`（14 个 `.vue` + `passwordStrength.ts` + 两个 `.less`） | 见 5.2 |
| 系统设置 | `views/Settings/index.vue` | 按 `setting_value_type` 渲染控件（`int` 用 `ElInputNumber` 带区间与默认值、`bool` 用 `ElSwitch`、其余文本框）+ 「有 N 项未保存」提示条 + 保存全部/放弃 + 逐项失败定位 + `onBeforeRouteLeave` 拦截未保存改动；分组含知识库检索/写作目标/审计留存/工艺规则库 |
| 个人中心 | `views/Profile/index.vue` | 账号信息卡（登录名、状态、角色标签、注册/更新时间、用户标识）+ 资料编辑 + 改密（当前密码 + 强度条 + 二次确认，成功后清会话跳登录）+ 权限只读标签云 |
| 通知中心 | `views/Notifications/index.vue` | 全部/未读切换 + 全部已读 + 单条已读 + 删除二次确认 + 未读徽标 + 点击摘要展开全文 + 空态按筛选给文案 |

### 5.1 写作台 AI 面板

输入区两个触发符共用同一个弹层，语义按「谁执行」划分：

| 触发符 | 内容 | 执行方 | 是否耗模型 |
| --- | --- | --- | --- |
| `/` | 本地动作 8 个 + 任务提示词（按流程分组） | 前端就地执行 / 后端注入系统级消息 | 否 / 是 |
| `@` | 素材库五类（角色/设定/章节/摘要/文档）+ 历史会话 | 后端按 ULID 装配进上下文块 | 否 |

- 本地动作：`composerCommands.ts` 是唯一事实来源，`COMPOSER_ACTION_LIST` 定义 `help`、`clear`、`new`、`attach`、`copy`、`check`、`focus`、`snapshot` 共 8 个。`parseLeadingSlashToken` 按 `/^\/([a-z0-9_]{2,32})(?=\s|$)/` 匹配（编码 2–32 位小写字母数字下划线，后面必须是空白或结尾），返回 `{ actionCode, remainderText }`；`/ 正文`、`续写 /continue`、`/po!lish`、超长编码都返回 null。动作编码在客户端保留，后端 `domain.IsReservedActionCode` 同步拒绝同编码的任务提示词保存，否则同一句 `/help` 会依实现顺序走向两个分支。
- 动作分发：输入区自理 `/clear`；`/help`、`/new`、`/attach`、`/copy` 交给 `AiPanel`；`/check`、`/focus`、`/snapshot` 冒泡到写作台用当前章执行。正文以 `/动作` 开头直接回车也会执行动作并保留剩余正文，不进发送链路。
- `@` 引用：`useChatRefs.ts` 的 `REF_TAB_LIST` 七个页签——`all`（默认，跨源聚合，最多 `AT_ALL_LIMIT = 30` 条）、`character`、`lore`、`chapter`、`summary`、`doc`、`session`。`refMatchScore` 排序：名称前缀 3 > 名称包含 2 > 说明包含 1，无关键词全为 1。`← →` 切页签、`↑ ↓` 选条目、`Enter` 确认，多选后以标签挂到输入区，发送时装配为 `ref_*_ulid_list`；聚合页签下按条目自身 `ref_tab_code` 写回对应列表。触发词被删即自动收起，方向键交还正文。创作笔记（`lore_type_code=note`）连候选都不出现。
- 弹层键盘可达性：`ComposerPopup` 最高 300px，`scrollActiveIntoView` 在 `commandActiveIndex` / `refActiveIndex` 变化时把选中项滚进可视区（上下留 6px），纯键盘上下选择不会选中看不见的项。弹层只接管 `↑ ↓ ← → Enter Tab Esc`；光标前没有触发词时（点「@ 引用」钉住的弹层）方向键仍归正文光标。
- 流式渲染：`thinking` 累加思考（`ThinkingPanel` 可折叠）、`chunk` 累加正文、`done` 用服务端全量覆盖并补召回依据与工具编码、`error` 落文案并提供「重试」（保留原载荷重发）。等待态每 200ms 刷新 `waited_ms`。
- 结果处置：助手回复可复制、插入编辑器光标处（`insertTextAtCursor`）、或替换整章正文（走编辑器同一自动保存通道）。
- 历史全量：会话历史按原生角色全量注入，不做条数截取、不做摘要替代；因此界面没有「历史条数」选择器，也没有 `/compact` 动作。`@会话` 引用把整段对话导出成逐条编号归档（序号、角色、时间、工具标签、正文），条数一条不删，只有单条正文超 4000 字时才保留首尾并标注省略字数。
- 工具不可手动点名：没有 `#` 触发符。服务端把启用的工具声明随请求下发，模型自行决定调不调；消息头用 `tool_code_list` 徽标标出该轮实际调用。
- 体检联动：`ChapterCheckPanel` 跑完可点「让 AI 修」，把问题清单写入 AI 输入框并预选 `/deai` 与当前章节引用。

### 5.2 管理端

| 页面 | 文件 | 关键实现 |
| --- | --- | --- |
| 用户 | `Admin/Users.vue` + `UserFormDrawer` / `UserDetailDrawer` / `ResetPasswordDialog` | 关键字 + 状态 + 角色三筛选与重置；账号点开详情抽屉；新建含初始密码强度提示；重置密码、启停开关（停用二次确认并说明立即无法登录）、删除二次确认；操作列行内 loading（`useRowAction`），分页只在超过一页时出现 |
| 角色权限 | `Admin/Roles.vue` + `RoleFormDrawer` | 内置标记、权限数（`*` 记「全部」）、用户数；抽屉内权限按目录分组、组头全选/半选、权限码搜索、已选统计；内置角色禁改编码，`admin` 锁定为通配；删除内置角色按钮禁用带 tooltip，仍有用户时透出后端原文 |
| 菜单 | `Admin/Menus.vue` + `MenuFormDrawer` | 树形缩进 + 全部展开/折叠；可见/启用开关即时保存、失败回滚；有下级时删除禁用带 tooltip；编辑抽屉的上级树选择排除自身与后代；分组禁用路由/组件字段；权限码重复登记就地提示 |
| 权限目录 | `Admin/Permissions.vue` | 按模块分组、搜索命中数统计、一键复制权限码、展示归属菜单与引用角色 |
| 审计 | `Admin/Audit.vue` + 9 个组件（`AuditFilterBar`、`AuditRecordTable`、`AuditDetailDrawer`、`AuditTraceDrawer`、`AuditWaterfallTimeline`、`AuditBodyViewer` 等） | 留存提示条 + 关键字/动作/级别/span 类型/日期筛选 + 详情抽屉（请求体与响应体并列）+ 链路时间线（瀑布图）+ 立即清理；支持 `?trace_id=` 深链自动开时间线 |
| 登录日志 | `Admin/LoginLogs.vue` | 关键字 + 结果码 + 日期区间 |
| 任务中心 | `Admin/Jobs.vue` | 四张统计卡（排队/执行/成功/失败）+ 类型/状态/关键字筛选 + 重试（行级 loading） |
| 用量分析 | `Admin/Usage.vue` | 日期区间 + 分组表（模型、调用、失败、未返回用量） |
| 运行状态 | `Admin/Status.vue` | 构建版本、启动时间、运行时长、`go_version_text`、`dependency_list` 逐项 `up`/`degraded`/`down` 徽标与 `hint_text` |

## 6. 编辑器与可视化分工

| 场景 | 选型 | 理由 |
| --- | --- | --- |
| 章节正文 | CodeMirror 6（`@codemirror/view` + `lang-markdown` + `commands`） | 体积小、可控、行号/历史栈/行换行够用；`EditorView.updateListener` 驱动防抖保存与字数；主题与高亮分别装在 `Compartment` 里，改排版/开关高亮只重配扩展不销毁编辑器；实体高亮用 `StateField` 装饰、对白高亮用 `ViewPlugin`；minimap 是右侧纯 CSS 行宽条（非 CodeMirror 包） |
| 笔记 | 原生 `textarea` + `marked`（双栏） | `markdown`/`rich` 两种模式共用同一自动保存通道，不需要富文本工具栏 |
| 关系图谱 | AntV X6（动态 `import`） | 节点拖拽与边标签开箱可用；卸载 `graph.dispose()` 防泄漏 |
| 趋势与用量 | ECharts（`plugins/echarts` 按需注册 Line/Bar/Pie + Title/Tooltip/Grid/Legend + Canvas） | 折线/柱状足以表达字数与调用量，按需注册避免全量包 |
| 文档预览 | `docx-preview` / `vue-pdf-embed`（动态加载） | 只在预览 docx/pdf 时下载 |

`components/Echart/index.vue` 统一封装：`init` 时按 `appStore.isDark` 选主题（`echarts.init(el, 'dark')`），`watch(option)` 用 `setOption({ backgroundColor: 'transparent', ...option }, { notMerge: true })` 全量替换，`watch(isDark)` 重新 `init`；`ResizeObserver` 自适应，`onActivated` 调 `resize()`（keep-alive 复用时容器尺寸可能已变），`onBeforeUnmount` 断开观察器并 `dispose`。

### 6.1 未引入的库与理由

需求清单里的部分库在实现后没有引入，逐项记录取舍，避免后来者重复评估：

| 库 | 状态 | 理由 |
| --- | --- | --- |
| BPMN-JS 16.4 | 未引入 | 工作流模板由后端代码定义（`workflowTemplateSeedList`），步骤类型只有七种固定语义，执行器按 `step_type_code` 分支。BPMN 解决的是「用户自定义任意流程图」，本项目不支持用户画流程，引入后既要写 XML 导入导出，又要保证画出来的图能被执行器执行，反而制造第二套真相源。流程可视化用 `WorkflowStepTimeline.vue` 的步骤时间线，够表达「跑到第几步、每步耗时与输出」 |
| WangEditor 5.1 | 未引入 | 正文编辑用 CodeMirror 6（Markdown 纯文本），笔记用原生 `textarea` + `marked` 双栏。理由是 AI 产出是纯文本、章节要能整体替换与字数统计、正文需要 diff 友好；富文本的 HTML 结构会把「AI 写正文」变成「AI 写 HTML」，与「只交纯正文」的提示词契约冲突 |
| Mavon-Editor | 未引入 | 同上；预览用 `marked` 渲染，省掉一套编辑器实例与工具栏，笔记页双栏预览已覆盖需求 |
| XLSX | 未引入 | 没有导入导出表格的业务场景。发布导出走纯文本（`publish/export`），用量分析走 ECharts 与表格组件，均为只读展示 |
| Qiankun 2.10 | 未引入 | 单体前端 + pnpm workspace 四个内部包已满足模块边界；微前端解决的是「多个团队各自发版、运行时拼装」，本项目一个应用、页面由后端菜单动态注册，引入后只增加通信与样式隔离成本 |
| `@vueuse/core` 之外的动画库 | 未引入 | 过渡动画全部用 CSS（`transition` + `@keyframes`），按钮五态、页面入场、抽屉与弹窗走 Element Plus 自带过渡。没有引入 `gsap`/`motion` 一类运行时动画库，避免首屏体积与「动画库版本升级导致交互抖动」 |

判断口径：引入一个库的唯一理由是「它解决的问题真实存在，且自研成本高于集成成本」。上面六项都不满足，因此不引入；如果后续出现「用户要自己画工作流」「要导入 Excel 素材」这类真实需求，再按此表逐项复核。

## 7. 国际化

`src/locales/zh-CN.ts` 导出五组界面壳文案（`common` 33 项、`error`、`layout`、`login`、`router` 23 项）。业务文案（菜单名、提示词名与正文、通知正文）来自数据库，不进语言包——改文案不需要发版。

`src/config/locale.ts` 的 `localeRegistry` 只登记 `zh-CN`，同时挂 `element-plus/es/locale/lang/zh-cn`；`isLocale` 做类型守卫，`DEFAULT_LOCALE = 'zh-CN'`。`localeStore` 持久化 `lang`，`ConfigGlobal` 把 `currentLocale.elementLocale` 传给 `ElConfigProvider`。新增语言需在注册表登记、补齐键位后再开放切换入口；`LocaleDropdown` 的选项由 `localeOptions` 生成，单语言时只有一项。

## 8. 构建与发布

| 场景 | 命令 | 产物 |
| --- | --- | --- |
| 开发 | `pnpm dev`（`vite --mode base`，端口 4000，`/api` 代理到 `NW_DEV_PROXY_TARGET`） | — |
| 类型检查 | `pnpm ts:check`（`vue-tsc --noEmit --skipLibCheck`） | — |
| 单元测试 | `pnpm test`（`vitest run`） | — |
| 生产构建 | `pnpm build`（先 `vue-tsc` 再 `vite build --mode pro`） | `dist/` |
| 容器镜像 | `frontend/Dockerfile`（`node:22-slim` + pnpm 10.34.9 → `nginx:1.27-alpine`） | 静态资源 + nginx 模板 |

`frontend/Dockerfile` 先复制 `package.json`、`pnpm-lock.yaml`、`pnpm-workspace.yaml`、`.npmrc` 与 `packages` 再 `pnpm install --frozen-lockfile --prod=false`，最后 `COPY . .` 构建，最大化层缓存命中；`.dockerignore` 排除 `node_modules`、`dist`、`.git`、`*.log`。nginx 模板把 `/api/` 反代到后端并对 SSE 关闭缓冲（`proxy_buffering off`、`proxy_read_timeout 3600s`），细节见 [deploy.md](deploy.md)。

部署形态下 `VITE_BASE_PATH=/`，即前端占据站点根；部署到子路径时改 `.env.pro` 的该值并同步 nginx `root`/`try_files`。
