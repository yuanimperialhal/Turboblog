import base64
import hashlib
from datetime import datetime, timedelta, timezone

import httpx
import pytest
from sqlalchemy import select


ADMIN = {"Authorization": "Bearer test-admin-token"}


def captcha_answer(client):
    payload = client.get("/api/captcha").json()["captcha"]
    left, right = payload["question"].split("=")[0].split("+")
    return payload["id"], str(int(left) + int(right))


def login(client, **body):
    response = client.post("/api/auth/login", json=body)
    assert response.status_code == 200
    return response.json()["token"]


def create_post(client, *, status="published", slug="测试-文章"):
    response = client.post(
        "/api/posts",
        headers=ADMIN,
        json={
            "title": "测试文章",
            "slug": slug,
            "excerpt": "摘要",
            "content": "正文内容",
            "tags": ["测试"],
            "status": status,
        },
    )
    assert response.status_code == 201
    return response.json()["post"]


def test_health_storage_site_and_public_posts(client, isolated_environment):
    health = client.get("/api/health")
    storage = client.get("/api/storage")
    site = client.get("/api/site")
    posts = client.get("/api/posts")

    assert health.json() == {"ok": True, "service": "study-blog-api"}
    assert storage.json()["adapter"] == "sqlalchemy-sqlite"
    assert storage.json()["file"] == str(isolated_environment["sqlite_file"])
    assert site.json()["title"] == "Turbo Blog"
    assert len(posts.json()["posts"]) == 4
    assert "content" not in posts.json()["posts"][0]
    assert "commentCount" in posts.json()["posts"][0]


def test_errors_cors_options_and_body_limits(client):
    assert client.put("/api/health").json() == {"error": "Route not found"}
    assert client.get("/api/does-not-exist").json() == {"error": "Route not found"}

    malformed = client.post(
        "/api/auth/login",
        content=b"{",
        headers={"Content-Type": "application/json"},
    )
    wrong_shape = client.post("/api/auth/login", json=[])
    too_large = client.post(
        "/api/auth/login",
        content=b"{" + (b" " * 1024) + b"}",
        headers={"Content-Type": "application/json"},
    )
    options = client.options("/any/path")

    assert malformed.status_code == 400
    assert malformed.json() == {"error": "Invalid JSON body"}
    assert wrong_shape.status_code == 400
    assert wrong_shape.json() == {"error": "Invalid JSON body"}
    assert too_large.status_code == 400
    assert too_large.json() == {"error": "Body is too large"}
    assert options.status_code == 204
    assert options.headers["access-control-allow-origin"] == "*"
    assert options.headers["access-control-allow-methods"] == "GET,POST,PUT,DELETE,OPTIONS"
    assert options.headers["access-control-allow-headers"] == "Content-Type,Authorization"
    assert malformed.headers["access-control-allow-origin"] == "*"


def test_unhandled_error_is_json_and_keeps_fixed_cors(
    isolated_environment,
):
    from fastapi.testclient import TestClient

    from app.db.models import Base
    from app.db.session import create_engine_for_path
    from app.main import create_app

    engine = create_engine_for_path(isolated_environment["sqlite_file"])
    Base.metadata.create_all(engine)
    engine.dispose()

    with TestClient(create_app(), raise_server_exceptions=False) as error_client:
        response = error_client.get("/api/site")

    assert response.status_code == 500
    assert response.json() == {"error": "Internal server error"}
    assert response.headers["access-control-allow-origin"] == "*"
    assert (
        response.headers["access-control-allow-methods"]
        == "GET,POST,PUT,DELETE,OPTIONS"
    )
    assert (
        response.headers["access-control-allow-headers"]
        == "Content-Type,Authorization"
    )


