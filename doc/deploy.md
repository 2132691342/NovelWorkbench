# 部署与运维

应用由两个容器组成：Go 后端（`nw-backend`）与 nginx 前端（`nw-frontend`）。中间件不在应用镜像内，部署时二选一：本地用 `infra` profile 拉起，云主机直连既有实例。对外只发布前端一个端口（默认 14399），后端仅在容器网络内可达。

## 1. 部署架构与容器清单

```mermaid
flowchart LR
  U["浏览器"] -->|"宿主 :14399"| FE["nw-frontend nginx:80"]
  FE -->|"/api/ 反代"| BE["nw-backend :8080"]
  BE --> PG[("PostgreSQL + pgvector")]
  BE --> RD[("Redis")]
  BE --> MQ[("RabbitMQ")]
  BE --> MI[("MinIO")]
  BE --> MC[("Manticore")]
  BE --> LLM["模型网关"]
  MQ --> W["KnowledgeWorker"]
  W --> PG
  W --> MI
  W --> MC
```

| 容器 | 镜像 | 容器端口 | 宿主端口 | 职责 |
| --- | --- | --- | --- | --- |
| `nw-backend` | `novel-workbench-backend:latest` 或 GHCR `<prefix>/backend:<tag>` | 8080 | 不发布（`expose`） | `/health`、`/ready`、`/api/v1/*`、SSE、索引 worker |
| `nw-frontend` | `novel-workbench-frontend:latest` 或 GHCR `<prefix>/frontend:<tag>` | 80 | `${NW_PUBLIC_PORT:-14399}:80` | SPA 静态资源、`/healthz`、`/api/` 反代 |

中间件容器只存在于根 `docker-compose.yml` 的 `infra` profile：

| 服务 | 镜像 | 宿主端口 | 数据卷 | 作用 |
| --- | --- | --- | --- | --- |
| `nw-postgres` | `pgvector/pgvector:pg16` | 5432 | `nw_pg_data` | 权威数据、权限、任务、工作流 |
| `nw-redis` | `redis:8-alpine` | 6379 | 无 | 令牌黑名单、幂等键 |
| `nw-rabbitmq` | `rabbitmq:4-management` | 5672 / 15672 | 无 | 索引任务队列 |
| `nw-minio` | `minio/minio:latest` | 9000 / 9001 | `nw_minio_data` | 知识库原文 |
| `nw-manticore` | `manticoresearch/manticore:latest` | 9306 / 9308 | `nw_manticore_data` | 切片全文索引（可重建）、审计日志 `nw_audit`（唯一持久副本） |

两份编排文件的差异：

| 项 | 根 `docker-compose.yml` | `deploy/podman/docker-compose.yml` |
| --- | --- | --- |
| 项目名 / 网络 | `novel-workbench`，编排默认网络 | 外部网络 `infra`，名取 `${NW_INFRA_NETWORK:-novelworkbench_default}` |
| 服务集合 | backend、frontend + `infra` profile 五个中间件 | 仅 backend、frontend |
| 镜像来源 | `build: ./backend`、`build: ./frontend` | `${NW_BACKEND_IMAGE}` / `${NW_FRONTEND_IMAGE}`，由 `deploy.sh` 构建 |
| 重启策略 | `unless-stopped` | `always` |
| 后端资源 | 无限制 | `mem_limit: 384m` |
| gin 模式 | 未注入 `NW_SERVER_MODE`，取 YAML 的 `debug` | 固定 `release` |
| 中间件地址 | 由 `.env` 指定（本地全栈写服务名） | 硬编码 `postgres` / `redis:6379` / `minio:9000` / `http://manticore:9308`，`NW_RABBITMQ_URL` 在本文件内拼装 |

两个后端都声明 `healthcheck`：`wget -qO- http://127.0.0.1:8080/health`，`interval 30s / timeout 5s / retries 3`；前端同理打 `/healthz`（podman 版本显式写 `http://127.0.0.1:80/healthz`）。

## 2. 镜像构建

| 镜像 | Dockerfile | 构建层 | 运行层 | 要点 |
| --- | --- | --- | --- | --- |
| 后端（compose / GHCR） | `backend/Dockerfile` | `golang:1.24-alpine`（`ARG BASE_BUILDER_IMAGE`） | `alpine:3.20`（`ARG BASE_RUNTIME_IMAGE`） | `ENV GOTOOLCHAIN=local CGO_ENABLED=0`；先 `COPY go.mod go.sum` + `go mod download`；`GOOS=linux GOARCH=amd64 go build -tags "netgo osusergo" -ldflags="-s -w" -o /out/novel-workbench-server ./cmd/server`；运行层 `apk add ca-certificates tzdata`、`adduser -D -u 10001 appuser`、`WORKDIR /app`、`COPY configs`、`USER appuser`、`EXPOSE 8080` |
| 前端（compose / GHCR） | `frontend/Dockerfile` | `node:22-slim` | `nginx:1.27-alpine` | `corepack enable && corepack prepare pnpm@10.34.9 --activate`；先 `COPY package.json pnpm-lock.yaml pnpm-workspace.yaml .npmrc` 与 `packages` 再 `pnpm install --frozen-lockfile --prod=false`；`COPY . .` 后 `pnpm build`（`vue-tsc --noEmit --skipLibCheck && vite build --mode pro`）；运行层 `ENV NGINX_RESOLVER=127.0.0.11 API_UPSTREAM=http://backend:8080 NW_LISTEN_PORT=80 NW_CLIENT_MAX_BODY_SIZE=20m`，`COPY dist /usr/share/nginx/html`、模板到 `/etc/nginx/templates/default.conf.template` |
| 后端（podman） | `deploy/podman/Dockerfile.backend` | 无 | `${BASE_IMAGE}`，默认 `docker.io/library/alpine:3.20` | 只拷 `ca-certificates.crt`、`nw-server`、`config.yaml`；`adduser -D -u 10001 appuser && chown -R appuser /app`；`ENTRYPOINT ["/app/nw-server"]` |
| 前端（podman） | `deploy/podman/Dockerfile.frontend` | 无 | `${BASE_IMAGE}`，默认 `docker.io/library/nginx:1.27-alpine` | 只拷 `dist/` 与 `nginx.conf.template`；`ENV NGINX_RESOLVER=10.89.0.1 API_UPSTREAM=http://backend:8080 NW_CLIENT_MAX_BODY_SIZE=20m`（不含 `NW_LISTEN_PORT`，由 compose 注入 `80`） |

约束与取舍：

