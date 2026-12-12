import random
import uuid
from datetime import timedelta

from fastapi import APIRouter, Request
from sqlalchemy import delete, select
from sqlalchemy.orm import selectinload

from app.db.models import Captcha, Comment, Post, RateLimit
from app.services.common import (
    captcha_hash,
    comment_to_dict,
    find_post,
    json_error,
    read_json,
    require_admin,
    utc_now_naive,
)


router = APIRouter()


def verify_captcha(session, settings, captcha_id, answer) -> bool:
    captcha = session.get(Captcha, captcha_id)
    now = utc_now_naive()
    if captcha is None or captcha.used or captcha.expires_at <= now:
        return False
    passed = captcha.answer_hash == captcha_hash(captcha.id, str(answer or "").strip())
    if passed:
        captcha.used = True
    else:
        captcha.failures += 1
        if captcha.failures >= settings.captcha_failure_limit:
            captcha.used = True
    session.commit()
    return passed


def rate_limited(session, settings, key: str) -> bool:
    now = utc_now_naive()
    session.execute(delete(RateLimit).where(RateLimit.expires_at <= now))
    bucket = session.get(RateLimit, key)
    if bucket is None:
        bucket = RateLimit(
            key=key,
            count=0,
            expires_at=now + timedelta(milliseconds=settings.comment_rate_limit_window_ms),
        )
        session.add(bucket)
    bucket.count += 1
    session.commit()
    return bucket.count > settings.comment_rate_limit_max


@router.get("/api/captcha")
def captcha(request: Request):
    left = random.randint(2, 9)
    right = random.randint(2, 9)
    captcha_id = f"captcha_{uuid.uuid4()}"
    now = utc_now_naive()
    with request.app.state.session_factory() as session:
        session.execute(delete(Captcha).where(Captcha.expires_at <= now))
        session.add(
            Captcha(
                id=captcha_id,
                answer_hash=captcha_hash(captcha_id, str(left + right)),
                expires_at=now + timedelta(minutes=10),
            )
        )
        session.commit()
    return {"captcha": {"id": captcha_id, "question": f"{left} + {right} = ?"}}


@router.post("/api/posts/{post_key}/comments", status_code=201)
async def post_comment(post_key: str, request: Request):
    with request.app.state.session_factory() as session:
        post = find_post(session, post_key)
        if post is None or post.status != "published":
            return json_error("Post not found", 404)
        try:
            body = await read_json(request)
        except ValueError as error:
            return json_error(str(error))
        settings = request.app.state.settings
        if not verify_captcha(session, settings, body.get("captchaId"), body.get("captchaAnswer")):
            return json_error("Captcha verification failed")
        content = str(body.get("content") or "").strip()
        author = str(body.get("author") or "匿名").strip()[:40] or "匿名"
        if len(content) < 2:
            return json_error("Comment is too short")
        lowered = f"{author}\n{content}".lower()
        if any(word in lowered for word in settings.sensitive_word_list):
            return json_error("Comment contains sensitive words")
        forwarded = request.headers.get("X-Forwarded-For")
        ip = forwarded.split(",")[0].strip() if forwarded else (request.client.host if request.client else "unknown")
        if rate_limited(session, settings, f"comment:{ip}"):
            return json_error("Too many comments. Please try again later.", 429)
        comment = Comment(
            id=f"comment_{uuid.uuid4()}",
            post_id=post.id,
            author=author,
            content=content[:2000],
            created_at=utc_now_naive(),
            approved=False,
            status="pending",
        )
        session.add(comment)
        session.commit()
        return {
            "comment": comment_to_dict(comment),
            "message": "评论已提交，等待审核后展示。",
        }


@router.get("/api/admin/comments")
def admin_comments(request: Request, status: str = "pending"):
    with request.app.state.session_factory() as session:
        denied = require_admin(request, session)
        if denied:
            return denied
        query = (
            select(Comment)
            .options(selectinload(Comment.post))
            .order_by(Comment.created_at.desc())
        )
        if status == "approved":
            query = query.where(Comment.approved.is_(True))
        elif status == "pending":
            query = query.where(Comment.approved.is_(False), Comment.status != "rejected")
        elif status == "rejected":
            query = query.where(Comment.status == "rejected")
        comments = session.scalars(query).all()
        return {"comments": [comment_to_dict(item, include_post=True) for item in comments]}


@router.put("/api/admin/comments/{comment_id}")
async def review_comment(comment_id: str, request: Request):
    with request.app.state.session_factory() as session:
        denied = require_admin(request, session)
        if denied:
            return denied
        comment = session.get(Comment, comment_id)
        if comment is None:
            return json_error("Route not found", 404)
        try:
            body = await read_json(request)
        except ValueError as error:
            return json_error(str(error))
        if body.get("status") == "approved":
            comment.approved = True
            comment.status = "approved"
        elif body.get("status") == "rejected":
            comment.approved = False
            comment.status = "rejected"
        else:
            return json_error("Unsupported comment status")
        comment.reviewed_at = utc_now_naive()
        session.commit()
        return {"comment": comment_to_dict(comment)}


@router.delete("/api/admin/comments/{comment_id}")
def delete_comment(comment_id: str, request: Request):
    with request.app.state.session_factory() as session:
        denied = require_admin(request, session)
        if denied:
            return denied
        comment = session.scalar(
            select(Comment).options(selectinload(Comment.post)).where(Comment.id == comment_id)
        )
        if comment is None:
            return json_error("Route not found", 404)
        deleted = {
            "id": comment.id,
            "postId": comment.post_id,
            "postSlug": comment.post.slug,
        }
        session.delete(comment)
        session.commit()
        return {"ok": True, "deletedComment": deleted}