def test_auth_password_sessions_roles_revoke_and_expire(client):
    invalid = client.post("/api/auth/login", json={"token": "wrong"})
    token = login(client, username="admin", password="test-admin-password")
    auth = {"Authorization": f"Bearer {token}"}

    assert invalid.status_code == 401
    assert invalid.json() == {"error": "Invalid admin token"}
    assert client.get("/api/auth/me", headers=auth).json() == {"authenticated": True}
    assert client.get("/api/auth/me", headers={"Authorization": token}).json() == {
        "authenticated": False
    }

    created = client.post(
        "/api/admin/users",
        headers=auth,
        json={"username": "reviewer", "password": "password8", "role": "reviewer"},
    )
    assert created.status_code == 201
    assert created.json()["user"]["role"] == "reviewer"
    assert client.post(
        "/api/admin/users",
        headers=auth,
        json={"username": "reviewer", "password": "password8"},
    ).status_code == 409

    reviewer = login(client, username="reviewer", password="password8")
    reviewer_headers = {"Authorization": f"Bearer {reviewer}"}
    assert client.post(
        "/api/posts", headers=reviewer_headers, json={"title": "reviewer 可写"}
    ).status_code == 201

    assert client.post("/api/auth/logout", headers=auth).json() == {"ok": True}
    assert client.get("/api/auth/me", headers=auth).json() == {"authenticated": False}

    expired = login(client, token="test-admin-token")
    with client.app.state.session_factory() as session:
        from app.core.security import sha256_token
        from app.db.models import Session

        record = session.scalar(select(Session).where(Session.token_hash == sha256_token(expired)))
        record.expires_at = datetime.now(timezone.utc).replace(tzinfo=None) - timedelta(seconds=1)
        session.commit()
    assert client.get(
        "/api/auth/me", headers={"Authorization": f"Bearer {expired}"}
    ).json() == {"authenticated": False}


def test_admin_validation_and_exact_unauthorized_error(client):
    unauthorized = client.post("/api/posts", json={"title": "no"})
    invalid_user = client.post(
        "/api/admin/users",
        headers=ADMIN,
        json={"username": "", "password": "short"},
    )

    assert unauthorized.status_code == 401
    assert unauthorized.json() == {
        "error": "Unauthorized. Set Authorization: Bearer <ADMIN_TOKEN>."
    }
    assert invalid_user.status_code == 400
    assert invalid_user.json() == {
        "error": "Username is required and password must be at least 8 characters."
    }


def test_duplicate_user_has_exact_conflict_response(client):
    payload = {
        "username": "duplicate-user",
        "password": "password8",
    }
    created = client.post("/api/admin/users", headers=ADMIN, json=payload)
    duplicate = client.post("/api/admin/users", headers=ADMIN, json=payload)

    assert created.status_code == 201
    assert (duplicate.status_code, duplicate.json()) == (
        409,
        {"error": "User already exists"},
    )


def test_too_short_ai_question_has_exact_bad_request_response(client):
    response = client.post("/api/ai/ask", json={"question": "?"})

    assert (response.status_code, response.json()) == (
        400,
        {"error": "Question is too short"},
    )


def test_missing_post_detail_has_exact_not_found_response(client):
    response = client.get("/api/posts/definitely-missing-post")

    assert (response.status_code, response.json()) == (
        404,
        {"error": "Post not found"},
    )


def test_drafts_chinese_slug_comments_and_update_defaults(client):
    published = create_post(client, slug="中文-路径")
    draft_response = client.put(
        f"/api/posts/{published['id']}",
        headers=ADMIN,
        json={
            "title": "草稿标题",
            "slug": "中文-路径",
            "excerpt": "仍有摘要",
            "content": "仍有正文",
            "status": "draft",
        },
    )
    old_published_at = draft_response.json()["post"]["publishedAt"]

    assert client.get("/api/posts/中文-路径").status_code == 404
    assert client.get("/api/posts/中文-路径", headers=ADMIN).status_code == 200

    republished = client.put(
        f"/api/posts/{published['id']}",
        headers=ADMIN,
        json={"title": "重新发布"},
    ).json()["post"]
    assert republished["status"] == "published"
    assert republished["excerpt"] == ""
    assert republished["content"] == ""
    assert republished["publishedAt"] == old_published_at

    with client.app.state.session_factory() as session:
        from app.db.models import Comment

        session.add(
            Comment(
                id="comment_hidden",
                post_id=published["id"],
                author="隐藏",
                content="待审核",
                created_at=datetime.now(timezone.utc).replace(tzinfo=None),
                approved=False,
                status="pending",
            )
        )
        session.commit()
    public_post = client.get("/api/posts/中文-路径").json()["post"]
    admin_post = client.get("/api/posts/中文-路径", headers=ADMIN).json()["post"]
    assert public_post["comments"] == []
    assert len(admin_post["comments"]) == 1