- 后端全链路 `CGO_ENABLED=0` + `-tags "netgo osusergo"`：DNS 解析走纯 Go 实现，运行层不需要 glibc，产物可直接落在 alpine。代价是失去 cgo 版解析器的部分特性（如 `nsswitch.conf` 高级配置），本项目只用主机名直连，不受影响。
- `GOTOOLCHAIN=local`：`go.mod` 声明 `go 1.24.1`，构建层固定 `golang:1.24-alpine`，禁止构建期联网拉取其它工具链，构建可复现。
- 前端产物是纯静态文件，运行层不引入 Node：镜像只比 nginx 大 `dist/`，但要求构建期完成类型检查，`pnpm build` 失败即构建失败。
- podman 两个 Dockerfile 不带构建层：云主机只装 podman 与 podman-compose，不装 Go/Node，产物在开发机交叉编译后上传。
- `deploy.sh` 通过 `NW_BASE_IMAGE_PREFIX`（默认 `swr.cn-north-4.myhuaweicloud.com/ddn-k8s/docker.io/library`）拼接 `alpine:3.20` 与 `nginx:1.27-alpine` 传入 `BASE_IMAGE`，受限网络下可整体换源；compose 与 CI 路径直接用 Docker Hub 官方镜像。

## 3. nginx 模板与 SSE

`frontend/nginx.conf.template` 由 nginx 官方镜像的 entrypoint 用 `envsubst` 渲染到 `/etc/nginx/conf.d/default.conf`，因此模板里只有 4 个占位符：

| 占位符 | Docker 取值 | Podman 取值 | 作用 |
| --- | --- | --- | --- |
| `${NW_LISTEN_PORT}` | `80`（Dockerfile `ENV`，compose 亦显式传值） | `80`（仅 compose 注入） | 容器内监听端口 |
| `${NGINX_RESOLVER}` | `127.0.0.11`（Docker 内嵌 DNS） | `10.89.0.1`（podman 网络网关，`NW_NGINX_RESOLVER` 可覆盖） | 上游解析器地址 |
| `${API_UPSTREAM}` | `http://backend:8080` | `http://backend.dns.podman:8080`（`NW_API_UPSTREAM` 可覆盖） | 后端上游 |
| `${NW_CLIENT_MAX_BODY_SIZE}` | `20m` | `20m`（`NW_CLIENT_MAX_BODY_SIZE` 可覆盖） | 反代请求体上限 |

逐条指令与理由：

| 指令 | 目的 | 为什么必须这样写 |
| --- | --- | --- |
| `listen ${NW_LISTEN_PORT}` | 监听端口可变 | 同一镜像在 compose 与 podman 下复用，宿主端口只由 `ports` 决定 |
| `server_name _` / `root /usr/share/nginx/html` / `index index.html` | 兜底站点与静态根 | 无域名依赖，任何 Host 都命中同一站点 |
| `gzip on` + `gzip_types text/plain text/css application/javascript application/json image/svg+xml` | 压缩文本与 SVG | JS/CSS 体积占首屏绝大部分；不压图片等已压缩类型 |
| `resolver ${NGINX_RESOLVER} valid=10s` | 每 10 秒重新解析 | `proxy_pass` 用变量形式时 nginx 按请求解析，容器重建后不会残留旧 IP |
| `client_max_body_size ${NW_CLIENT_MAX_BODY_SIZE}` | 反代请求体上限 | 与后端 `NW_APP_UPLOAD_MAX_MB` 对齐；低于后端时反代会先返回 413，用户看到的是 nginx 错误页而不是业务包络 |
| `location = /healthz`：`access_log off` + `add_header Content-Type text/plain` + `return 200 "ok"` | 前端存活探针 | 不依赖后端，后端未就绪时前端仍可判活；关日志避免探针刷屏 |
| `location = /index.html`：`add_header Cache-Control "no-cache, must-revalidate"` + `try_files $uri =404` | 入口不缓存 | 见下方发版缓存说明 |
| `location /`：`try_files $uri $uri/ /index.html` + `add_header Cache-Control "no-cache, must-revalidate"` | SPA 路由兜底 | 直接输 URL / 刷新时交给前端路由；HTML 一律回源校验 |
| `location /assets/`：`expires 30d` + `add_header Cache-Control "public, immutable"` | 带 hash 产物长缓存 | 文件名随内容变化，新版本必然是新 URL |
| `location /api/`：`set $api_backend ${API_UPSTREAM}` + `proxy_pass $api_backend$request_uri` | 变量形式上上游 | 变量写法才会走 `resolver`；写死字面量则启动时解析一次，容器重建后指向旧 IP |
| `proxy_http_version 1.1` | 长连接与流式传输 | HTTP/1.0 下 chunked 与 keep-alive 行为不可控 |
| `proxy_set_header Host $host` / `X-Real-IP $remote_addr` / `X-Forwarded-For $proxy_add_x_forwarded_for` | 透传客户端信息 | 后端审计与登录日志记录真实来源 |
| `proxy_set_header X-Request-ID $request_id` | 透传链路 ID | 后端 `RequestIDMiddleware` 优先复用该头，前端报错里的 `trace_id` 与 nginx 日志可对上 |
| `proxy_buffering off` | 关闭响应缓冲 | SSE 逐块下发，缓冲会让整段回复在结束时才出现 |
| `proxy_read_timeout 3600s` | 拉长读超时 | 默认 60s 会拦腰切断长流；后端每 15s 发一次心跳，实际不会真的等满 1 小时 |

发版缓存：`index.html` 是唯一不带内容哈希的入口。若它被浏览器缓存，浏览器手里的旧 HTML 会去请求旧哈希的 `assets/xxx-<oldhash>.js`，而新容器只有新哈希文件，结果是整站白屏且服务端日志全是 200。`/assets/` 可以放心长缓存：文件名随内容变化。

后端侧的 SSE 配合：

| 项 | 值 | 位置 |
| --- | --- | --- |
| `http.Server.WriteTimeout` | `server.write_timeout_sec`，仓库配置为 `0`（不限） | `cmd/server/main.go` |
| `http.Server.ReadTimeout` | `server.read_timeout_sec`，默认 `30` | `cmd/server/main.go` |
| 响应头 | `Content-Type: text/event-stream; charset=utf-8`、`Cache-Control: no-cache`、`X-Accel-Buffering: no` | `api/chat_api.go` 的 `sseChatWriter.begin` |
| 事件行 | `data: {json}\n\n`，每块 `Flush()` | `sseChatWriter.Event` |
| 心跳 | `: ping\n\n`，间隔 `chatPingInterval = 15s` | `service/chat_stream.go` 的 `pingTimer` |

