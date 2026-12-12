import uuid

from fastapi import APIRouter, Request
from sqlalchemy import delete, select
from sqlalchemy.exc import IntegrityError
from sqlalchemy.orm import selectinload

from app.db.models import Comment, Post
from app.services.common import (
    find_post,
    is_admin,
    json_error,
    make_slug,
    post_summary,
    post_to_dict,
    read_json,
    require_admin,
    utc_now_naive,
)


router = APIRouter()


def _query_post(session, key: str):
    return session.scalar(
        select(Post)
        .options(selectinload(Post.comments))
        .where((Post.slug == key) | (Post.id == key))
    )


@router.get("/api/posts")
def list_posts(request: Request, q: str = "", status: str = "published"):
    with request.app.state.session_factory() as session:
        admin = is_admin(request, session)
        include_draft = admin and status == "all"
        posts = session.scalars(
            select(Post)
            .options(selectinload(Post.comments))
            .order_by(Post.published_at.desc(), Post.created_at.desc())
        ).all()
        result = []
        for post in posts:
            item = post_summary(post, include_draft)
            if item is None:
                continue
            search_text = " ".join(
                [post.title, post.slug, post.excerpt, post.content, " ".join(post.tags or [])]
            ).lower()
            if q.lower() and q.lower() not in search_text:
                continue
            result.append(item)
        return {"posts": result}


@router.post("/api/posts", status_code=201)
async def create_post(request: Request):
    with request.app.state.session_factory() as session:
        denied = require_admin(request, session)
        if denied:
            return denied
        try:
            body = await read_json(request)
        except ValueError as error:
            return json_error(str(error))
        now = utc_now_naive()
        status = "draft" if body.get("status") == "draft" else "published"
        post = Post(
            id=f"post_{uuid.uuid4()}",
            title=str(body.get("title") or "未命名文章").strip(),
            slug=make_slug(body.get("slug") or body.get("title"), int(now.timestamp())),
            excerpt=str(body.get("excerpt") or "").strip(),
            content=str(body.get("content") or "").strip(),
            tags=[str(tag) for tag in body.get("tags", []) if str(tag).strip()],
            status=status,
            created_at=now,
            updated_at=now,
            published_at=None if status == "draft" else now,
        )
        session.add(post)
        try:
            session.commit()
        except IntegrityError:
            session.rollback()
            return json_error("Post already exists", 409)
        post.comments = []
        return {"post": post_to_dict(post, public_only=False)}


@router.get("/api/posts/{post_key}")
def get_post(post_key: str, request: Request):
    with request.app.state.session_factory() as session:
        admin = is_admin(request, session)
        post = _query_post(session, post_key)
        if post is None or (post.status != "published" and not admin):
            return json_error("Post not found", 404)
        return {"post": post_to_dict(post, public_only=not admin)}


@router.put("/api/posts/{post_key}")
async def update_post(post_key: str, request: Request):
    with request.app.state.session_factory() as session:
        post = _query_post(session, post_key)
        if post is None:
            return json_error("Post not found", 404)
        denied = require_admin(request, session)
        if denied:
            return denied
        try:
            body = await read_json(request)
        except ValueError as error:
            return json_error(str(error))
        status = "draft" if body.get("status") == "draft" else "published"
        post.title = str(body.get("title") or post.title).strip()
        post.slug = make_slug(body.get("slug") or post.slug or post.title, post.id)
        post.excerpt = str(body.get("excerpt") or "").strip()
        post.content = str(body.get("content") or "").strip()
        post.tags = [str(tag) for tag in body.get("tags", post.tags or []) if str(tag).strip()]
        post.status = status
        post.updated_at = utc_now_naive()
        if status == "published" and post.published_at is None:
            post.published_at = post.updated_at
        try:
            session.commit()
        except IntegrityError:
            session.rollback()
            return json_error("Post already exists", 409)
        return {"post": post_to_dict(post, public_only=False)}


@router.delete("/api/posts/{post_key}")
def delete_post(post_key: str, request: Request):
    with request.app.state.session_factory() as session:
        post = find_post(session, post_key)
        if post is None:
            return json_error("Post not found", 404)
        denied = require_admin(request, session)
        if denied:
            return denied
        deleted_post = {"id": post.id, "slug": post.slug, "title": post.title}
        session.execute(delete(Comment).where(Comment.post_id == post.id))
        session.delete(post)
        session.commit()
        return {"ok": True, "deletedPost": deleted_post}
