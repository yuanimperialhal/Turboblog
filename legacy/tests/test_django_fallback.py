import os
import socket
import sqlite3
import subprocess
import sys
import time
from pathlib import Path

import httpx


LEGACY = Path(__file__).resolve().parents[1]


def django_environment(sqlite_file, upload_dir):
    environment = os.environ.copy()
    environment["DJANGO_SETTINGS_MODULE"] = "turboblog.settings"
    environment["SQLITE_FILE"] = str(sqlite_file)
    environment["UPLOAD_DIR"] = str(upload_dir)
    environment["ADMIN_TOKEN"] = "fallback-test-token"
    environment["ADMIN_PASSWORD"] = "fallback-test-password"
    return environment


def run_command(arguments, environment):
    return subprocess.run(
        [sys.executable, *arguments],
        cwd=LEGACY,
        env=environment,
        text=True,
        capture_output=True,
        check=False,
    )


def test_fastapi_created_database_can_complete_django_fallback_chain(
    isolated_environment,
):
    from app.db.bootstrap import initialize_database
    from app.db.session import create_engine_for_path

    sqlite_file = isolated_environment["sqlite_file"]
    upload_dir = isolated_environment["upload_dir"]
    environment = django_environment(sqlite_file, upload_dir)

    engine = create_engine_for_path(sqlite_file)
    initialize_database(engine)
    engine.dispose()
    custom_site = ("保留的站点", "https://custom.example.test")
    with sqlite3.connect(sqlite_file) as connection:
        connection.execute(
            "UPDATE blog_sitesetting SET title=?, public_url=? WHERE id=1",
            custom_site,
        )
        (deleted_id,) = connection.execute(
            "SELECT id FROM blog_post WHERE slug='light-personal-blog'"
        ).fetchone()
        connection.execute("DELETE FROM blog_comment WHERE post_id=?", (deleted_id,))
        connection.execute("DELETE FROM blog_post WHERE id=?", (deleted_id,))
        remaining_post_ids = {
            row[0] for row in connection.execute("SELECT id FROM blog_post")
        }
    assert remaining_post_ids and deleted_id not in remaining_post_ids

    prepare = run_command(
        ["-m", "app.db.prepare_django_fallback"],
        environment,
    )
    assert prepare.returncode == 0, prepare.stderr

    migrate = run_command(
        ["manage.py", "migrate", "--noinput", "--fake-initial"],
        environment,
    )
    assert migrate.returncode == 0, migrate.stderr

    check = run_command(
        ["manage.py", "check"],
        environment,
    )
    assert check.returncode == 0, check.stderr

    with sqlite3.connect(sqlite_file) as connection:
        migration = connection.execute(
            "SELECT 1 FROM django_migrations "
            "WHERE app='blog' AND name='0001_initial'"
        ).fetchone()
        final_post_ids = {
            row[0] for row in connection.execute("SELECT id FROM blog_post")
        }
        final_site = connection.execute(
            "SELECT title, public_url FROM blog_sitesetting WHERE id=1"
        ).fetchone()
    assert migration == (1,)
    assert final_site == custom_site
    assert final_post_ids == remaining_post_ids

    with socket.socket() as probe:
        probe.bind(("127.0.0.1", 0))
        port = probe.getsockname()[1]
    server = subprocess.Popen(
        [
            sys.executable,
            "manage.py",
            "runserver",
            f"127.0.0.1:{port}",
            "--noreload",
        ],
        cwd=LEGACY,
        env=environment,
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    try:
        deadline = time.monotonic() + 15
        last_error = None
        while time.monotonic() < deadline:
            if server.poll() is not None:
                break
            try:
                health = httpx.get(
                    f"http://127.0.0.1:{port}/api/health",
                    timeout=1,
                )
                homepage = httpx.get(
                    f"http://127.0.0.1:{port}/",
                    timeout=1,
                )
                if health.status_code == 200 and homepage.status_code == 200:
                    assert health.json()["ok"] is True
                    return
            except httpx.HTTPError as error:
                last_error = error
            time.sleep(0.1)
        stdout, stderr = server.communicate(timeout=2)
        raise AssertionError(
            "Django fallback did not become ready: "
            f"{last_error}\nstdout={stdout}\nstderr={stderr}"
        )
    finally:
        if server.poll() is None:
            server.terminate()
            try:
                server.wait(timeout=5)
            except subprocess.TimeoutExpired:
                server.kill()
                server.wait(timeout=5)


def test_django_fallback_prepare_rejects_incompatible_database_before_migrate(
    isolated_environment,
):
    sqlite_file = isolated_environment["sqlite_file"]
    upload_dir = isolated_environment["upload_dir"]
    with sqlite3.connect(sqlite_file) as connection:
        connection.execute("CREATE TABLE blog_post (id TEXT PRIMARY KEY)")

    prepare = run_command(
        ["-m", "app.db.prepare_django_fallback"],
        django_environment(sqlite_file, upload_dir),
    )

    assert prepare.returncode != 0
    assert "required tables are missing" in prepare.stderr
    with sqlite3.connect(sqlite_file) as connection:
        migration_table = connection.execute(
            "SELECT 1 FROM sqlite_master "
            "WHERE type='table' AND name='django_migrations'"
        ).fetchone()
    assert migration_table is None