`X-Accel-Buffering: no` 是给另一层反代（如云负载均衡）的显式信号，与 nginx 的 `proxy_buffering off` 互为冗余，任一层漏配都还能流式。

## 4. 配置模型

### 4.1 加载与覆盖

`infra.LoadConfig`（`backend/internal/infra/config.go`）：

1. `configPath` 为空时取 `configs/config.yaml`；容器工作目录 `/app`，即 `/app/configs/config.yaml`。
2. `viper.New()` → `SetConfigFile` → `SetEnvPrefix("NW")` → `SetEnvKeyReplacer(".", "_")` → `AutomaticEnv()` → `ReadInConfig()`；读不到文件直接返回错误。
3. 遍历 `v.AllKeys()` 逐个 `BindEnv`。`AutomaticEnv` 只影响 `Get`，不参与 `Unmarshal`；不显式绑定会出现「环境变量存在但结构体仍是 YAML 值」的静默偏差。
4. `Unmarshal` 到 `Config`，再 `validate()` 做必填校验与默认值补齐。

结论：`NW_<大写路径>`（`.` 换 `_`）优先于 YAML，例如 `postgres.host` ↔ `NW_POSTGRES_HOST`、`app.admin_password` ↔ `NW_APP_ADMIN_PASSWORD`。YAML 里所有敏感项留空，凭据只经环境变量注入，配置文件可以进镜像与版本库。

### 4.2 启动期校验（fail fast）

`validate()` 中为空即返回错误、进程退出：

| 字段 | 环境变量 | 报错文案 |
| --- | --- | --- |
| `jwt.secret` | `NW_JWT_SECRET` | `jwt.secret is required` |
| `postgres.host` / `postgres.dbname` | `NW_POSTGRES_HOST` / `NW_POSTGRES_DBNAME` | `postgres.host/dbname is required` |

缺失时补默认值、不报错：

| 字段 | 补齐值 | 环境变量 |
| --- | --- | --- |
| `server.port`（为 0） | `8080` | `NW_SERVER_PORT` |
| `ai.protocol_code` | `openai` | `NW_AI_PROTOCOL_CODE` |
| `app.build_version` | `dev` | `NW_APP_BUILD_VERSION` |
| `app.rag_top_k`（≤0） | `6` | `NW_APP_RAG_TOP_K` |
| `manticore.table_audit` | `nw_audit` | `NW_MANTICORE_TABLE_AUDIT` |
| `app.admin_password` | `Admin@123456`（生产必须覆盖） | `NW_APP_ADMIN_PASSWORD` |

`ai.base_url` 与 `ai.chat_model` 不校验：两者同时非空才播种出厂供应商，留空则登录后在「模型供应商」页维护。

### 4.3 JWT 密钥兼作封存材料

供应商 API Key 以 AES-256-GCM 密文存在 `model_providers` 表，封存密钥由 `NW_JWT_SECRET` 经 SHA-256 派生（`pkg/secret.go` 的 `SealSecret` / `OpenSecret`，材料经 `secretAEAD` 派生，输出 `base64(nonce|密文)`）。更换 `NW_JWT_SECRET` 等价于一次凭据重置：已签发 JWT 全部失效，库里已封存的 API Key 无法解密，必须在「模型供应商」页重填。

## 5. 环境变量总表

### 5.1 与 `Config` 字段一一对应

| 结构体 | 环境变量（默认值，说明） |
| --- | --- |
| `ServerConfig` | `NW_SERVER_HOST`（`0.0.0.0`，监听地址）<br>`NW_SERVER_PORT`（`8080`，监听端口）<br>`NW_SERVER_MODE`（`debug`，gin 模式 `debug`/`release`/`test`）<br>`NW_SERVER_READ_TIMEOUT_SEC`（`30`，读超时秒）<br>`NW_SERVER_WRITE_TIMEOUT_SEC`（`0`，写超时秒，0 为不限，SSE 必需） |
| `JWTConfig` | `NW_JWT_SECRET`（必填，签名密钥兼封存材料）<br>`NW_JWT_EXPIRE_HOURS`（`168`，令牌有效期小时） |
| `PostgresConfig` | `NW_POSTGRES_HOST`（必填）<br>`NW_POSTGRES_PORT`（`5432`）<br>`NW_POSTGRES_USER`（`postgres`）<br>`NW_POSTGRES_PASSWORD`（空）<br>`NW_POSTGRES_DBNAME`（`postgres`，必填）<br>`NW_POSTGRES_SSLMODE`（`disable`）<br>`NW_POSTGRES_MAX_OPEN_CONNS`（`20`）<br>`NW_POSTGRES_MAX_IDLE_CONNS`（`5`）<br>`NW_POSTGRES_CONN_MAX_LIFETIME_MIN`（`30`） |
| `RedisConfig` | `NW_REDIS_ADDR`（空则构造失败并退出，`host:port`）<br>`NW_REDIS_PASSWORD`（空）<br>`NW_REDIS_DB`（`0`） |
| `RabbitMQConfig` | `NW_RABBITMQ_URL`（空则跳过连接，异步任务降级，`amqp://user:pass@host:5672/`）<br>`NW_RABBITMQ_QUEUE_DOC_INDEX`（`nw_doc_index`） |
| `MinIOConfig` | `NW_MINIO_ENDPOINT`（空则客户端为 nil，`host:port`）<br>`NW_MINIO_ACCESS_KEY`（空）<br>`NW_MINIO_SECRET_KEY`（空）<br>`NW_MINIO_BUCKET`（`novelworkbench`）<br>`NW_MINIO_USE_SSL`（`false`） |
| `ManticoreConfig` | `NW_MANTICORE_BASE_URL`（空则 Ping 失败，`http://host:9308`）<br>`NW_MANTICORE_TABLE_CHUNKS`（`nw_chunks`）<br>`NW_MANTICORE_TABLE_AUDIT`（`nw_audit`） |
| `AIConfig` | `NW_AI_PROTOCOL_CODE`（`openai`，`openai`/`anthropic`）<br>`NW_AI_BASE_URL`（空；OpenAI 兼容需含 `/v1`，Anthropic 填根地址）<br>`NW_AI_API_KEY`（空）<br>`NW_AI_CHAT_MODEL`（空）<br>`NW_AI_TEMPERATURE`（`0.7`）<br>`NW_AI_MAX_TOKENS`（`2048`）<br>`NW_AI_TIMEOUT_SEC`（`120`；≤0 时 `main` 兜底 60） |
| `AppConfig` | `NW_APP_UPLOAD_MAX_MB`（`20`）<br>`NW_APP_CHUNK_SIZE`（`800`，切片字符数）<br>`NW_APP_CHUNK_OVERLAP`（`120`，切片重叠字符数）<br>`NW_APP_RAG_TOP_K`（`6`）<br>`NW_APP_ADMIN_PASSWORD`（`Admin@123456`，仅用户表为空时生效）<br>`NW_APP_BUILD_VERSION`（`dev`，运行状态页展示） |

