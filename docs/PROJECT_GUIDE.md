# Turbo Blog 项目指南

工程由 `frontend/`（Vue 3、Vite、TypeScript）、`backend/`（Go、PostgreSQL 或 SQLite）和 `agent/`（Node.js、Pi Agent SDK）组成。本文路径和命令默认从仓库根目录开始。旧系统的运行说明见[旧工程指南](../legacy/README.md)。

## 请求流程

```text
浏览器
  -> Vue Router / frontend/src/views/
  -> frontend/src/api.ts
  -> /api/*
  -> backend/cmd/server/main.go
  -> backend/internal/blog/
  -> PostgreSQL 或 Django 兼容的 SQLite 表
```

开发时 Vite 监听 5173，`frontend/vite.config.ts` 用 `VITE_API_TARGET` 指向 Go（默认 `http://127.0.0.1:8080`）。生产时 Go 从 `DIST_DIR` 提供构建产物，`/assets/uploads/` 映射上传目录。浏览器刷新文章或编辑器深链时返回 SPA 入口，未知 `/api/*` 返回 JSON 404。

## 问答和索引

1. 前端请求 `POST /api/ai/ask`。Go 只检索已发布的当前文章，有 `slug` 时限制在该文章。追问可参考近期用户问题，浏览器传来的回答不能作为引用依据。
2. 配置 PostgreSQL、pgvector 和嵌入模型后，后台任务将公开正文分段并生成向量。召回时先检查版本、模型配置、维度和最低相似度，再按需重排。无向量命中或检索服务不可用时，Go 使用本地检索。
3. `AGENT_URL` 和 `AGENT_TOKEN` 都已设置时，Go 将问题和来源发给 Pi。Pi 通过 `POST /internal/tools` 使用只读工具检索知识、文章、正文、近期文章和分类，调用需独立的服务令牌。Pi 不直接访问数据库。Go 校验返回的来源与编号，成功模式为 `pi-agent`。未启用 Pi 时，可选择兼容的直接模型接口（`rag-model`）。生成失败时回到 `local-search`。
4. 游客和 SQLite 用户仅在浏览器保留历史。PostgreSQL 模式下，登录的作者和管理员可在问答页主动保存当前会话的文字副本，仅本人可以读取或删除。副本不参与文章索引，保存功能与问答请求所用的追问上下文相互独立。

## 目录导航

| 路径 | 职责 |
| --- | --- |
| `scripts/Windows/start.bat`、`scripts/Windows/start.ps1` | Windows 双击入口 |
| `scripts/Linux/Turbo Blog.desktop`、`scripts/Linux/start.sh` | Linux 桌面与 Bash 入口 |
| `scripts/bootstrap.ps1`、`scripts/bootstrap.sh` | 检查 Node.js、npm 和 Go，在缺失时下载并校验工具 |
| `scripts/prepare.mjs` | 加载配置、准备依赖、构建和新 SQLite 的密码引导 |
| `scripts/launch.mjs` | 检查端口、管理本次启动的进程、等待服务就绪并打开编辑器 |
| `frontend/src/main.ts`、`App.vue` | 路由与站点框架 |
| `frontend/src/views/`、`components/`、`composables/` | 页面、复用组件和交互逻辑 |
| `frontend/src/api.ts`、`types.ts` | HTTP 客户端和类型契约 |
| `frontend/public/art/`、`frontend/src/style.css` | 站点插图与样式 |
| `frontend/tests/` | Vitest 测试 |
| `backend/cmd/reset-password/` | 本地账号查询与密码重置 |
| `backend/cmd/server/main.go` | HTTP 服务和超时配置 |
| `backend/internal/blog/http.go`、`config.go` | 路由、错误处理、OpenAPI、环境变量 |
| `backend/internal/blog/db.go`、`schema.sql` | SQLite 初始化、兼容性校验、首次导入 |
| `backend/internal/blog/postgres.go`、`postgres.sql` | PostgreSQL 连接、校验和建表 |
| `backend/cmd/migrate/`、`backend/internal/blog/db_migrate.go` | 从只读 SQLite 快照导入持久数据 |
| `backend/internal/rag/` | 文章分块、异步嵌入、pgvector 召回、可选重排 |
| `agent/src/`、`backend/internal/blog/ai_tools.go` | Pi 工具调用与 Go 只读接口 |
| `scripts/smoke-agent.mjs` | 真实 Pi SDK 和 Go 进程，使用本机模拟模型 |
| `backend/internal/blog/auth.go`、`posts.go`、`ai.go`、`feeds.go` | 认证、文章、问答、订阅 |
| `scripts/smoke.mjs` | 隔离数据、启动实际 Go 程序测试前后端集成 |

