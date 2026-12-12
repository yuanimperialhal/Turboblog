import json
import os
import re
import socket
import subprocess
import sys
from pathlib import Path


ROOT = Path(__file__).resolve().parents[1]


def read(name):
    return (ROOT / name).read_text(encoding="utf-8")


def test_root_commands_use_independent_locked_projects():
    project = json.loads(read("package.json"))
    assert project["private"] is True
    assert not {"dependencies", "devDependencies", "workspaces"}.intersection(project)
    for action in ("start", "build", "test", "smoke", "reset-password"):
        assert project["scripts"][action] == f"node scripts/project.mjs {action}"
    commands = read("scripts/project.mjs")
    assert "./launch.mjs" in commands and "./prepare.mjs" in commands
    assert "./cmd/reset-password" in commands
    assert "legacy/" not in commands
    for directory in ("frontend", "agent"):
        manifest = json.loads(read(f"{directory}/package.json"))
        lock = json.loads(read(f"{directory}/package-lock.json"))["packages"][""]
        assert lock["name"] == manifest["name"]
        for group in ("dependencies", "devDependencies"):
            assert lock[group] == manifest[group]
    rules = read(".gitignore").splitlines()
    for entry in ("/node_modules/", "backend/reset-password", "backend/reset-password.exe"):
        assert entry in rules


def test_archive_separates_python_and_original_static_site():
    for old in (
        "app", "blog", "turboblog", "manage.py", "uv.lock", ".python-version", "pyproject.toml",
        "start-fastapi.bat", "start-django.bat", "scripts/test_django_backend.py",
        "tests/test_django_fallback.py", "tests/test_api_contract.py", "tests/test_core_db.py",
    ):
        assert not (ROOT / old).exists(), old
        assert (ROOT / "legacy" / old).exists(), old
    for old in ("index.html", "script.js", "styles.css", "config.js", "assets/avatar-blue-anime.png"):
        assert not (ROOT / old).exists(), old
        assert (ROOT / "legacy/web" / old).is_file(), old
    for old in ("start-blog.bat", "stop-blog.bat", "scripts/check-blog-ports.ps1"):
        assert not (ROOT / old).exists(), old
        assert (ROOT / "legacy/scripts" / Path(old).name).is_file()
    for active in ("backend/go.mod", "backend/.env.example", "backend/data/example.json",
                   "assets/uploads/.gitkeep", "frontend/index.html", "agent/src/index.ts"):
        assert (ROOT / active).is_file(), active


def test_uv_project_and_removed_legacy_dependency_files():
    pyproject = read("legacy/pyproject.toml")

    assert read("legacy/.python-version") == "3.12\n"
    assert 'requires-python = ">=3.12,<3.13"' in pyproject
    assert "[dependency-groups]" in pyproject
    assert "dev = [" in pyproject
    assert "legacy = [" in pyproject
    assert "default-groups = []" in pyproject
    assert (ROOT / "legacy/uv.lock").is_file()
    assert not (ROOT / "requirements.txt").exists()
    assert not (ROOT / "runtime.txt").exists()


def test_archived_launcher_builds_vue_then_runs_go_and_checks_conflicts():
    launcher = read("legacy/scripts/start-blog.bat")
    assert r"..\.." in launcher
    assert launcher.index("call npm ci") < launcher.index("call npm run build")
    assert launcher.index("call npm run build") < launcher.index("go build")
    assert "./cmd/server" in launcher
    assert "8080" in launcher
    assert 'set "PORT=8080"' not in launcher
    assert "uvicorn" not in launcher
    for script in ("legacy/scripts/start-blog.bat", "legacy/start-fastapi.bat", "legacy/start-django.bat"):
        assert "check-blog-ports.ps1" in read(script)
        assert "stop-blog.bat" not in read(script)
    stop = read("legacy/scripts/stop-blog.bat").lower()
    assert r"..\.." in stop
    assert "taskkill" not in stop
    assert "localport" not in stop
    assert r"backend\bin\turbo-blog.exe" in stop
    assert ".path -eq" in stop