`ai.*` 组只作为出厂默认：`cfg.AI.BaseURL` 与 `cfg.AI.ChatModel` 同时非空时调用 `providerService.SeedDefault` 写一条「默认模型网关」，判重走 `FindByNameOrBaseURL`，播种后由页面维护，配置不再参与。

### 5.2 仅部署层消费（不进入 `Config`）

| 变量 | 消费方 | 默认值 | 作用 |
| --- | --- | --- | --- |
| `NW_PUBLIC_PORT` | 两份 compose、`deploy.sh` | `14399` | 前端映射到宿主机的端口 |
| `NW_LISTEN_PORT` | 两份 compose、`frontend/Dockerfile`、`nginx.conf.template` | `80` | 容器内 nginx 监听端口（podman 的前端 Dockerfile 不设，由 compose 注入） |
| `NW_CLIENT_MAX_BODY_SIZE` | 两份 compose、两个前端 Dockerfile、两份 `.env.example`、`nginx.conf.template` | `20m` | 反代上传上限 |
| `NW_RABBITMQ_USER` | 根 compose 的 `infra` profile、podman compose 的 URL 拼装 | podman 侧 `admin` | 队列账号 |
| `NW_RABBITMQ_PASSWORD` | 同上 | 无 | 队列口令 |
| `NW_NGINX_RESOLVER` | podman compose | `10.89.0.1` | 渲染 `resolver` |
| `NW_API_UPSTREAM` | podman compose | `http://backend.dns.podman:8080` | 渲染上游 |
| `NW_INFRA_NETWORK` | podman compose | `novelworkbench_default` | 外部中间件网络名 |
| `NW_BASE_IMAGE_PREFIX` | `deploy.sh` | `swr.cn-north-4.myhuaweicloud.com/ddn-k8s/docker.io/library` | 基础镜像仓库前缀 |
| `NW_BACKEND_IMAGE` / `NW_FRONTEND_IMAGE` | `deploy.sh`、podman compose | `localhost/novel-workbench-backend:latest` / `localhost/novel-workbench-frontend:latest` | 运行镜像名 |

`deploy.sh` 另识别两个非 `NW_` 变量：`ENV_FILE`（默认 `.env`）、`COMPOSE_LOG`（默认 `/var/log/novelworkbench-compose.log`）。

### 5.3 编排层的必填约束

根 `docker-compose.yml` 用 `${VAR:?}` 强制以下变量：`NW_JWT_SECRET`、`NW_POSTGRES_HOST`、`NW_POSTGRES_PASSWORD`、`NW_REDIS_ADDR`、`NW_REDIS_PASSWORD`、`NW_RABBITMQ_URL`、`NW_MINIO_ENDPOINT`、`NW_MINIO_ACCESS_KEY`、`NW_MINIO_SECRET_KEY`、`NW_MANTICORE_BASE_URL`、`NW_APP_ADMIN_PASSWORD`；`infra` profile 另需 `NW_POSTGRES_USER`、`NW_POSTGRES_DBNAME`、`NW_RABBITMQ_USER`、`NW_RABBITMQ_PASSWORD`（供中间件容器初始化）。缺值即编排失败，不会启动半配置容器。

`deploy/podman/docker-compose.yml` 中中间件地址是固定服务名，只需凭据类：`NW_JWT_SECRET`、`NW_POSTGRES_PASSWORD`、`NW_REDIS_PASSWORD`、`NW_RABBITMQ_PASSWORD`、`NW_MINIO_ACCESS_KEY`、`NW_MINIO_SECRET_KEY`、`NW_APP_ADMIN_PASSWORD`。

## 6. 启动初始化顺序与失败策略

`backend/cmd/server/main.go` 的 `main()` 严格顺序执行；「致命」即 `os.Exit(1)`：

