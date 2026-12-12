import uuid
from datetime import timedelta

from fastapi import APIRouter, Request
from sqlalchemy import select

from app.core.security import hash_password, sha256_token, verify_password
from app.db.models import BlogUser, Session
from app.services.common import (
    bearer_token,
    iso,
    is_admin,
    json_error,
    read_json,
    require_admin,
    utc_now_naive,
)


router = APIRouter()


@router.post("/api/auth/login")
async def auth_login(request: Request):
    try:
        body = await read_json(request)
    except ValueError as error:
        return json_error(str(error))
    with request.app.state.session_factory() as session:
        user = None
        username = str(body.get("username") or "")
        password = str(body.get("password") or "")
        token = str(body.get("token") or "")
        if username and password:
            candidate = session.scalar(select(BlogUser).where(BlogUser.username == username))
            if candidate and verify_password(password, candidate.password_hash):
                user = candidate
        if user is None and token and token == request.app.state.settings.admin_token:
            user = session.scalar(select(BlogUser).where(BlogUser.username == "admin"))
        if user is None:
            return json_error("Invalid admin token", 401)

        raw_token = uuid.uuid4().hex + uuid.uuid4().hex
        expires_at = utc_now_naive() + timedelta(days=7)
        session.add(
            Session(
                id=f"session_{uuid.uuid4()}",
                user_id=user.id,
                username=user.username,
                role=user.role,
                token_hash=sha256_token(raw_token),
                expires_at=expires_at,
            )
        )
        session.commit()
        return {
            "token": raw_token,
            "user": {"username": user.username, "role": user.role},
            "expiresAt": iso(expires_at),
        }


@router.get("/api/auth/me")
def auth_me(request: Request):
    with request.app.state.session_factory() as session:
        return {"authenticated": is_admin(request, session)}


@router.post("/api/auth/logout")
def auth_logout(request: Request):
    token = bearer_token(request)
    with request.app.state.session_factory() as session:
        if token:
            records = session.scalars(
                select(Session).where(Session.token_hash == sha256_token(token))
            ).all()
            for record in records:
                record.revoked_at = utc_now_naive()
            session.commit()
    return {"ok": True}


@router.post("/api/admin/users", status_code=201)
async def admin_users(request: Request):
    with request.app.state.session_factory() as session:
        denied = require_admin(request, session)
        if denied:
            return denied
        try:
            body = await read_json(request)
        except ValueError as error:
            return json_error(str(error))
        username = str(body.get("username") or "").strip()
        password = str(body.get("password") or "")
        if not username or len(password) < 8:
            return json_error(
                "Username is required and password must be at least 8 characters."
            )
        if session.scalar(select(BlogUser).where(BlogUser.username == username)):
            return json_error("User already exists", 409)
        role = body.get("role") if body.get("role") in {"reviewer", "author"} else "admin"
        user = BlogUser(
            id=f"user_{uuid.uuid4()}",
            username=username,
            password_hash=hash_password(password),
            role=role,
        )
        session.add(user)
        session.commit()
        return {"user": {"id": user.id, "username": user.username, "role": user.role}}
