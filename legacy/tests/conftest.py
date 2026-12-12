import importlib
import os
import sys
from pathlib import Path

import pytest


LEGACY = Path(__file__).resolve().parents[1]
ROOT = LEGACY.parent
if str(LEGACY) not in sys.path:
    sys.path.insert(0, str(LEGACY))


@pytest.fixture
def isolated_environment(tmp_path, monkeypatch):
    monkeypatch.chdir(tmp_path)
    monkeypatch.setenv("NO_PROXY", "127.0.0.1,localhost")
    sqlite_file = tmp_path / "turbo-blog.sqlite"
    upload_dir = tmp_path / "uploads"
    monkeypatch.setenv("SQLITE_FILE", str(sqlite_file))
    monkeypatch.setenv("UPLOAD_DIR", str(upload_dir))
    monkeypatch.setenv("ADMIN_TOKEN", "test-admin-token")
    monkeypatch.setenv("ADMIN_PASSWORD", "test-admin-password")
    monkeypatch.setenv("COMMENT_RATE_LIMIT_MAX", "2")
    monkeypatch.setenv("CAPTCHA_FAILURE_LIMIT", "2")
    monkeypatch.setenv("JSON_BODY_LIMIT", "1024")
    monkeypatch.setenv("IMAGE_UPLOAD_LIMIT", "32")
    monkeypatch.setenv("AI_PROVIDER", "local")
    monkeypatch.setenv("AI_API_KEY", "")
    monkeypatch.setenv("AI_API_URL", "")
    monkeypatch.setenv("AI_MODEL", "")
    monkeypatch.setenv("SEED_DATA_FILE", str(ROOT / "backend" / "data" / "db.json"))

    for name in tuple(sys.modules):
        if name == "app" or name.startswith("app."):
            sys.modules.pop(name)
    importlib.invalidate_caches()
    return {"sqlite_file": sqlite_file, "upload_dir": upload_dir}


@pytest.fixture
def client(isolated_environment):
    from fastapi.testclient import TestClient

    from app.main import create_app

    with TestClient(create_app()) as test_client:
        yield test_client