def test_captcha_is_consumed_before_validation_and_rate_limit(client):
    post = create_post(client, slug="comments")
    captcha_id, answer = captcha_answer(client)
    too_short = client.post(
        f"/api/posts/{post['slug']}/comments",
        json={"content": "x", "captchaId": captcha_id, "captchaAnswer": answer},
    )
    reused = client.post(
        f"/api/posts/{post['slug']}/comments",
        json={"content": "有效评论", "captchaId": captcha_id, "captchaAnswer": answer},
    )
    assert too_short.json() == {"error": "Comment is too short"}
    assert reused.json() == {"error": "Captcha verification failed"}

    captcha_id, answer = captcha_answer(client)
    sensitive = client.post(
        f"/api/posts/{post['slug']}/comments",
        json={"content": "这里有广告", "captchaId": captcha_id, "captchaAnswer": answer},
    )
    assert sensitive.json() == {"error": "Comment contains sensitive words"}

    for index in range(2):
        captcha_id, answer = captcha_answer(client)
        response = client.post(
            f"/api/posts/{post['slug']}/comments",
            json={
                "content": f"有效评论 {index}",
                "captchaId": captcha_id,
                "captchaAnswer": answer,
            },
        )
        assert response.status_code == 201
    captcha_id, answer = captcha_answer(client)
    limited = client.post(
        f"/api/posts/{post['slug']}/comments",
        json={"content": "第三条评论", "captchaId": captcha_id, "captchaAnswer": answer},
    )
    assert limited.status_code == 429
    assert limited.json() == {"error": "Too many comments. Please try again later."}


def test_captcha_becomes_unusable_at_failure_limit(client):
    captcha_id, answer = captcha_answer(client)

    first = client.post(
        "/api/posts/light-personal-blog/comments",
        json={
            "content": "有效评论",
            "captchaId": captcha_id,
            "captchaAnswer": "wrong-1",
        },
    )
    second = client.post(
        "/api/posts/light-personal-blog/comments",
        json={
            "content": "有效评论",
            "captchaId": captcha_id,
            "captchaAnswer": "wrong-2",
        },
    )
    after_limit = client.post(
        "/api/posts/light-personal-blog/comments",
        json={
            "content": "有效评论",
            "captchaId": captcha_id,
            "captchaAnswer": answer,
        },
    )

    assert first.json() == {"error": "Captcha verification failed"}
    assert second.json() == {"error": "Captcha verification failed"}
    assert after_limit.json() == {"error": "Captcha verification failed"}


