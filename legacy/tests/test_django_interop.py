import os
import shutil
import sqlite3
import subprocess
import sys
from pathlib import Path

import pytest
from sqlalchemy import select


LEGACY = Path(__file__).resolve().parents[1]
ROOT = LEGACY.parent
REAL_DATABASE = ROOT / "backend" / "data" / "turbo-blog-django.sqlite"
REAL_UPLOAD_DIR = ROOT / "assets" / "uploads"


def django_environment(sqlite_file: Path, upload_dir: Path) -> dict[str, str]:
    assert sqlite_file.resolve() != REAL_DATABASE.resolve()
    assert upload_dir.resolve() != REAL_UPLOAD_DIR.resolve()
    environment = os.environ.copy()
    environment["DJANGO_SETTINGS_MODULE"] = "turboblog.settings"
    environment["SQLITE_FILE"] = str(sqlite_file)
    environment["UPLOAD_DIR"] = str(upload_dir)
    return environment


def run_django(
    sqlite_file: Path,
    upload_dir: Path,
    code: str,
) -> subprocess.CompletedProcess:
    environment = django_environment(sqlite_file, upload_dir)
    return subprocess.run(
        [
            sys.executable,
            "-c",
            "import django; django.setup(); " + code,
        ],
        cwd=LEGACY,
        env=environment,
        text=True,
        capture_output=True,
        check=False,
    )


@pytest.fixture(params=["unset", "blank"])
def no_credentials(isolated_environment, monkeypatch, request):
    for key in ("ADMIN_TOKEN", "ADMIN_PASSWORD"):
        if request.param == "blank":
            monkeypatch.setenv(key, "")
        else:
            monkeypatch.delenv(key)
    return isolated_environment


def test_fastapi_without_credentials_stays_locked(no_credentials):
    from fastapi.testclient import TestClient
    from app.main import create_app

    with TestClient(create_app()) as client:
        for token in ("dev-token", ""):
            auth = {"Authorization": "Bearer " + token}
            assert client.get("/api/auth/me", headers=auth).json() == {"authenticated": False}
            assert client.post("/api/auth/login", json={"token": token}).status_code == 401
        assert client.post("/api/auth/login", json={}).status_code == 401
        assert client.app.state.settings.admin_token == ""
        with sqlite3.connect(no_credentials["sqlite_file"]) as db:
            password_hash, = db.execute(
                "SELECT password_hash FROM blog_bloguser WHERE username='admin'"
            ).fetchone()
        assert password_hash.startswith("!")


@pytest.mark.parametrize("seed", [False, True])
def test_django_without_credentials_stays_locked(no_credentials, seed):
    result = run_django(
        no_credentials["sqlite_file"],
        no_credentials["upload_dir"],
        f"seed = {seed!r}\n" + """
from django.core.management import call_command
from django.test import Client
from django.conf import settings
from blog.models import BlogUser
call_command('migrate', interactive=False, verbosity=0)
if seed:
    call_command('seed_initial_data', verbosity=0)
client = Client()
for token in ('dev-token', ''):
    auth = client.get('/api/auth/me', HTTP_AUTHORIZATION='Bearer ' + token)
    assert auth.json() == {'authenticated': False}
    assert client.post('/api/auth/login', {'token': token}, content_type='application/json').status_code == 401
assert client.post('/api/auth/login', {}, content_type='application/json').status_code == 401
assert settings.ADMIN_TOKEN == ''
assert BlogUser.objects.get(username='admin').password_hash.startswith('!')
""",
    )
    assert result.returncode == 0, result.stderr


@pytest.mark.parametrize("credential", ["ADMIN_TOKEN", "ADMIN_PASSWORD"])
def test_configured_credential_survives_reopening(isolated_environment, monkeypatch, credential):
    monkeypatch.delenv("ADMIN_TOKEN")
    monkeypatch.delenv("ADMIN_PASSWORD")
    monkeypatch.setenv(credential, "configured-test-value")
    from fastapi.testclient import TestClient
    from app.main import create_app

    with TestClient(create_app()) as client:
        login = {"username": "admin", "password": "configured-test-value"}
        assert client.post("/api/auth/login", json=login).status_code == 200
        assert client.post("/api/auth/login", json={"token": ""}).status_code == 401

    # Reopening the same database with different seed credentials must not
    # reset the existing account, even across the two legacy implementations.
    monkeypatch.setenv("ADMIN_PASSWORD", "different-test-value")
    monkeypatch.delenv("ADMIN_TOKEN", raising=False)
    result = run_django(
        isolated_environment["sqlite_file"],
        isolated_environment["upload_dir"],
        """
from django.core.management import call_command
from django.test import Client
call_command('seed_initial_data', verbosity=0)
client = Client()
for value, expected in [('configured-test-value', 200), ('different-test-value', 401)]:
    login = {'username': 'admin', 'password': value}
    assert client.post('/api/auth/login', login, content_type='application/json').status_code == expected
""",
    )
    assert result.returncode == 0, result.stderr


