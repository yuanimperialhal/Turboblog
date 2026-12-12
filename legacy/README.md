# Turbo Blog 旧工程

这里保留原生静态页面、FastAPI、Django 和旧测试，用于兼容验证或人工回退。日常使用请回到[新版启动与账号恢复](../README.md)。

**一次只运行一个写后端。** 默认情况下，旧版和新版共享仓库根目录的 `backend/data/turbo-blog-django.sqlite`、`backend/data/db.json` 和 `assets/uploads/`。代码归档没有迁移数据库。旧版仅支持 SQLite，不会自动同步新版 PostgreSQL 中的内容。

## 回退前准备

1. 停止新版和其他写服务。将 SQLite 文件、同名 `-wal` 和 `-shm`（如有）及上传目录备份到独立位置。验证时使用副本，通过 `SQLITE_FILE` 和 `UPLOAD_DIR` 指定绝对路径。
2. 已有库沿用原账号。首次建库请先在启动终端中设置 `ADMIN_PASSWORD`。若只配置了 `ADMIN_TOKEN`，新库会用它作为初始密码。两者都未设置时初始密码登录不可用，可用[新版账号工具](../README.md#忘记账号或密码)为同一 SQLite 库设置密码。旧服务不自动加载新版的 `backend/.env`。Django 的 `DJANGO_SECRET_KEY`、`DJANGO_DEBUG`、`ALLOWED_HOSTS` 仅用于回退环境。
3. 安装 [uv](https://docs.astral.sh/uv/) 和 Python 3.12。在仓库根目录执行以下命令。后续命令均从 `legacy/` 运行。

```sh
cd legacy
uv sync --frozen --group dev --group legacy
```

依赖版本由 `pyproject.toml` 和 `uv.lock` 固定。主依赖供 FastAPI 使用，`dev` 组提供 pytest，`legacy` 组提供 Django 和 Gunicorn。默认不安装可选组。

## FastAPI 回退

Windows 在已设置环境变量的终端执行 `.\start-fastapi.bat`。也可以直接运行以下命令。

```sh
uv run --frozen uvicorn app.main:app --host 127.0.0.1 --port 5173
```

访问[旧博客](http://127.0.0.1:5173)、[健康检查](http://127.0.0.1:5173/api/health)或 [API 文档](http://127.0.0.1:5173/docs)。启动时会校验已有表和索引，空库才导入站点、管理员、文章和评论。结构不兼容时拒绝启动。

仅在原有 FastAPI 部署环境需要恢复服务时，先确认数据卷、密钥和访问控制，再运行原服务命令。

```sh
uv sync --frozen
uv run --frozen uvicorn app.main:app --host 0.0.0.0 --port "$PORT"
```

## Django 本机回退

停止其他服务，在 Windows 上运行 `.\start-django.bat`，或按顺序执行以下命令。Django 开发服务器仅供本机使用。

```sh
uv sync --frozen --group legacy
uv run --frozen --group legacy python -m app.db.prepare_django_fallback
uv run --frozen --group legacy python manage.py migrate --noinput --fake-initial
uv run --frozen --group legacy python manage.py runserver 127.0.0.1:5173
```

`app.db.prepare_django_fallback` 先检查结构，仅初始化空库。`--fake-initial` 为已有表登记初始迁移。请勿反复导入种子，以免覆盖站点配置或恢复已删除的文章。

## 旧版测试

用临时数据库和上传目录测试，在 `legacy/` 运行。

```sh
uv run --frozen --group dev --group legacy pytest -q tests
uv run --frozen --group legacy python scripts/test_django_backend.py
uv lock --check
```

## 目录导航

| 路径 | 职责 |
| --- | --- |
| `web/index.html`、`config.js`、`script.js`、`styles.css` | Python 回退时的原生前端 |
| `app/main.py` | FastAPI 入口、启动/关闭、异常、静态与 SPA |
| `app/core/config.py` | Pydantic Settings 与环境变量 |
| `app/core/security.py` | Django PBKDF2 密码与 SHA-256 token |
| `app/db/models.py` | SQLAlchemy 2 对 Django 表的显式映射 |
| `app/db/session.py` | SQLite engine、foreign keys、busy timeout |
| `app/db/bootstrap.py` | 结构验证、建表、WAL、幂等 seed |
| `app/api/auth.py` | 登录、会话、用户 |
| `app/api/posts.py` | 文章 CRUD |
| `app/api/comments.py` | 验证码、评论、审核、限流 |
| `app/api/media.py` | base64/data URL 图片上传 |
| `app/api/site.py` | health、storage、site、AI、RSS、sitemap、robots |
| `app/services/ai.py` | 本地检索与异步 HTTPX 模型调用 |
| `blog/`、`turboblog/` | Django 回退 |
| `tests/` | FastAPI、结构、安全、互操作测试 |
| `web/assets/avatar-blue-anime.png` | 旧版头像。文章插画仍取自仓库根目录的 `frontend/public/art/` |
| `scripts/check-blog-ports.ps1` | Windows 旧启动脚本的端口检查 |
| `scripts/start-blog.bat`、`scripts/stop-blog.bat` | 兼容旧流程的 Vue 构建和 Go 启停脚本，需自行准备工具，不会启动 Pi |

旧版问答通过 HTTPX 请求可选模型，没有密钥或模型调用失败时返回本地检索结果。恢复新版时先按 Ctrl+C 停止旧服务，核对数据路径，再用[新版启动器](../README.md#一键启动并登录)。数据库切换详见[部署与迁移](../docs/DEPLOYMENT.md)。
