import json
import re
from datetime import datetime, timezone
from hashlib import sha256
from typing import Any

from fastapi import Request
from fastapi.responses import JSONResponse
from sqlalchemy import or_, select
from sqlalchemy.orm import Session as OrmSession

from app.core.security import sha256_token
from app.db.models import Comment, Post, Session


def utc_now_naive() -> datetime:
    return datetime.now(timezone.utc).replace(tzinfo=None)


def iso(value: datetime | None) -> str | None:
    if value is None:
        return None
    if value.tzinfo is None:
        value = value.replace(tzinfo=timezone.utc)
    return value.astimezone(timezone.utc).isoformat().replace("+00:00", "Z")


def json_error(message: str, status: int = 400) -> JSONResponse:
    return JSONResponse({"error": message}, status_code=status)


async def read_json(request: Request) -> dict[str, Any]:
    raw = await request.body()
    if len(raw) > request.app.state.settings.json_body_limit:
        raise ValueError("Body is too large")
    if not raw:
        return {}
    try:
        value = json.loads(raw.decode("utf-8"))
    except (UnicodeDecodeError, json.JSONDecodeError) as error:
        raise ValueError("Invalid JSON body") from error
    if not isinstance(value, dict):
        raise ValueError("Invalid JSON body")
    return value


def bearer_token(request: Request) -> str:
    header = request.headers.get("Authorization", "")
    return header[7:].strip() if header.startswith("Bearer ") else ""


def is_admin(request: Request, session: OrmSession) -> bool:
    token = bearer_token(request)
    if token and token == request.app.state.settings.admin_token:
        return True
    if not token:
        return False
    now = utc_now_naive()
    record = session.scalar(
        select(Session).where(
            Session.token_hash == sha256_token(token),
            Session.revoked_at.is_(None),
            Session.expires_at > now,
        )
    )
    return record is not None


def require_admin(request: Request, session: OrmSession) -> JSONResponse | None:
    if is_admin(request, session):
        return None
    return json_error(
        "Unauthorized. Set Authorization: Bearer <ADMIN_TOKEN>.",
        401,
    )


def normalize_slug(value: Any) -> str:
    slug = re.sub(r"[^a-z0-9\u4e00-\u9fa5]+", "-", str(value or "").strip().lower())
    return slug.strip("-")[:80]


def make_slug(value: Any, fallback: Any) -> str:
    return normalize_slug(value) or f"post-{fallback}"


def find_post(session: OrmSession, key: str) -> Post | None:
    return session.scalar(select(Post).where(or_(Post.slug == key, Post.id == key)))


def comment_to_dict(comment: Comment, include_post: bool = False) -> dict[str, Any]:
    data = {
        "id": comment.id,
        "author": comment.author,
        "content": comment.content,
        "createdAt": iso(comment.created_at),
        "approved": bool(comment.approved),
        "status": comment.status,
        "reviewedAt": iso(comment.reviewed_at),
    }
    if include_post:
        data.update(
            {
                "postId": comment.post_id,
                "postSlug": comment.post.slug,
                "postTitle": comment.post.title,
            }
        )
    return data


def post_summary(post: Post, include_draft: bool = False) -> dict[str, Any] | None:
    if not include_draft and post.status != "published":
        return None
    public_count = sum(1 for comment in post.comments if comment.approved)
    return {
        "id": post.id,
        "title": post.title,
        "slug": post.slug,
        "excerpt": post.excerpt,
        "tags": post.tags or [],
        "status": post.status,
        "createdAt": iso(post.created_at),
        "updatedAt": iso(post.updated_at),
        "publishedAt": iso(post.published_at),
        "commentCount": public_count,
    }


def post_to_dict(post: Post, public_only: bool = True) -> dict[str, Any]:
    summary = post_summary(post, include_draft=True)
    comments = [
        comment_to_dict(comment)
        for comment in post.comments
        if not public_only or comment.approved
    ]
    return {**summary, "content": post.content, "comments": comments}


def captcha_hash(captcha_id: str, answer: str) -> str:
    return sha256(f"{captcha_id}:{answer}".encode("utf-8")).hexdigest()