def test_comment_review_and_post_delete_remove_comments(client):
    post = create_post(client, slug="review")
    captcha_id, answer = captcha_answer(client)
    comment = client.post(
        "/api/posts/review/comments",
        json={"content": "等待审核", "captchaId": captcha_id, "captchaAnswer": answer},
    ).json()["comment"]

    pending = client.get("/api/admin/comments", headers=ADMIN).json()["comments"]
    assert any(item["id"] == comment["id"] and item["postSlug"] == "review" for item in pending)
    approved = client.put(
        f"/api/admin/comments/{comment['id']}",
        headers=ADMIN,
        json={"status": "approved"},
    )
    unsupported = client.put(
        f"/api/admin/comments/{comment['id']}",
        headers=ADMIN,
        json={"status": "other"},
    )
    assert approved.json()["comment"]["approved"] is True
    assert unsupported.json() == {"error": "Unsupported comment status"}

    deleted_comment = client.delete(
        f"/api/admin/comments/{comment['id']}",
        headers=ADMIN,
    )
    assert deleted_comment.status_code == 200
    assert deleted_comment.json()["deletedComment"]["id"] == comment["id"]
    with client.app.state.session_factory() as session:
        from app.db.models import Comment

        assert session.get(Comment, comment["id"]) is None

        cascade_comment = Comment(
            id="comment_for_post_delete",
            post_id=post["id"],
            author="待级联",
            content="测试文章删除",
            created_at=datetime.now(timezone.utc).replace(tzinfo=None),
            approved=False,
            status="pending",
        )
        session.add(cascade_comment)
        session.commit()

    assert client.delete(f"/api/posts/{post['id']}", headers=ADMIN).status_code == 200
    with client.app.state.session_factory() as session:
        from app.db.models import Comment

        assert session.get(Comment, "comment_for_post_delete") is None


def test_upload_validation_and_temporary_destination(client, isolated_environment):
    png = b"\x89PNG\r\n\x1a\n" + b"valid"
    unauthorized = client.post(
        "/api/uploads",
        json={
            "name": "tiny.png",
            "type": "image/png",
            "data": base64.b64encode(png).decode(),
        },
    )
    assert unauthorized.status_code == 401
    assert unauthorized.json() == {
        "error": "Unauthorized. Set Authorization: Bearer <ADMIN_TOKEN>."
    }
    success = client.post(
        "/api/uploads",
        headers=ADMIN,
        json={
            "name": "tiny.png",
            "type": "image/png",
            "data": f"data:image/png;base64,{base64.b64encode(png).decode()}",
        },
    )
    assert success.status_code == 201
    target = isolated_environment["upload_dir"] / success.json()["image"]["filename"]
    assert target.read_bytes() == png

    assert client.post(
        "/api/uploads", headers=ADMIN, json={"type": "text/plain", "data": "eA=="}
    ).json() == {"error": "Only PNG, JPG, WEBP and GIF images are supported."}
    assert client.post(
        "/api/uploads", headers=ADMIN, json={"type": "image/png", "data": "%%%"}
    ).json() == {"error": "Invalid image data"}
    assert client.post(
        "/api/uploads",
        headers=ADMIN,
        json={"type": "image/png", "data": base64.b64encode(b"not png").decode()},
    ).json() == {"error": "Invalid image data"}
    assert client.post(
        "/api/uploads", headers=ADMIN, json={"type": "image/png", "data": ""}
    ).json() == {"error": "Image is empty or larger than the configured upload limit."}
    assert client.post(
        "/api/uploads",
        headers=ADMIN,
        json={"type": "image/png", "data": base64.b64encode(png * 8).decode()},
    ).json() == {"error": "Image is empty or larger than the configured upload limit."}


def test_ai_local_and_model_success_and_fallback(client, monkeypatch):
    no_source = client.post("/api/ai/ask", json={"question": "完全不存在的关键词xyzxyz"})
    local = client.post("/api/ai/ask", json={"question": "个人博客为什么要轻量"})
    assert no_source.status_code == 200
    assert no_source.json()["sources"] == []
    assert local.json()["mode"] == "local-search"
    assert local.json()["sources"]

    settings = client.app.state.settings
    settings.ai_api_key = "fake"
    settings.ai_api_url = "https://example.test/chat"
    settings.ai_model = "test-model"

    async def successful_post(self, *args, **kwargs):
        return httpx.Response(
            200,
            request=httpx.Request("POST", args[0]),
            json={"choices": [{"message": {"content": "模型回答"}}]},
        )

    monkeypatch.setattr(httpx.AsyncClient, "post", successful_post)
    modeled = client.post("/api/ai/ask", json={"question": "个人博客为什么要轻量"})
    assert modeled.json()["mode"] == "rag-model"
    assert modeled.json()["model"] == "test-model"
    assert modeled.json()["answer"] == "模型回答"

    async def failed_post(self, *args, **kwargs):
        raise httpx.TimeoutException("timeout")

    monkeypatch.setattr(httpx.AsyncClient, "post", failed_post)
    fallback = client.post("/api/ai/ask", json={"question": "个人博客为什么要轻量"})
    assert fallback.status_code == 200
    assert fallback.json()["mode"] == "local-search"
    assert "云端 AI 暂时不可用" in fallback.json()["answer"]


