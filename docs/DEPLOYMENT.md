# Turbo Blog 部署指南

以下命令默认从仓库根目录执行。`Dockerfile` 将 `frontend/` 的 Vue 3、Vite、TypeScript 静态产物和 `backend/` 的 Go 服务、迁移工具、公开示例及 HTTPS 证书打包。`agent/Dockerfile` 单独构建 Pi Agent。日常本机使用见[启动与登录](../README.md)，已有账号的密码重置见[账号恢复](PROJECT_GUIDE.md#账号恢复)。

## PostgreSQL 与 Pi 部署

首次使用时将 `backend/.env.example` 复制为 `backend/.env`，保留自己的现有配置。每个密钥使用不同的高强度随机值。新库先设置 `ADMIN_PASSWORD`。Pi 和 Go 共用 `AGENT_TOKEN`，Compose 必须提供该令牌。**有旧数据要导入时，请先按下一节迁移，不要先启动 Go。**

| 场景 | 配置 | 首次启动命令 |
| --- | --- | --- |
| 自带 PostgreSQL 17 与 pgvector | `DATABASE_URL` 留空，设置独立的长随机字母数字串 `POSTGRES_PASSWORD` | `docker compose --env-file backend/.env up --build -d` |
| 已有外部 PostgreSQL | 设置 `DATABASE_URL`，连接地址须从 Go 容器可达 | `docker compose --env-file backend/.env up --build -d --no-deps backend agent` |

内置数据库在私网 `db:5432`，库名和用户均为 `turbo`。密码仅在空数据卷初始化时生效。外部库请按服务商要求配置 TLS 和 URL 编码，使用向量检索前由有权限的账号在目标库执行 `CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public;`。未配置嵌入服务也能使用 PostgreSQL。显式数据库连接失败会停止启动，不会切换到 SQLite。

Compose 以 `--env-file` 读取配置，并按服务选择变量。主机同名环境变量优先。数据库密码和管理令牌不会传给 Pi，后端与 Pi 都不挂载配置文件。Pi 仅在内部端口 8090 监听，Go 以 `http://agent:8090/ask` 调用它，Pi 以 `http://backend:8080` 调用 Go 工具。唯一映射的服务是本机 `127.0.0.1:${PORT:-8080}`。调整端口后也要更新 `PUBLIC_URL`。不要把包含已展开密钥的 `docker compose config` 输出贴到日志中，检查配置用 `config --quiet`。

每个 Go 实例默认同时处理 4 个 `POST /api/ai/ask` 请求。可将 `AI_MAX_CONCURRENT` 设为正整数，留空或无效时使用默认值。本地检索、模型回答和 Pi 问答共用这些名额。满载时新问题不排队，服务返回 HTTP 429 和 `Retry-After: 1`，可在 1 秒后重试。

公网部署请通过 HTTPS 反向代理转发网页及公开 API，限制 `/internal/` 访问，保持数据库和 Pi 在私网。建议在反向代理为问答单独设置调用频率和请求超时，多实例部署时设置总并发上限，并在模型服务商处设置消费上限与告警。评论限流仅作用于评论。

## 从 SQLite 迁移到 PostgreSQL

1. 停止所有写服务。将 SQLite、同名 `-wal` 和 `-shm`（如有）及上传目录完整备份到独立位置。确认目标是空库并检查站点地址。
2. 如果已有外部库，在 `backend/.env` 填好目标 `DATABASE_URL`。从仓库根目录进入 `backend/`，读取备份副本运行以下命令。Windows 路径可以使用绝对路径。

```sh
cd backend
go run ./cmd/migrate -sqlite /path/to/backup/turbo-blog-django.sqlite
```

使用 Compose 自带库时改用以下命令。从仓库根目录运行，先把备份目录路径换成实际绝对路径。这里挂载备份的副本，方便 SQLite 读取 WAL。

```sh
docker compose --env-file backend/.env up -d --wait db
docker compose --env-file backend/.env run --build --rm --no-deps -v /path/to/backup:/import backend ./migrate -sqlite /import/turbo-blog-django.sqlite
```

3. 导入只读访问 SQLite，复制站点设置、用户及密码哈希、文章和评论。旧登录会话、限流和验证码不会迁移，需要重新登录。同一份数据重复执行会跳过，非空目标或已变更的源会被拒绝。不要通过删除原库来重试。
4. 图片文件单独恢复。直接运行 Go 时让 `UPLOAD_DIR` 指向已恢复的目录。Compose 中 `blog-data` 卷挂载到 `/data`，可在启动前从备份副本复制上传目录到空卷。例如备份的图片位于 `/path/to/backup/uploads` 时，执行以下命令。

```sh
docker compose --env-file backend/.env run --rm --no-deps -v /path/to/backup:/import:ro backend sh -ec 'test ! -e /data/uploads && cp -R /import/uploads /data/uploads'
```

5. 启动应用，检查 `/api/storage`、文章数、草稿可见性、图片、评论和登录。确认服务使用目标库后再开放写入。启用向量服务后，公开文章会在后台重新索引。

回退时先停服，备份 PostgreSQL 和当前上传目录，在独立终端中清空 `DATABASE_URL`、`AGENT_URL` 和向量配置，指定原 SQLite 与上传目录的备份副本，使用 Go 或[旧版 Python 服务](../legacy/README.md)。切换后在 PostgreSQL 新增的内容不会自动回写 SQLite，需要另行核对。Compose 停服可用 `docker compose --env-file backend/.env down`，请保留数据卷。日常备份需覆盖 PostgreSQL、上传目录和配置文件，密钥分开保管。

## Railway

`railway.json` 选择根目录 `Dockerfile`。前端构建阶段按 `package-lock.json` 执行 `npm ci` 和 `npm run build`，Go 构建阶段使用 `go.mod` 与 `go.sum`。运行阶段在 `/app/backend` 启动 `/app/backend/turbo-blog`，`Procfile` 也使用该镜像内路径。Go 监听 `0.0.0.0` 和平台提供的 `PORT`，默认端口为 8080，健康检查路径为 `/api/health`。部署时选仓库根目录，清除旧的 Python 启动命令覆盖项，配置下述持久卷和密钥后再启动单个实例。

使用 PostgreSQL 时在 Go 服务注入 `DATABASE_URL`。启用 Pi 时另建私有服务，构建根目录设为 `agent/`，按 `compose.yaml` 的变量分工注入密钥，设置实际私网地址和端口。Pi 配置 `AGENT_HOST`、`AGENT_PORT`、`GO_API_URL` 和模型参数，Go 配置含 `/ask` 的 `AGENT_URL`。两个服务的 `AGENT_TOKEN` 必须一致。Pi 健康检查为 `/health`。

本地验证镜像时，先在当前环境设置仅供测试的 `ADMIN_PASSWORD`，使用新的命名卷。以下命令在项目根目录运行。

```sh
docker build -t turbo-blog .
docker run --rm -p 127.0.0.1:8080:8080 -e ADMIN_PASSWORD -v turbo-blog-demo:/data turbo-blog
```

打开 <http://127.0.0.1:8080/api/health>。容器退出后命名卷仍保留，重复启动沿用已创建的账号和文章。

## 持久数据

在 Railway 创建持久卷，例如挂载到 `/data`，并设置：

```text
SQLITE_FILE=/data/turbo-blog-django.sqlite
UPLOAD_DIR=/data/uploads
```

使用 SQLite 时

1. 已有库：验证 `blog_*` 表、必需列和索引；不重建、不覆盖。
2. 空库会建立 Django 兼容表。容器中只使用 `backend/data/example.json` 三篇公开示例，原始 `backend/data/db.json`、上传目录、数据库和本地密钥不进入构建上下文。可通过 `SEED_DATA_FILE` 指向卷内自备种子。
3. 每个 SQLite 连接启用 foreign keys 与 busy timeout；初始化启用 WAL。

共享数据库时，一次只运行一个写后端。切换或升级前先停服，将 SQLite、同名 `-wal`、`-shm`（如有）及上传目录备份到独立位置。迁移原站时将备份复制到空的持久卷，分别确认数据库和上传目录路径。恢复时先停止写入，保留故障现场，使用另一份备份副本启动原版本。

## 生产环境变量

首次建库前在服务环境中配置强密码和对外站点地址。源码运行时默认读取 `backend/.env`。镜像中设置了 `ENV_FILE=""`，仅从运行环境接收配置。

```text
ADMIN_PASSWORD=<首次创建 admin 的高强度密码>
PUBLIC_URL=https://blog.example.com
SQLITE_FILE=/data/turbo-blog-django.sqlite
UPLOAD_DIR=/data/uploads
```

`PUBLIC_URL` 覆盖站点地址，用于订阅、站点地图和 robots，不修改数据库。可选的 `ADMIN_TOKEN` 拥有管理员权限。新库未设置密码时使用显式令牌作为初始密码，两者都为空时禁用初始密码登录。调整环境变量不会更改已有账号的密码。切换旧系统前检查旧账户和令牌，避免使用开发凭证。

默认按连接来源 IP 对评论限流。在反向代理后，不同访客可能共用代理的限额。仅当服务只能由可信代理访问，且代理会覆盖客户端传入的 `X-Forwarded-For` 时，才设置 `TRUST_PROXY=true`，让 Go 使用该头部中的首个 IP。

以下配置按需设置。使用外部模型时，问题、追问上下文与检索到的文章片段会发往模型服务。启用向量索引时公开文章会分段发送给嵌入服务，重排服务接收查询和候选片段。Pi 使用支持流式工具调用的聊天模型。`AI_API_URL` 优先于自动补齐 `/chat/completions` 的 `AI_API_BASE`。嵌入和重排分别填写完整端点，详见 `backend/.env.example`。

```text
JSON_BODY_LIMIT=8388608
IMAGE_UPLOAD_LIMIT=5242880
COMMENT_RATE_LIMIT_WINDOW_MS=60000
COMMENT_RATE_LIMIT_MAX=6
CAPTCHA_FAILURE_LIMIT=5
SENSITIVE_WORDS=spam,广告,博彩,辱骂
AI_PROVIDER=deepseek
AI_API_KEY=<模型密钥>
AI_API_BASE=https://api.deepseek.com
AI_MODEL=deepseek-chat
AI_TIMEOUT_SECONDS=20
AI_MAX_CONTEXT_CHARS=5000
```

## 发布前检查

```powershell
npm test
npm run smoke
git diff --check
```

启动测试容器后检查 `/api/health`、`/docs`、首页、文章、评论、上传、RSS、sitemap 和 robots。所有验证都应使用临时数据副本，避免在真实库上做发布测试。

涉及旧库兼容性时，另跑[旧版互操作测试](../legacy/README.md#旧版测试)。FastAPI 和 Django 的启动命令、配置和限制见[旧工程指南](../legacy/README.md)。
