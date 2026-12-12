# Turbo Blog

在浏览器里用 Markdown 写个人博客。读者可以围绕文章追问，点开引用就能回到原文。

**Vue 3 + TypeScript · Go · SQLite / PostgreSQL**　默认使用本地检索，无需模型密钥。

[一键启动](#一键启动并登录) · [体验问答](#试着问一篇文章) · [本地开发](#本地开发) · [账号恢复](#忘记账号或密码) · [部署与迁移](docs/DEPLOYMENT.md)

[![Turbo Blog 首页，按技术、札记和生活浏览近期文章](docs/preview/home.jpg)](docs/preview/home.jpg)

| 分栏写作 | 知识问答 |
| --- | --- |
| [![《周末的低速时刻》的 Markdown 原稿与沿海列车插图预览](docs/preview/editor.jpg)](docs/preview/editor.jpg) | [![本地检索返回的文章摘录、引用编号与参考文章](docs/preview/ask.jpg)](docs/preview/ask.jpg) |
| 边写边看图文排版，草稿自动保存到本机。 | 从已发布文章中找答案，点击引用看原文。 |

以上是使用[示例数据](backend/data/example.json)运行博客时的截图，点击可放大。想读图里的三篇文章，可以[用独立的 SQLite 库试用](docs/PROJECT_GUIDE.md#用独立-sqlite-临时试用)。

## 试着问一篇文章

1. 在首页按关键词搜索，或从网格切到列表，打开任意一篇已发布的文章。
2. 点击 **问问这篇文章**，选择第一条建议问题，看看这篇文章讲了什么。
3. 点击「请举一个具体例子。」继续追问，再点引用编号或「参考文章」核对原文。想看看其他文章怎么说，把提问范围切到「全部文章」。

读者可以在文末留言，也可以通过 RSS 订阅更新。作者登录后能上传图片、保存草稿、发布文章和审核评论。

## 一键启动并登录

- **Windows** 双击 `scripts/Windows/start.bat`。不打开浏览器时运行 `.\scripts\Windows\start.bat --no-browser`。
- **Linux** 双击 `scripts/Linux/Turbo Blog.desktop`。不打开浏览器时运行 `bash scripts/Linux/start.sh --no-browser`。

1. 下载并解压仓库，联网运行对应的启动脚本。首次启动会准备依赖，构建前端并启动 Go 服务。缺少的工具经 SHA-256 校验后安装到 `.turbo/tools`。
2. 新建本地 SQLite 且未配置管理员凭据时，按提示设置密码。**新库用户名是 `admin`，已有库沿用原账号和密码。**
3. 浏览器会打开[编辑器登录页](http://127.0.0.1:8080/editor)。也可以直接访问[博客首页](http://127.0.0.1:8080/)试读。若端口不同，以窗口打印的地址为准。保持窗口开启，按 `Ctrl+C` 停服。

Linux 桌面若要求授权，请在项目根目录执行 `chmod +x 'scripts/Linux/Turbo Blog.desktop'`，再右键选择“允许启动”。也可直接运行 `bash scripts/Linux/start.sh`。

## 问答如何找到原文

默认用 SQLite 保存文章。读者提交问题后，Go 在选定范围内搜索已发布文章，返回相关片段和原文链接。草稿不参与问答。

- **向量检索**　使用 PostgreSQL、pgvector 和嵌入模型时，后台会把已发布的正文分段，生成向量。提问时按语义找回相关片段，还可开启重排。
- **检索增强生成（RAG）**　Go 可将问题和原文片段交给模型生成回答。启用 Pi Agent 后，助手还能调用只读工具补查文章。Go 会核对来源和引用编号，生成失败时返回检索结果。

可选配置见 [`backend/.env.example`](backend/.env.example)。实际配置写入 `backend/.env`，启动器会保留已有文件。请勿将 `backend/.env` 提交到仓库。

## 本地开发

准备好 Node.js 22.19+、npm 和 Go 1.25+ 后，在仓库根目录运行以下命令，无需在根目录执行 `npm install`。

| 命令 | 用途 |
| --- | --- |
| `npm start` | 启动并打开编辑器。无需自动打开浏览器时用 `npm start -- --no-browser` |
| `npm run build` | 构建 Vue 前端、Go 后端和 Pi 助手 |
| `npm test` | 运行前端、Go、Pi 和启动准备脚本的测试 |
| `npm run smoke` | 使用隔离数据运行博客和 Pi 的冒烟测试 |
| `npm run reset-password` | 查看账号或重置密码 |

## 忘记账号或密码

先停止博客，确认 `backend/.env` 和环境变量指向要恢复的数据库。修改 `ADMIN_PASSWORD` 不会重置已有密码。

| 系统 | 打开本地账号工具 |
| --- | --- |
| Windows | 双击 `scripts/Windows/reset-password.bat` |
| Linux | 双击 `scripts/Linux/Reset Password.desktop`。若桌面不允许启动，运行 `bash scripts/Linux/reset-password.sh` |

1. 查看账号列表。只想找回用户名时，记下账号后按 `Ctrl+C` 退出。
2. 要重置密码，输入目标用户名。直接回车默认选择 `admin`。核对账号后输入 `y` 确认。
3. 连续输入两次相同的新密码，至少 8 个字符。输入时屏幕不显示密码。成功后重新启动博客并登录。

重置会撤销该账号的登录会话。独立的管理员令牌 `ADMIN_TOKEN` 仍然有效。其他运行方式见[账号恢复说明](docs/PROJECT_GUIDE.md#账号恢复)。

## 项目与文档

| 目录 | 用途 |
| --- | --- |
| `frontend/`、`backend/`、`agent/` | Vite 前端项目、Go 服务和可选的 Pi 助手。见[开发与测试指南](docs/PROJECT_GUIDE.md) |
| `scripts/`、`tests/` | 跨平台启动与账号工具、构建脚本和项目契约测试 |
| `.github/` | [CI/CD、依赖审计、镜像发布与回滚](docs/CI_CD.md) |
| `docs/` | [Docker Compose 部署](docs/DEPLOYMENT.md) · [Railway 部署](docs/DEPLOYMENT.md#railway) · [页面设计稿](docs/design/imagegen/prompts.md) |
| `legacy/` | 旧版静态站、FastAPI 和 Django。见[旧工程与回退说明](legacy/README.md) |

本机未设置 `DATABASE_URL` 时，新旧工程默认共用 `backend/data/turbo-blog-django.sqlite` 和 `assets/uploads/`。**一次只运行一个写后端。** 若要迁入 PostgreSQL，请在启动新库前[先导入原数据](docs/DEPLOYMENT.md#从-sqlite-迁移到-postgresql)。