def test_django_database_copy_is_read_without_rebuilding(tmp_path, isolated_environment):
    import hashlib

    from app.db.bootstrap import initialize_database
    from app.db.models import Post
    from app.db.session import create_engine_for_path

    # Build a genuine migrated Django database without depending on personal data.
    source = isolated_environment["sqlite_file"]
    result = run_django(
        source,
        isolated_environment["upload_dir"],
        "from django.core.management import call_command; "
        "call_command('migrate', interactive=False, verbosity=0); "
        "call_command('seed_initial_data', verbosity=0)",
    )
    assert result.returncode == 0, result.stderr
    expected_hash = hashlib.sha256(source.read_bytes()).digest()
    copy = tmp_path / "copied.sqlite"
    shutil.copy2(source, copy)
    assert hashlib.sha256(copy.read_bytes()).digest() == expected_hash

    def database_snapshot(path):
        with sqlite3.connect(path) as connection:
            ddl = tuple(
                connection.execute(
                    "SELECT type,name,tbl_name,sql FROM sqlite_master "
                    "WHERE (name LIKE 'blog_%' OR tbl_name LIKE 'blog_%') "
                    "AND type IN ('table','index') "
                    "ORDER BY type,name"
                )
            )
            tables = [
                row[0]
                for row in connection.execute(
                    "SELECT name FROM sqlite_master "
                    "WHERE type='table' AND name LIKE 'blog_%' ORDER BY name"
                )
            ]
            rows = {}
            primary_keys = {}
            for table in tables:
                rows[table] = connection.execute(
                    f'SELECT COUNT(*) FROM "{table}"'
                ).fetchone()[0]
                pk_columns = [
                    row[1]
                    for row in connection.execute(f'PRAGMA table_info("{table}")')
                    if row[5]
                ]
                primary_keys[table] = (
                    tuple(
                        connection.execute(
                            f'SELECT "{pk_columns[0]}" FROM "{table}" '
                            f'ORDER BY "{pk_columns[0]}"'
                        )
                    )
                    if len(pk_columns) == 1
                    else ()
                )
            return ddl, rows, primary_keys

    before = database_snapshot(copy)

    engine = create_engine_for_path(copy)
    initialize_database(engine)
    with engine.connect() as connection:
        assert connection.execute(select(Post)).first() is not None
        assert connection.exec_driver_sql("PRAGMA journal_mode").scalar_one().lower() == "wal"

    assert hashlib.sha256(source.read_bytes()).digest() == expected_hash
    assert database_snapshot(copy) == before


def test_fastapi_write_is_visible_to_django_orm(client, isolated_environment):
    response = client.post(
        "/api/posts",
        headers={"Authorization": "Bearer test-admin-token"},
        json={
            "title": "FastAPI 写入",
            "slug": "fastapi-to-django",
            "content": "互操作",
        },
    )
    assert response.status_code == 201

    result = run_django(
        isolated_environment["sqlite_file"],
        isolated_environment["upload_dir"],
        "from blog.models import Post; print(Post.objects.get(slug='fastapi-to-django').title)",
    )
    assert result.returncode == 0, result.stderr
    assert result.stdout.strip() == "FastAPI 写入"


def test_django_write_is_visible_to_fastapi(client, isolated_environment):
    result = run_django(
        isolated_environment["sqlite_file"],
        isolated_environment["upload_dir"],
        (
            "from blog.models import Post; "
            "from django.utils import timezone; "
            "now=timezone.now(); "
            "Post.objects.create(id='post_django_interop',title='Django 写入',"
            "slug='django-to-fastapi',excerpt='',content='互操作',tags=['测试'],"
            "status='published',created_at=now,updated_at=now,published_at=now)"
        ),
    )
    assert result.returncode == 0, result.stderr

    response = client.get("/api/posts/django-to-fastapi")
    assert response.status_code == 200
    assert response.json()["post"]["title"] == "Django 写入"


def test_new_password_hash_is_verified_by_django(tmp_path):
    from app.core.security import hash_password

    encoded = hash_password("cross-compatible")
    sqlite_file = tmp_path / "password-check.sqlite"
    upload_dir = tmp_path / "uploads"
    result = run_django(
        sqlite_file,
        upload_dir,
        (
            "from django.conf import settings; "
            "from django.contrib.auth.hashers import check_password; "
            "print(settings.DATABASES['default']['NAME']); "
            "print(settings.UPLOAD_DIR); "
            f"print(check_password('cross-compatible', {encoded!r}))"
        ),
    )
    assert result.returncode == 0, result.stderr
    assert result.stdout.splitlines() == [
        str(sqlite_file),
        str(upload_dir),
        "True",
    ]


def test_django_password_hash_is_verified_by_fastapi(tmp_path):
    from app.core.security import verify_password

    sqlite_file = tmp_path / "password-create.sqlite"
    upload_dir = tmp_path / "uploads"
    result = run_django(
        sqlite_file,
        upload_dir,
        (
            "from django.conf import settings; "
            "from django.contrib.auth.hashers import make_password; "
            "print(settings.DATABASES['default']['NAME']); "
            "print(settings.UPLOAD_DIR); "
            "print(make_password('django-created'))"
        ),
    )
    assert result.returncode == 0, result.stderr
    lines = result.stdout.splitlines()
    assert lines[:2] == [str(sqlite_file), str(upload_dir)]
    assert verify_password("django-created", lines[2])


def test_django_detail_has_the_shared_comment_count_contract(client, isolated_environment):
    result = run_django(
        isolated_environment["sqlite_file"],
        isolated_environment["upload_dir"],
        (
            "from django.test import Client; "
            "payload=Client().get('/api/posts/light-personal-blog').json()['post']; "
            "print(payload.get('commentCount'))"
        ),
    )
    assert result.returncode == 0, result.stderr
    assert result.stdout.strip() == "3"