def test_explicit_python_fallback_launchers():
    fastapi = read("legacy/start-fastapi.bat")
    django = read("legacy/start-django.bat")

    assert "uv sync --frozen --group dev --group legacy" in fastapi
    assert "uv run --frozen uvicorn app.main:app --host 127.0.0.1 --port 5173" in fastapi
    assert (
        "uv run --frozen --group legacy python -m app.db.prepare_django_fallback"
        in django
    )
    assert (
        "uv run --frozen --group legacy python manage.py migrate "
        "--noinput --fake-initial"
        in django
    )
    assert "seed_initial_data" not in django
    assert "uv run --frozen --group legacy python manage.py runserver 127.0.0.1:5173" in django


def test_windows_launcher_refuses_occupied_port_before_build():
    if sys.platform != "win32":
        return
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        listener.listen()
        port = str(listener.getsockname()[1])
        result = subprocess.run(
            ["powershell", "-NoProfile", "-ExecutionPolicy", "Bypass",
             "-File", "legacy/scripts/check-blog-ports.ps1"],
            cwd=ROOT, env={**os.environ, "PORT": port},
            capture_output=True, timeout=15,
        )
        assert result.returncode != 0
        assert b"busy" in result.stderr


def test_railway_and_procfile_run_go_image():
    command = "/app/backend/turbo-blog"
    railway = json.loads(read("railway.json"))

    assert railway["build"]["builder"] == "DOCKERFILE"
    assert railway["deploy"]["startCommand"] == command
    assert railway["deploy"]["healthcheckPath"] == "/api/health"
    assert read("Procfile").strip() == f"web: {command}"


def test_docs_describe_default_and_fallback_without_phantom_directories():
    readme = read("README.md")
    for link in ("docs/DEPLOYMENT.md", "docs/PROJECT_GUIDE.md", "legacy/README.md"):
        assert link in readme and (ROOT / link).is_file()
    assert "reset-password" in readme
    current = readme + read("docs/DEPLOYMENT.md") + read("docs/PROJECT_GUIDE.md")
    for term in ("Vue", "Vite", "TypeScript", "Go", "frontend/", "backend/", "8080",
                 "PostgreSQL", "pgvector", "backend/.env", "agent/", "Pi", "DATABASE_URL"):
        assert term in current
    for filename in ("README.md", "docs/DEPLOYMENT.md", "docs/PROJECT_GUIDE.md", "legacy/README.md"):
        content = read(filename)
        assert "backend/legacy_node/" not in content
        assert "_legacy-static/" not in content
        assert "requirements.txt" not in content
        assert "runtime.txt" not in content
        assert "seed_initial_data" not in content
    archive = read("legacy/README.md")
    for term in ("FastAPI", "Django", "start-fastapi.bat", "start-django.bat", "uv",
                 "一次只运行一个写后端", "app.db.prepare_django_fallback", "--fake-initial",
                 "manage.py runserver 127.0.0.1:5173"):
        assert term in archive
    assert "manage.py runserver 0.0.0.0" not in archive