| 序号 | 步骤 | 失败策略 |
| --- | --- | --- |
| 1 | `pkg.SetLogger(zap.Must(zap.NewProduction()))` | — |
| 2 | `infra.LoadConfig("")` | 致命，日志「加载配置失败」 |
| 3 | `signal.NotifyContext(SIGINT, SIGTERM)` | — |
| 4 | `infra.NewPostgres`：DSN + 连接池 + `Ping` | 致命，日志「Postgres 连接失败」 |
| 5 | `pkg.RegisterActorCallbacks(db)`：审计字段自动填充 | 致命，日志「审计字段回调注册失败」 |
| 6 | `dedupeModelEcosystem(ctx, db, "迁移前")` | 告警；老库首次启动表还不存在时内部直接跳过 |
| 7 | `db.AutoMigrate` 声明 35 张（含第 10 步即删的 `audit_logs`，以及新增的 `entity_mentions`、`breakdown_runs`、`breakdown_chapters`、`craft_assets`）；与第 8 步的 5 张模型生态表合计 40 张，PG 最终存活 39 张 | 致命，日志「数据库迁移失败」 |
| 8 | `db.AutoMigrate` 迁移 5 张模型生态表（`ModelProviderDO`、`ModelCatalogDO`、`ModelRoleGrantDO`、`ModelUserGrantDO`、`ModelUsageStatDO`） | 首次失败 → 去重（「重试前」）→ 再迁移；仍失败才致命（唯一索引建不起来） |
| 9 | `dedupeModelEcosystem(ctx, db, "迁移后")` | 告警 |
| 10 | 清理下线结构：`HasTable`/`HasColumn` 后 DROP 表 `audit_logs`、`skills`、`skill_references`、`prompt_profiles`、`slash_commands`；删列 `chat_sessions.summary_text`、`chat_sessions.compact_at`、`chat_messages.skill_code`、`chat_messages.ref_message_json`、`chat_messages.ref_prompt_json` | 告警；先判存在再删，避免每次启动刷 `SQLSTATE 42703` |
| 11 | `infra.NewRedis`（5s `Ping`） | 地址为空 → 致命「Redis 配置无效」；Ping 失败 → 告警「令牌吊销降级」，客户端仍可用 |
| 12 | `infra.NewRabbitMQ` | 告警「异步任务降级」 |
| 13 | `infra.NewMinIO`：构造 + `BucketExists`，不存在则 `MakeBucket` | 告警「对象存储降级」；`main` 随后再查一次桶并单独告警 |
| 14 | `infra.NewManticore` + `Ping`（`SELECT 1`，HTTP 超时 5s） | 告警「全文检索降级」 |
| 15 | `pkg.NewJWTSigner(cfg.JWT.Secret, cfg.JWTExpireTTL())` | 致命 |
| 16 | 装配全部 repo / service / `ai.NewClient`；`providerService.SeedDefault`（条件见 5.1） | 播种失败 → 告警「默认模型供应商播种失败，可在页面手工添加」 |
| 17 | `providerService.MigrateLegacyModels`：把仍带旧列 `chat_model_name` 且无目录行的供应商补成目录行 | 告警，不阻断 |
| 18 | `toolService.SeedDefaults`（7 个内置工具）、`promptService.SeedDefaults`（22 条内置任务提示词）、`workflowService.SeedDefaults`（3 个内置模板）、`settingService.SeedDefaults`（15 项默认配置）、`menuService.SeedDefaults`（30 条内置菜单/权限）、`roleService.SeedDefaults`（内置角色 + 脏权限修正） | 任一步失败即致命；角色依赖菜单先登记权限码，顺序不可颠倒 |
| 19 | `userAdminService.BootstrapAdmin("admin", "admin@novelworkbench.local", cfg.App.AdminPassword)`，仅用户表为空时创建 | 致命 |
| 20 | `auditService.EnsureSchema` 建 Manticore 审计表并做退化自愈；`go auditService.RunRetentionJob`；`go workflowService.RecoverInterrupted`；`go breakdownService.RecoverInterrupted` | 建表失败 → 告警，审计写入降级；后台 goroutine 不阻塞启动 |
| 21 | `go knowledgeWorker.Run(ctx)`：先确保切片表结构（旧结构重建 + 回灌）、再孤儿对账、最后消费队列 | 异常退出 → 告警「知识库索引 worker 异常退出」 |
| 22 | 装配 `AuthMiddleware` / `IdempotencyMiddleware` / `AuditMiddleware` 与路由，`http.Server{ReadTimeout, WriteTimeout}` 后 `ListenAndServe` | 监听失败进入关闭流程并记错误 |

优雅关闭：收到 SIGTERM/SIGINT 或监听失败 → `server.Shutdown`（5s 超时）→ 等 `workerDone`（最多 5s）→ 关 Postgres 连接池 → 关 Redis → 关 RabbitMQ → 日志「服务已关闭」。

降级语义：硬依赖只有配置、PostgreSQL 与 JWT（以及 Redis 地址本身：`redis.addr` 为空时 `NewRedis` 返回 nil 客户端，进程直接退出）。Redis 地址存在但 Ping 失败时客户端仍创建，令牌吊销与幂等记录写入随之失效——`TokenRepo.IsRevoked` 在 Redis 报错时返回 false，鉴权继续放行；RabbitMQ 缺失使索引任务不消费；MinIO 缺失使上传与原文读取失败；Manticore 缺失使检索无结果、审计写入丢弃。服务仍可启动并提供其余功能，这是「写作不被基础设施拖住」的取舍：代价是降级期间相关页面返回业务错误而非 502。

## 7. 本地 Docker Compose

```bash
cp .env.example .env                                  # 填真实值，.env 不入库
docker compose up -d --build                          # 仅应用容器（外部中间件需自行可达）
docker compose --profile infra up -d --build          # 额外拉起五个中间件
curl http://127.0.0.1:14399/healthz                   # 前端存活
docker compose exec backend wget -qO- http://127.0.0.1:8080/health
docker compose exec backend wget -qO- http://127.0.0.1:8080/ready
docker compose logs -f backend
docker compose down                                   # 加 -v 会删除 infra 数据卷
```

`infra` profile 的中间件与应用读同一份 `.env`：

| 中间件 | 初始化变量 | 应用侧变量 |
| --- | --- | --- |
| `nw-postgres` | `NW_POSTGRES_USER` / `NW_POSTGRES_PASSWORD` / `NW_POSTGRES_DBNAME` | 同名三项 + `NW_POSTGRES_HOST=postgres` |
| `nw-redis` | `NW_REDIS_PASSWORD`（`--requirepass`，另带 `--maxmemory 256mb --maxmemory-policy allkeys-lru`） | `NW_REDIS_ADDR=redis:6379` + 口令 |
| `nw-rabbitmq` | `NW_RABBITMQ_USER` / `NW_RABBITMQ_PASSWORD` | `NW_RABBITMQ_URL=amqp://<user>:<pass>@rabbitmq:5672/` |
| `nw-minio` | `NW_MINIO_ACCESS_KEY` / `NW_MINIO_SECRET_KEY`（映射为 `MINIO_ROOT_USER` / `MINIO_ROOT_PASSWORD`） | 同名两项 + `NW_MINIO_ENDPOINT=minio:9000` |
| `nw-manticore` | 无鉴权 | `NW_MANTICORE_BASE_URL=http://manticore:9308` |

Redis 的 `allkeys-lru` 与 256MB 上限是有意为之：它只存令牌黑名单与 24 小时幂等记录，两者都带 TTL，容量需求低；真按通用缓存调大会让内存被无意义数据占满。

## 8. 云主机 Podman

目标主机装 podman 与 podman-compose；中间件已在宿主机运行并处于同一外部网络，服务别名为 `postgres` / `redis` / `manticore` / `minio` / `rabbitmq`。

### 8.1 文件清单

| 文件 | 作用 |
| --- | --- |
| `deploy/podman/docker-compose.yml` | 仅 backend / frontend；`infra` 网络 `external: true`；后端 `expose: 8080`、`mem_limit: 384m`、`restart: always` |
| `deploy/podman/Dockerfile.backend` | 运行镜像：预构建二进制 + 配置 + CA bundle |
| `deploy/podman/Dockerfile.frontend` | 运行镜像：`dist` + nginx 模板 |
| `deploy/podman/deploy.sh` | 预检 → 组装上下文 → 构建镜像 → 清 DNAT → 重建容器 → 修 DNAT → 健康自检 |
| `deploy/podman/.env.example` | 环境变量模板 |

### 8.2 开发机准备产物

