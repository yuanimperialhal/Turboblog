from contextlib import closing
from pathlib import Path

import django
import pytest
from django.test import Client, override_settings


def test_archived_web_and_shared_art_have_separate_roots(isolated_environment):
    from app.core.config import ART_DIR, ROOT_DIR, WEB_DIR, Settings
    from turboblog import settings

    legacy = Path(__file__).resolve().parents[1]
    assert legacy.name == "legacy"
    assert settings.STATIC_ROOT_DIR == legacy / "web"
    assert settings.ART_DIR == legacy.parent / "frontend" / "public" / "art"
    assert ROOT_DIR == legacy.parent == settings.ROOT_DIR
    assert WEB_DIR == settings.STATIC_ROOT_DIR
    assert ART_DIR == settings.ART_DIR
    assert Settings.model_fields["seed_data_file"].default == settings.SEED_DATA_FILE
    assert Settings.model_fields["sqlite_file"].default == ROOT_DIR / "backend/data/turbo-blog-django.sqlite"
    assert Settings.model_fields["upload_dir"].default == ROOT_DIR / "assets/uploads"
    assert (settings.STATIC_ROOT_DIR / "index.html").is_file()
    assert (settings.ART_DIR / "train.webp").is_file()


@pytest.fixture
def legacy_site(isolated_environment, tmp_path, monkeypatch):
    monkeypatch.setenv("DJANGO_SETTINGS_MODULE", "turboblog.settings")
    django.setup()
    root = tmp_path / "legacy" / "web"
    art = tmp_path / "frontend" / "public" / "art"
    art.mkdir(parents=True)
    (art / "train.webp").write_bytes(b"frontend/public/art/train.webp")
    uploads = isolated_environment["upload_dir"]
    uploads.mkdir()
    for name in (
        "index.html", "script.js", "styles.css", "config.js", "assets/avatar-blue-anime.png",
        "frontend/src/main.ts", "backend/data/db.json",
        "assets/uploads/old.png", "private.txt", "other.png",
    ):
        file = root / name
        file.parent.mkdir(parents=True, exist_ok=True)
        file.write_bytes(name.encode())
    (uploads / "photo.webp").write_bytes(b"custom image")
    (uploads / "notes.txt").write_bytes(b"private")
    with override_settings(STATIC_ROOT_DIR=root, ART_DIR=art, UPLOAD_DIR=uploads, DEBUG=False, ALLOWED_HOSTS=["testserver"]):
        yield Client()


@pytest.mark.parametrize("path", ["/", "/index.html", "/editor", "/editor/中文-文章", "/post/test-1"])
def test_legacy_spa_links(legacy_site, path):
    with closing(legacy_site.get(path)) as response:
        assert response.status_code == 200
        assert b"".join(response.streaming_content) == b"index.html"


@pytest.mark.parametrize("path, expected", [
    ("/script.js", b"script.js"),
    ("/styles.css", b"styles.css"),
    ("/config.js", b"config.js"),
    ("/assets/avatar-blue-anime.png", b"assets/avatar-blue-anime.png"),
    ("/art/train.webp", b"frontend/public/art/train.webp"),
    ("/assets/uploads/photo.webp", b"custom image"),
])
def test_public_files_use_their_configured_roots(legacy_site, path, expected):
    with closing(legacy_site.get(path)) as response:
        assert response.status_code == 200
        assert b"".join(response.streaming_content) == expected


@pytest.mark.parametrize("path", [
    "/frontend/src/main.ts", "/backend/data/db.json", "/private.txt", "/other.png",
    "/frontend/public/art/train.webp", "/assets/uploads/old.png", "/assets/uploads/notes.txt",
    "/assets/uploads/../avatar-blue-anime.png", "/unknown",
])
def test_only_explicit_public_files_are_served(legacy_site, path):
    with closing(legacy_site.get(path)) as response:
        assert response.status_code == 404