def test_release_build_includes_only_vue_go_and_seed():
    docker = read("Dockerfile")
    assert "npm ci" in docker and "npm run build" in docker
    assert "CGO_ENABLED=0 go build" in docker and "./cmd/server" in docker
    assert "/app/frontend/dist" in docker
    assert "backend/data/example.json" in docker
    assert "backend/data/db.json" not in docker
    assert "HOST=0.0.0.0" in docker
    assert "SQLITE_FILE=/data/" in docker and "UPLOAD_DIR=/data/" in docker
    assert "COPY . " not in docker
    for file in ("Dockerfile", "agent/Dockerfile", "compose.yaml"):
        content = read(file)
        assert "legacy/" not in content
        assert not re.search(r"(?im)^\s*(?:COPY|ADD)\s+.*(?:\.env|\.sqlite|\.key|\.pem)", content)
    assert ".env*" in read("agent/.dockerignore").splitlines()
    rules = read(".dockerignore").splitlines()
    assert rules[0] == "**"
    assert "!backend/data/example.json" in rules
    assert "!backend/internal/blog/schema.sql" in rules
    assert "!backend/internal/blog/postgres.sql" in rules
    assert "!backend/internal/rag/schema.sql" in rules
    for source in (ROOT / "backend").rglob("*.go"):
        if source.name.endswith("_test.go"):
            continue
        for sql in re.findall(r"^//go:embed (\S+\.sql)$", source.read_text(encoding="utf-8"), re.M):
            required = source.parent / sql
            assert required.is_file()
            assert "!" + required.relative_to(ROOT).as_posix() in rules
    assert "./cmd/migrate" in docker
    last_allow = max(i for i, rule in enumerate(rules) if rule.startswith("!"))
    for denied in ("**/.env*", "**/*.sqlite*", "**/*.pem", "**/*.key", "**/uploads/**"):
        assert denied in rules[last_allow + 1:]
    for pattern in (
        "frontend/package.json", "frontend/package-lock.json", "frontend/tsconfig.json",
        "frontend/vite.config.ts", "frontend/index.html", "frontend/src/**",
        "frontend/public/**", "frontend/tests/**", "backend/cmd/**/*.go",
        "backend/internal/**/*.go", "backend/go.mod", "backend/go.sum",
    ):
        assert "!" + pattern in rules
    assert all(
        rule == "!backend/data/example.json" or
        rule.startswith(("!frontend/", "!backend/cmd/", "!backend/internal/", "!backend/go."))
        for rule in rules if rule.startswith("!")
    )


def test_linux_build_inputs():
    packages = json.loads(read("frontend/package-lock.json"))["packages"]
    assert "node_modules/@rollup/rollup-linux-x64-gnu" in packages
    assert "node_modules/@esbuild/linux-x64" in packages
    for image in ("hero.webp", "cat.webp", "notes.webp", "tech.webp", "train.webp", "avatar.png"):
        assert (ROOT / "frontend/public/art" / image).is_file()


def test_public_seed_only_contains_demo_posts():
    seed = json.loads(read("backend/data/example.json"))
    assert set(seed) == {"site", "posts"}
    assert [post["slug"] for post in seed["posts"]] == [
        "light-personal-blog", "continuous-notes", "slow-weekend",
    ]
    assert all(post["status"] == "published" and not post.get("comments")
               for post in seed["posts"])
    assert "/art/train.webp" in seed["posts"][-1]["content"]


def test_compose_keeps_agent_and_pg_private():
    compose = read("compose.yaml")
    assert "pgvector/pgvector:pg17" in compose
    assert "service_healthy" in compose
    assert "http://agent:8090/ask" in compose and "http://backend:8080" in compose
    assert "RAG_MIN_SIMILARITY" in compose
    assert "--no-deps backend agent" in read("docs/DEPLOYMENT.md")
    assert "127.0.0.1:" in compose and compose.count("ports:") == 1
    assert "env_file:" not in compose
    agent = compose.split("\n  agent:\n", 1)[1].split("\nvolumes:", 1)[0]
    for secret in ("ADMIN_", "DATABASE_URL", "POSTGRES_", "EMBEDDING_", "RERANK_"):
        assert secret not in agent
    assert "AGENT_TOKEN" in agent and "AI_API_KEY" in agent
    assert "ENV_FILE" in agent


def test_smoke_services_disable_dotenv_and_use_isolated_data():
    assert ".env.*" in read(".gitignore")
    assert "!.env.example" in read(".gitignore")
    for script in ("scripts/smoke.mjs", "scripts/smoke-agent.mjs"):
        content = read(script)
        assert "ENV_FILE: ''" in content
        assert "DATABASE_URL:" in content
        assert "process.env.DATABASE_URL" not in content
        assert "mkdtemp(" in content