```bash
cd backend
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
  -tags "netgo osusergo" -ldflags="-s -w" \
  -o build/nw-server-linux-amd64 ./cmd/server

cd ../frontend
corepack enable && pnpm install --frozen-lockfile && pnpm build
```

上传后路径必须与脚本期望一致：`backend/build/nw-server-linux-amd64`、`frontend/dist/index.html`、`frontend/nginx.conf.template`、`backend/configs/config.yaml`。

### 8.3 `deploy.sh` 流程

```bash
cd /opt/novelworkbench/deploy/podman
cp .env.example .env      # 填密钥；按 podman network ls 设置 NW_INFRA_NETWORK
bash deploy.sh
```

| 步骤 | 行为 | 失败处理 |
| --- | --- | --- |
| 1 预检 | 校验后端二进制、`dist/index.html`、`nginx.conf.template`、`config.yaml`、`ENV_FILE` | 任一缺失 `die` 退出非 0 |
| 2 导出环境 | `set -a; . ./.env; set +a` | — |
| 3 组装上下文 | 清空 `build/`，拷入 `nw-server`（`chmod +x`）、`config.yaml`、宿主机 `/etc/ssl/certs/ca-certificates.crt`、`dist/`、`nginx.conf.template` | 缺 CA bundle 即 `die` |
| 4 构建镜像 | `podman build -f Dockerfile.backend --build-arg BASE_IMAGE=${BASE_PREFIX}/alpine:3.20`；前端同理用 `nginx:1.27-alpine` | `set -euo pipefail` 中止 |
| 5 清理 DNAT | `cleanup_port_dnat` 先删指向 `127.0.0.1` 的空跳转，再删该端口名下的 `CNI-DN-*` 跳转 | 无 `iptables` 命令时直接返回 |
| 6 重建容器 | `podman-compose -f docker-compose.yml up -d --force-recreate > "$COMPOSE_LOG" 2>&1` | 打印日志尾部 40 行后 `die` |
| 6.1 修复 DNAT | `repair_port_dnat "$NW_PUBLIC_PORT" nw-frontend`：按当前容器 IP 补跳转并从链首插入 | 无 `iptables` 时静默跳过 |
| 7 健康自检 | 最多 30 次、间隔 2 秒，检查 `podman exec nw-backend wget -qO- http://127.0.0.1:8080/health`、同一命令的 `/ready`、`curl -fsS -m 3 http://127.0.0.1:${PUBLIC_PORT}/healthz`；`/healthz` 失败时每轮再修一次 DNAT | 超时打印 `podman ps` 与 `podman logs --tail 60 nw-backend`（`grep -av 'password'`）后退出非 0 |

两处取舍：输出重定向是因为 `podman-compose` 会把含明文口令的 `podman run` 命令打到 stdout，日志只落服务器本地文件；`--force-recreate` 是因为 `podman-compose` 1.x 不会因镜像 ID 变化自动重建容器。

### 8.4 端口自愈（rootless Podman）

rootless podman 在容器重建后可能残留旧容器的 `CNI-HOSTPORT-DNAT` 规则，症状是容器 healthy、容器内 `wget` 通，宿主端口却超时。更麻烦的是清理动作本身会删掉 podman 刚写好的跳转（podman 认为端口已分配，不会重写）。

| 时机 | 函数 | 行为 |
| --- | --- | --- |
| 重建容器**前** | `cleanup_port_dnat <port>`（对 `${NW_PUBLIC_PORT:-14399}` 与 `8080` 各调一次） | 先删 `CNI-HOSTPORT-DNAT` 中 `-d 127.0.0.1/32 -j DNAT --to-destination 127.0.0.1` 的兜底规则（不按端口划分，任何重建都会残留），再按 `--dports <port>` 找出 `CNI-DN-*` 链并逐条删除跳转 |
| 重建容器**后** | `repair_port_dnat <port> <container>` | 取容器 IP，删掉该端口名下所有旧跳转，再只为当前 IP 从链首插一条带 `nw-deploy repair` 注释的新跳转 |
| 自检每轮失败时 | `repair_port_dnat` | 容器刚起时 podman 可能还没写好宿主跳转，一次失败就放弃会变成必须人工介入的部署失败 |

只清理不修复 → podman 不重写规则时端口不可达；只修复不清理 → 旧规则与新规则并存并抢先匹配。两步缺一不可。后端不映射宿主端口，探活一律 `podman exec` 进容器访问 `127.0.0.1:8080`，完全不受 DNAT 影响。

### 8.5 DNS 差异

| 环境 | DNS 行为 | `API_UPSTREAM` |
| --- | --- | --- |
| Docker | 内嵌 DNS `127.0.0.11` 应答裸服务名 | `http://backend:8080` |
| Podman | aardvark/dnsname 只应答 search 域 FQDN（`resolv.conf` 的 `dns.podman`），nginx resolver 不做后缀补全 | `http://backend.dns.podman:8080` |

Podman 下写裸 `backend` 会导致解析失败、`/api/` 全量 502；`NGINX_RESOLVER` 必须是 podman 网络网关地址（默认 `10.89.0.1`，用 `podman network inspect` 确认）。

## 9. CI/CD

### 9.1 工作流

| 工作流 | 触发 | Job | 内容 |
| --- | --- | --- | --- |
| `ci.yml` | `push` 到 `main`、`pull_request` 目标 `main` | `backend`（`working-directory: backend`） | `go vet ./...` → `CGO_ENABLED=0 go build -tags "netgo osusergo" ./...` → `CGO_ENABLED=0 go test -count=1 -shuffle=on ./...` |
| `ci.yml` | 同上 | `frontend`（`working-directory: frontend`） | `pnpm install --frozen-lockfile` → `pnpm test` → `pnpm build` |
| `ci.yml` | 同上 | `docker`（`needs: [backend, frontend]`） | `docker build -t novel-workbench-backend:ci ./backend`、`docker build -t novel-workbench-frontend:ci ./frontend` |
| `release.yml` | 推送 `v*` tag | `release` | 归一镜像前缀 → `docker/setup-buildx-action` → 登录 GHCR → 构建并推送 backend / frontend |

门禁口径：后端三步任一失败即红；前端 `pnpm build` 内含 `vue-tsc --noEmit --skipLibCheck`，类型错误即构建失败；镜像 job 依赖两个检查 job 全绿，保证「能编译的代码才产出镜像」。CI 全程不连接外部中间件与模型网关。

### 9.2 关键设置