界面原型与插画参考见[桌面端设计稿](design/imagegen/prompts.md)。

## 数据表

- `blog_sitesetting`
- `blog_bloguser`
- `blog_session`
- `blog_post`
- `blog_comment`
- `blog_captcha`
- `blog_ratelimit`

PostgreSQL 额外使用 `chat_sessions` 和 `chat_messages` 保存个人对话快照。启用向量服务后，`embedding_tasks` 记录文章版本及索引状态，`post_chunks` 存储片段和向量。

日期在 SQLite 中保持 Django 的 UTC naïve 文本习惯，API 输出 UTC ISO 8601 `Z`。bool 仍存 0/1；`tags` 仍是 JSON-valid TEXT；`blog_comment.post_id` 仍指向文章且数据库动作是 `NO ACTION`。删除文章时服务先删评论再删文章。

密码格式是 `pbkdf2_sha256$1000000$...`：FastAPI 能验证旧 Django 密码，新建用户也能由 Django 验证。session 只保存小写 SHA-256 token hash。

## API 地图

| 路由 | 主要方法 |
| --- | --- |
| `/api/health`、`/api/storage`、`/api/site` | GET |
| `/api/auth/login`、`/api/auth/logout` | POST |
| `/api/auth/me` | GET |
| `/api/admin/users` | POST |
| `/api/posts` | GET、POST |
| `/api/posts/{slug或id}` | GET、PUT、DELETE |
| `/api/posts/{slug或id}/comments` | POST |
| `/api/captcha` | GET |
| `/api/admin/comments` | GET |
| `/api/admin/comments/{id}` | PUT、DELETE |
| `/api/uploads`、`/api/ai/ask` | POST |
| `/api/chats`、`/api/chats/{id}` | PostgreSQL 作者或管理员登录会话专用，集合支持 GET、POST，单个副本支持 GET、DELETE |
| `/sitemap.xml`、`/rss.xml`、`/robots.txt` | GET |

`Authorization` 仅识别精确 `Bearer ` 前缀。Go 接受显式配置的 `ADMIN_TOKEN` 或未撤销、未过期的会话。创建用户要求管理员角色。`author` 和 `reviewer` 仍可管理内容。

## 本地工作流