@pytest.mark.parametrize("failure", ["http", "non_2xx", "bad_json", "bad_structure"])
def test_ai_model_failures_all_fallback_to_local_200(client, monkeypatch, failure):
    settings = client.app.state.settings
    settings.ai_api_key = "fake"
    settings.ai_api_url = "https://example.test/chat"
    settings.ai_model = "test-model"

    async def failed_post(self, *args, **kwargs):
        if failure == "http":
            raise httpx.ConnectError("offline")
        if failure == "non_2xx":
            return httpx.Response(
                503,
                request=httpx.Request("POST", args[0]),
                text="unavailable",
            )
        if failure == "bad_json":
            return httpx.Response(
                200,
                request=httpx.Request("POST", args[0]),
                content=b"{",
            )
        return httpx.Response(
            200,
            request=httpx.Request("POST", args[0]),
            json={"unexpected": True},
        )

    monkeypatch.setattr(httpx.AsyncClient, "post", failed_post)
    response = client.post("/api/ai/ask", json={"question": "个人博客为什么要轻量"})

    assert response.status_code == 200
    assert response.json()["mode"] == "local-search"
    assert "云端 AI 暂时不可用" in response.json()["answer"]


def test_static_spa_feeds_and_sensitive_files_are_not_exposed(client, isolated_environment):
    from app.core.config import ART_DIR, WEB_DIR

    uploaded = isolated_environment["upload_dir"] / "visible.png"
    uploaded.parent.mkdir(parents=True)
    uploaded.write_bytes(b"png")

    assert client.get("/").status_code == 200
    assert client.get("/").content == (WEB_DIR / "index.html").read_bytes()
    assert client.get("/art/train.webp").content == (ART_DIR / "train.webp").read_bytes()
    assert client.get("/post/light-personal-blog").status_code == 200
    assert client.get("/editor/example").status_code == 200
    assert client.get("/another-client-route").status_code == 200
    assert client.get("/script.js").status_code == 200
    assert client.get("/styles.css").status_code == 200
    assert client.get("/assets/avatar-blue-anime.png").status_code == 200
    assert client.get("/assets/uploads/visible.png").content == b"png"
    assert client.get("/sitemap.xml").headers["content-type"].startswith("application/xml")
    assert client.get("/rss.xml").headers["content-type"].startswith("application/rss+xml")
    assert client.get("/robots.txt").status_code == 200
    assert client.get("/api/sitemap.xml").headers["content-type"].startswith(
        "application/xml"
    )
    assert client.get("/api/rss.xml").headers["content-type"].startswith(
        "application/rss+xml"
    )
    assert client.get("/api/robots.txt").status_code == 200
    assert client.get("/manage.py").status_code == 404
    assert client.get("/legacy/manage.py").status_code == 404
    assert client.get("/legacy/web/script.js").status_code == 404
    assert client.get("/backend/.env").status_code == 404
    assert client.get("/.env").status_code == 404
    assert client.get("/.git/config").status_code == 404
    assert client.get("/app/main").status_code == 404
    assert client.get("/backend/data").status_code == 404
    assert client.get("/backend/data/db.json").status_code == 404
    assert client.get("/backend/data/turbo-blog-django.sqlite").status_code == 404
    assert client.get("/missing.js").status_code == 404
    assert client.get("/docs").status_code == 200
    assert client.get("/openapi.json").status_code == 200