| 项 | 值 | 原因 |
| --- | --- | --- |
| `GOTOOLCHAIN` | `local` | 与 `backend/Dockerfile` 一致，`go.mod` 的 `go 1.24.1` 必须被固定工具链直接构建 |
| `CGO_ENABLED` | `0` | 与镜像构建一致，本地能过即镜像能过 |
| `go-version` | `1.24` | 与 `go.mod`、构建层一致 |
| `node-version` | `22` | 与 `frontend/Dockerfile` 构建层一致 |
| `pnpm` 版本 | `10.34.9`（`pnpm/action-setup@v4`） | 与 Dockerfile 的 `corepack prepare` 一致，锁文件不漂移 |
| Go 缓存路径 | `backend/go.sum` | job 级 `working-directory` 已切到 `backend` |
| Node 缓存路径 | `frontend/pnpm-lock.yaml` | `setup-node` 的缓存路径相对仓库根解析 |

### 9.3 GHCR 小写归一

GHCR 要求仓库名全小写，GitHub 仓库名允许大写。`release.yml` 第一步：

```bash
echo "prefix=ghcr.io/${GITHUB_REPOSITORY,,}" >> "$GITHUB_OUTPUT"
```

`${GITHUB_REPOSITORY,,}` 是 bash 小写展开，`2132691342/NovelWorkbench` → `ghcr.io/2132691342/novelworkbench`。两个构建步骤共用该输出，各打两个标签：`<prefix>/backend:${{ github.ref_name }}` 与 `:latest`，前端同理。权限 `contents: read` + `packages: write`，登录用 `github.actor` + `secrets.GITHUB_TOKEN`。

### 9.4 发布与回滚

```bash
git tag v1.0.0 && git push origin v1.0.0     # 触发 Release，产出 GHCR 镜像
docker compose pull && docker compose up -d  # 使用 GHCR 镜像的主机滚动更新
```

Podman 主机不拉 GHCR，由 `deploy.sh` 从预构建产物本地构建。回滚：切回上一版本镜像 tag 后重建容器（`podman-compose up -d --force-recreate` 或 `docker compose up -d`）。`AutoMigrate` 只做增量建表，回滚旧二进制前需确认新增表不被旧代码依赖；`NW_JWT_SECRET` 不得随回滚更换，否则令牌与已封存密钥同时失效。

## 10. 运维

### 10.1 健康检查

| 端点 | 语义 | 实现 | 期望 |
| --- | --- | --- | --- |
| `GET /health` | 进程存活，不查依赖 | `api.healthCheck` → `pkg.Ok(c, {"status":"up"})` | 200，`resp_code=SUCCESS` |
| `GET /ready` | 依赖就绪 | `api.readyCheck`，Ping PostgreSQL（2s 超时） | 200，`data={"status":"ready"}`；失败 `ERR_STORAGE` → HTTP 503 |
| `GET /healthz`（前端） | nginx 存活 | `return 200 "ok"` | 文本 `ok` |
| `GET /api/v1/system/status` | 逐项探测五个中间件 + 构建版本 + 运行时长 | `service.SystemStatusService` | 需权限码 `system:status:read` |

`/health` 与 `/ready` 挂在根引擎、不在 `/api/v1` 下，nginx 未反代，只能进容器访问——这是有意的：就绪探针暴露的是内部依赖拓扑，不该出现在公网入口。

### 10.2 日常巡检

| 周期 | 检查项 |
| --- | --- |
| 每日 | `podman ps` / `docker compose ps` 全部 Up；`/health`、`/ready` 返回 200；后端日志无连续 `unhandled_error` 与「连接失败」；任务中心 `failed_count` 不持续增长；登录日志无异常 IP 批量失败 |
| 每周 | 磁盘占用（PostgreSQL 数据、MinIO、Manticore、容器日志）；模型用量与失败率；通知中心未处理的任务失败；抽查审计中的高危写操作 |

值班命令（后端不映射宿主端口，探活一律进容器）：

```bash
podman ps --format '{{.Names}} | {{.Status}} | {{.Ports}}'
curl -fsS http://127.0.0.1:14399/healthz
podman exec nw-backend wget -qO- http://127.0.0.1:8080/health
podman exec nw-backend wget -qO- http://127.0.0.1:8080/ready
podman logs --tail 200 nw-backend
podman exec nw-rabbitmq rabbitmqctl list_queues name messages consumers
podman exec nw-redis redis-cli -a "$NW_REDIS_PASSWORD" ping
podman exec nw-postgres psql -U postgres -c 'select count(*) from users;'
curl -sS 'http://127.0.0.1:9308/sql?mode=raw&query=SHOW+TABLES'
```

### 10.3 常见故障与处置

| 现象 | 排查 | 处理 |
| --- | --- | --- |
| 登录后立刻掉线 | 后端 401 峰值；Redis 可用性；账号是否被停用 | 恢复 Redis；重新登录（密钥轮换后旧令牌全部失效）；启用账号 |
| 文档长期 `pending` | 任务中心状态；RabbitMQ 队列消费者数；worker 日志 | 恢复 RabbitMQ；任务中心「重试」把文档重置为 `pending` 并重新投递；`maxIndexRetryCount=3` 用尽后需人工重试 |
| 文档 `failed` | 任务的 `error_message` | 常见为文档为空、格式不支持、MinIO 读取失败；修复后重试 |
| 检索无结果 | 文档是否 `indexed`；`nw_chunks` 表是否存在；日志「Manticore 同步失败」 | 索引可从 PostgreSQL 切片重建；关键词过短或全为停用词也会无召回 |
| AI 调用失败 | 模型供应商页连通性测试；Base URL 协议；密钥是否被轮换 | OpenAI 兼容需含 `/v1`，Anthropic 填根地址；密钥轮换后需在页面重填 |
| 前端 502 / 白屏 | `podman logs nw-frontend` 看上游解析；`API_UPSTREAM` 与 `NGINX_RESOLVER` | Docker 用 `backend:8080`，Podman 用 `backend.dns.podman:8080`；确认 `nw-backend` healthy |
| 静态资源 404 | 镜像内 `dist` 是否完整 | 重新构建前端镜像 |
| 14399 不通 | `podman port nw-frontend` 应为 `0.0.0.0:14399 -> 80/tcp`；云安全组；`iptables -t nat -L CNI-HOSTPORT-DNAT` | 放行安全组；重跑 `deploy.sh` 触发 DNAT 清理与修复 |
| 编排启动即失败 | `NW_*` 必填项是否缺失（`${VAR:?}`） | 补齐 `.env` 后重建 |

### 10.4 备份与恢复