已安装 Node.js 22.19+ 和 npm 时，可在根目录运行以下命令。无需在根目录执行 `npm install`。项目会查找系统中的 Go 1.25+ 或平台启动器已准备的 Go。缺少工具时先用[一键启动](../README.md#一键启动并登录)。

| 根目录命令 | 用途 |
| --- | --- |
| `npm start` | 启动博客并打开编辑器。运行 `npm start -- --no-browser` 时只打印地址 |
| `npm run build` | 按各自的锁文件准备前端和 Pi 依赖，构建 Vue、Pi 和 Go |
| `npm run reset-password` | 打开已有数据库的交互式账号工具 |
| `npm test` | 构建后运行前端、Pi、Go 和启动准备脚本测试 |
| `npm run smoke` | 构建后运行博客与 Pi 两套冒烟测试 |

### 一键启动

Windows 双击 `scripts/Windows/start.bat`，Linux 双击 `scripts/Linux/Turbo Blog.desktop` 或在项目根目录运行 `bash scripts/Linux/start.sh`。首次授权和登录步骤见 [README](../README.md#一键启动并登录)。在终端给批处理或 Bash 命令追加 `--no-browser` 可关闭自动打开网页，仍会打印登录地址。

1. 平台脚本优先复用 Node.js 22.19+、npm 和 Go 1.25+。缺少兼容工具时，脚本会验证下载包的 SHA-256 并解压到 `.turbo/tools`，仅为当前进程调整搜索路径。自动下载支持 x64 和 ARM64。Windows 需要 PowerShell 5.1 或更高版本。Linux 需要 Bash，建议备好 curl 或 wget、tar、gzip 和 sha256sum。
2. 启动器读取 `backend/.env`，预留 Go 和本地 Pi 所需端口。端口被占用时退出，原服务继续运行。若已打开过启动窗口，先在原窗口按 Ctrl+C，或修改 `PORT` 后再启动。
3. 按锁文件安装依赖，构建 Vue 和 Go。仅在启用本地 Pi 时准备 `agent/`。后续启动会检查变更并复用有效产物。Go 直接提供 `frontend/dist/`，无需单独启动 Vite。
4. 本地 Pi 使用 `AGENT_URL=http://127.0.0.1:8090/ask` 和独立的 `AGENT_TOKEN`。自定义端口时请同步修改 `AGENT_PORT` 和 `AGENT_URL`。本地 Pi 回调地址自动跟随 Go。远程 Pi 和外部 PostgreSQL 由用户单独部署。
5. 启动器检查本地 Pi 的 `/health`（如启用）、Go 的 `/api/health` 和 Vue 的 `/editor`，随后打开登录地址。按 Ctrl+C 可停止本次启动的服务。

### 账号恢复

使用[平台入口](../README.md#忘记账号或密码)或 `npm run reset-password`。已有 Go 环境时，也可从仓库根目录直接运行以下命令。

```sh
cd backend
go run ./cmd/reset-password
```

工具读取与新版 Go 服务相同的配置，只操作已存在的 SQLite 或 PostgreSQL 数据库。先核对数据库类型、账号和角色。用户名留空默认选择 `admin`，确认时输入 `y`，再按提示输入两次至少 8 个字符的新密码。密码输入不回显，不接受命令行密码或重定向输入。只查看账号时，在确认前按 Ctrl+C 退出。

成功后该账号的旧会话失效，其他账号不受影响。独立的 `ADMIN_TOKEN` 不会随密码变更。未看到预期账号时，请检查 `ENV_FILE`、`DATABASE_URL` 和 `SQLITE_FILE`，不要删除数据库或重新导入种子。使用 Compose 自带 PostgreSQL 时，主机工具需显式连接目标库，留空 `DATABASE_URL` 会选择本地 SQLite。

### 分开开发

先关闭一键启动的实例。按需打开各自的终端。每个终端都从仓库根目录开始。

| 服务 | 目录 | 准备 | 启动 |
| --- | --- | --- | --- |
| Go | `cd backend` | 自动下载模块 | `go run ./cmd/server` |
| Pi（可选） | `cd agent` | `npm ci` 后执行 `npm run build` | `npm start` |
| Vue | `cd frontend` | `npm ci` | `npm run dev` |

浏览器打开 <http://localhost:5173>。调整 Go 端口时同步设置 Vite 进程的 `VITE_API_TARGET`，手动启动 Pi 时同步设置 `GO_API_URL`。Go 默认提供[健康检查](http://127.0.0.1:8080/api/health)、[存储状态](http://127.0.0.1:8080/api/storage)和 [API 文档](http://127.0.0.1:8080/docs)。

### 用独立 SQLite 临时试用

在干净的 PowerShell 终端中进入项目根目录。示例使用独立的空配置文件、临时 SQLite 和三篇演示文章。

```powershell
if ($env:DATABASE_URL -or $env:AGENT_URL -or $env:AI_API_KEY) { throw '请先切换到未设置数据库和模型变量的终端' }
$demo = New-Item -ItemType Directory -Path (Join-Path $env:TEMP ([guid]::NewGuid().ToString()))
$env:ENV_FILE = (New-Item -ItemType File -Path (Join-Path $demo.FullName 'demo.env')).FullName
$env:SQLITE_FILE = Join-Path $demo.FullName 'demo.sqlite'
$env:UPLOAD_DIR = Join-Path $demo.FullName 'uploads'
$env:SEED_DATA_FILE = (Resolve-Path 'backend/data/example.json').Path
.\scripts\Windows\start.bat
```

在启动窗口按 Ctrl+C 停止，关闭该终端以免沿用演示环境变量。演示目录会保留，便于检查数据。

## 配置边界

Go 和 Pi 默认读取 `backend/.env`，进程变量优先。`ENV_FILE` 可以指定绝对路径，显式设为空值则禁用文件加载。一键启动时，启动器统一读取配置，再向各进程传递所需变量。`DATABASE_URL` 未设置时 Go 使用 SQLite。

新库的管理员密码优先取 `ADMIN_PASSWORD`，其次取 `ADMIN_TOKEN`。两者都未设置时，如果本地 SQLite 文件不存在，或库中没有以 `blog_` 开头的表，一键启动器会提示设置密码。该密码只传给本次 Go 进程，数据库保存密码哈希。无交互终端时请提前设置 `ADMIN_PASSWORD`。直接启动 Go 时，未提供凭据会禁用新库的初始密码登录。已有账号的密码不会被配置项覆盖。

向量服务设置 `EMBEDDING_API_URL`、`EMBEDDING_MODEL` 和实际维度。`RAG_CHUNK_SIZE` 与 `RAG_OVERLAP` 按字符计，重叠必须小于分段长度。`RAG_TOP_K` 控制召回数，`RAG_TOP_N` 控制保留数。`RAG_MIN_SIMILARITY` 默认为 0.35，范围为 0 到 1，按模型和文章集调整。更换嵌入模型、维度或分段方式时后台重新索引。

一键启动仅在缺少默认配置时复制 [`backend/.env.example`](../backend/.env.example)。直接启动 Go 或 Pi 时可预先复制模板，修改配置后重启相关服务。不要在 Vue、`VITE_*`、模板或版本库中存放密钥。

| 需要的功能 | 在 `backend/.env` 中填写 |
| --- | --- |
| 登录和写作 | 新库设置 `ADMIN_PASSWORD`，账号为 `admin`。已有库沿用原密码 |
| 已有 PostgreSQL | `DATABASE_URL` 填完整的 `postgresql://用户:密码@主机:端口/库名`，特殊字符需 URL 编码，远程地址按服务商要求启用 TLS |
| Compose 自带的 PostgreSQL 17 | 留空 `DATABASE_URL`，给 `POSTGRES_PASSWORD` 设置独立的长随机字母数字串 |
| Pi 模型问答 | 本机运行设置 `AGENT_URL=http://127.0.0.1:8090/ask`，`AGENT_TOKEN` 使用独立随机值。填 `AI_PROVIDER`、`AI_MODEL` 和 `AI_API_KEY`。自定义 OpenAI 兼容模型还需填 `AI_API_BASE` 或完整 `AI_API_URL`，要求支持流式工具调用 |
| pgvector 检索 | 填完整的 `EMBEDDING_API_URL`、`EMBEDDING_MODEL`、`EMBEDDING_DIMENSIONS` 及服务需要的 `EMBEDDING_API_KEY`。维度要与模型输出一致 |
| 可选重排 | 填完整的 `RERANK_API_URL`、`RERANK_MODEL` 和服务需要的 `RERANK_API_KEY` |

本机启动器会启动已配置的本地 Pi。若 `AGENT_URL` 指向远程 Pi，请先部署该服务，确保两端的 `AGENT_TOKEN` 一致，远端 `GO_API_URL` 能通过私网访问 Go 的内部工具接口。使用外部 PostgreSQL 时请先启动数据库并为新库设置 `ADMIN_PASSWORD`。连接失败时启动器会停止，不会切换到 SQLite。

Go 的相对路径从 `backend/` 解析。默认数据库为 `data/turbo-blog-django.sqlite`，上传目录为 `../assets/uploads/`，静态目录为 `../frontend/dist`。仅新库从 `data/db.json` 读取种子，已有库会校验表和索引。请求限制、反向代理和持久化配置见[部署指南](DEPLOYMENT.md)。

## 测试工作流

验证一键启动时，在项目根目录执行以下命令。集成测试会在临时目录构建项目，使用随机本机端口验证登录、重复启动、重启和停服。测试进程需要能直接运行 Node.js、npm 和 Go。在 Windows 上测试 Linux 入口还需要 Git Bash，可用 `GIT_BASH` 指定 `bash.exe` 路径。

```sh
node --test scripts/bootstrap.test.mjs scripts/prepare.test.mjs scripts/launch.test.mjs
```

平时在根目录运行 `npm test` 和 `npm run smoke`。分模块排查时也可分别执行以下命令。

```sh
cd frontend
npm ci
npm run test
npm run build
cd ../backend
go test ./...
cd ../agent
npm ci
npm test
cd ..
node scripts/smoke.mjs
node scripts/smoke-agent.mjs
```

`scripts/smoke-agent.mjs` 使用真实 Pi SDK 和本机模拟模型，默认使用临时 SQLite。要同时验证向量召回和重排，请安装 `psql`，仅为测试终端设置 `TEST_DATABASE_URL` 指向 `127.0.0.1` 上独立且已在 `public` 启用 vector 的测试库。直接运行 `node scripts/smoke-agent.mjs`，脚本使用随机 schema 并在结束时清理，不读取应用的 `DATABASE_URL`。

根目录的 `tests/` 检查项目布局和启动脚本。已安装 pytest 时可运行 `python -m pytest -q tests`。旧版互操作测试见[旧工程测试](../legacy/README.md#旧版测试)。测试和人工验证请使用临时数据库及上传目录。

## 修改入口

- 改网页时先在 `frontend/tests/` 写失败测试，再更新 `frontend/src/`。
- 改 Go 服务时先在 `backend/internal/blog/` 或 `backend/internal/rag/` 写失败测试，再更新实现和前端契约。
- 改表映射时同时核对 `backend/internal/blog/schema.sql`、`postgres.sql` 和旧版 `legacy/blog/models.py`、`legacy/app/db/models.py`。
- 改部署时同步核对 `Dockerfile`、`.dockerignore`、`railway.json`、`Procfile` 与 `tests/test_project_config.py`。

切换新旧工程前先停服并备份，一次只运行一个写后端。