| 数据 | 方式 | 频率 | 说明 |
| --- | --- | --- | --- |
| PostgreSQL | `pg_dump -Fc` | 每日 | 权威数据，必须备份 |
| MinIO | `mc mirror` 到备份桶 | 每日 | 知识库原文 |
| Manticore `nw_chunks` | 无需备份 | — | 可由切片重建（`ensureManticoreSchema` + `rebuildManticoreIndex`） |
| Manticore `nw_audit` | SQL 接口导出 | 按合规要求 | 审计唯一持久副本；退化重建会丢历史 |
| `.env` | 密码管理器 / 加密备份 | 变更时 | 含全部凭据与封存材料来源 |

```bash
podman exec nw-postgres pg_dump -U postgres -Fc postgres > nw-$(date +%F).dump
mc mirror --overwrite local/novelworkbench backup/novelworkbench
```

恢复顺序：停止后端 → `pg_restore` 恢复数据库 → `mc mirror` 恢复桶 → 启动后端（`AutoMigrate` 补齐表结构）→ 任务中心重试失败任务 → 登录验证项目、章节、知识库与通知。

### 10.5 容量与性能

| 资源 | 当前约束 | 扩容方向 |
| --- | --- | --- |
| 后端内存 | podman 编排 `mem_limit: 384m` | 大文档索引或高并发时提升到 768m 以上 |
| PostgreSQL 连接 | `max_open_conns=20`、`max_idle_conns=5`、`conn_max_lifetime_min=30` | 多实例时按实例下调 |
| Redis | `infra` profile 中 `maxmemory 256mb` + `allkeys-lru` | 只存黑名单与幂等键，容量需求低 |
| RabbitMQ | 单队列 `nw_doc_index` | 吞吐不足时增加消费同一队列的 worker 副本 |
| Manticore | 单表 `nw_chunks`（CJK ngram） | 分区/分片需改检索层 |
| 上传 | 后端按 `NW_APP_UPLOAD_MAX_MB=20` 校验，反代按 `NW_CLIENT_MAX_BODY_SIZE=20m` 拦截 | 两者必须同步调大，只改一处会出现反代 413 或后端拒绝 |
| 索引重连 | `consumeReconnectInterval = 5s` | 队列抖动时自动重连 |

### 10.6 日志与排障

| 日志 | 位置 | 用途 |
| --- | --- | --- |
| 后端结构化日志 | `podman logs nw-backend` / `docker compose logs backend` | zap production JSON 到 stdout；请求、错误、降级、worker |
| 前端 nginx | `podman logs nw-frontend` | 上游解析、静态资源、代理错误 |
| 编排日志 | `COMPOSE_LOG`（默认 `/var/log/novelworkbench-compose.log`） | 发布失败现场；含明文口令，禁止外传 |
| 审计日志 | Manticore `nw_audit` / 管理页 | 写操作与 AI 调用追溯；留存 `audit_retention_days`（默认 30 天），每日 `audit_purge_hour`（默认 3 点）清理 |
| 登录日志 | `login_logs` 表 / 管理页 | 登录安全 |
| 任务中心 | 管理页 | 索引任务状态与失败原因 |

`RequestIDMiddleware` 为每条请求分配 `request_id`（优先透传 `X-Request-ID`，否则 `NewULID(IDPrefixRequest)`），写入 gin context 与请求 context（后台链路复用同一 ID）；`LoggerMiddleware` 输出 `http_request`，字段 `request_id`、`method`、`path`、`status`、`latency_ms`。响应包络的 `trace_id` 与之一致，用户报错时给出该值即可串起 nginx 与后端日志。

### 10.7 变更操作

| 操作 | 做法 |
| --- | --- |
| 修改配置 | 改 `.env` 后重建容器（`docker compose up -d` 或 `bash deploy.sh`）；不要回写 `backend/configs/config.yaml`，它随镜像分发 |
| 轮换 `NW_JWT_SECRET` | 全部 JWT 失效 + 供应商 API Key 需在页面重填（见 4.3） |
| 变更中间件口令 | 同步更新中间件初始化变量与应用连接变量；RabbitMQ 需同时改 `NW_RABBITMQ_USER` / `NW_RABBITMQ_PASSWORD` / `NW_RABBITMQ_URL` |
| 引导管理员密码 | 仅在用户表为空时生效；已有数据时改配置不会重置密码，需走管理页重置 |
| 增加索引吞吐 | 新增消费同一队列的 worker 实例，前提是部署形态支持多副本 |

## 11. 存量数据自愈

启动过程自身消化历史残留，不需要运维手工清理：

| 场景 | 自愈动作 | 位置 |
| --- | --- | --- |
| 已下线的表与列 | `HasTable`/`HasColumn` 判定后 DROP（只删实际存在的对象） | `cmd/server/main.go` 迁移后段 |
| 模型生态重复数据 | 迁移前、唯一索引冲突重试前、迁移后各跑一次 `DedupeModelCatalogs`：收敛重复供应商、`(provider_ulid, model_name)` 重复模型，并迁移授权与默认标记 | `service/model_catalog_dedupe.go` |
| 审计表结构退化 | 关键过滤列被建成 `text`/`field` 时 `DROP TABLE` + 重建（`rebuildIfDegraded` 只认 `auditFilterCriticalColumnSet`，避免个别列误报导致误删历史） | `repo/audit_schema_repo.go` |
| 切片全文表旧结构 | `ensureManticoreSchema` 检测 `SHOW CREATE TABLE` 无 `ngram_len` 时重建，并返回 true 触发 `rebuildManticoreIndex` 一次性回灌 | `service/knowledge_manticore.go` |
| 知识库孤儿数据 | worker 启动时对账：删文档已不存在的切片行、Manticore 行与 MinIO 对象 | `service/knowledge_reconcile.go` |
| 内置资产下线 | 按显式清单删：提示词 `dropRetiredBuiltins`、菜单 `dropRetiredSeeds`（有子项时保留层级）、配置键 `chat_history_count` | `service/prompt_service.go`、`menu_service.go`、`setting_service.go` |
| 中断的工作流 | `RecoverInterrupted` 把 `running` 退回 `queued` 并重新调度 | `service/workflow_engine.go` |

只有审计表退化重建会丢历史（该表已无法筛选，重建是唯一修复手段），此时日志级别为 `Error` 并打印 `dropped_rows`；其余动作都是幂等删除或补齐，日志级别 `Warn` 表示失败但不阻断启动。Redis 残留键不需要清理：令牌黑名单与幂等记录都带 TTL。
