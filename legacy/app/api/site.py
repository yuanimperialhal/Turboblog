from datetime import timezone
from email.utils import format_datetime
from xml.sax.saxutils import escape

import httpx
from fastapi import APIRouter, Request
from fastapi.responses import PlainTextResponse, Response
from sqlalchemy import select

from app.db.models import Post, SiteSetting
from app.services.ai import call_model, clean_ai_text, find_sources, local_answer, public_sources
from app.services.common import json_error, read_json


router = APIRouter()


def _site(session) -> SiteSetting:
    return session.get(SiteSetting, 1)


def _public_posts(session):
    return session.scalars(
        select(Post)
        .where(Post.status == "published")
        .order_by(Post.published_at.desc(), Post.created_at.desc())
    ).all()


@router.get("/api/health")
def health():
    return {"ok": True, "service": "study-blog-api"}


@router.get("/api/storage")
def storage(request: Request):
    return {
        "ok": True,
        "adapter": "sqlalchemy-sqlite",
        "file": str(request.app.state.settings.sqlite_file),
        "upgradeTargets": ["SQLite", "PostgreSQL"],
        "postgresReady": False,
    }


@router.get("/api/site")
def site(request: Request):
    with request.app.state.session_factory() as session:
        value = _site(session)
        return {
            "title": value.title,
            "description": value.description,
            "publicUrl": value.public_url,
        }


@router.post("/api/ai/ask")
async def ai_ask(request: Request):
    try:
        body = await read_json(request)
    except ValueError as error:
        return json_error(str(error))
    question = clean_ai_text(body.get("question"))[:300]
    if len(question) < 2:
        return json_error("Question is too short")
    with request.app.state.session_factory() as session:
        sources = find_sources(session, question)
    if not sources:
        return {
            "answer": (
                "我还没有在已发布博客里找到直接相关的内容。"
                "你可以换一个更具体的关键词，或者先写一篇相关博客让我学习。"
            ),
            "sources": [],
            "mode": "local-search",
        }
    answer = local_answer(sources)
    mode = "local-search"
    model = ""
    settings = request.app.state.settings
    if settings.ai_api_key and settings.resolved_ai_url and settings.resolved_ai_model:
        try:
            answer = await call_model(settings, question, sources)
            mode = "rag-model"
            model = settings.resolved_ai_model
        except (httpx.HTTPError, ValueError, KeyError, IndexError, TypeError):
            answer += "\n\n（云端 AI 暂时不可用，已先用本地检索结果回答。）"
    return {
        "answer": answer,
        "sources": public_sources(sources),
        "mode": mode,
        "model": model,
    }


def sitemap_response(request: Request):
    with request.app.state.session_factory() as session:
        site_setting = _site(session)
        public_url = site_setting.public_url.rstrip("/")
        post_urls = "".join(
            f"<url><loc>{escape(public_url + '/post/' + post.slug)}</loc>"
            f"<lastmod>{post.updated_at.replace(tzinfo=timezone.utc).isoformat().replace('+00:00', 'Z')}</lastmod></url>"
            for post in _public_posts(session)
        )
    xml = (
        '<?xml version="1.0" encoding="UTF-8"?>'
        '<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">'
        f"<url><loc>{escape(public_url)}</loc></url>{post_urls}</urlset>"
    )
    return Response(xml, media_type="application/xml")


def rss_response(request: Request):
    with request.app.state.session_factory() as session:
        site_setting = _site(session)
        public_url = site_setting.public_url.rstrip("/")
        items = "".join(
            "<item>"
            f"<title>{escape(post.title)}</title>"
            f"<link>{escape(public_url + '/post/' + post.slug)}</link>"
            f"<description>{escape(post.excerpt)}</description>"
            f"<pubDate>{format_datetime((post.published_at or post.created_at).replace(tzinfo=timezone.utc), usegmt=True)}</pubDate>"
            "</item>"
            for post in _public_posts(session)
        )
        xml = (
            '<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel>'
            f"<title>{escape(site_setting.title)}</title><link>{escape(public_url)}</link>"
            f"<description>{escape(site_setting.description)}</description>{items}</channel></rss>"
        )
    return Response(xml, media_type="application/rss+xml")


def robots_response(request: Request):
    with request.app.state.session_factory() as session:
        public_url = _site(session).public_url.rstrip("/")
    return PlainTextResponse(f"User-agent: *\nAllow: /\nSitemap: {public_url}/sitemap.xml\n")


router.add_api_route("/api/sitemap.xml", sitemap_response, methods=["GET"])
router.add_api_route("/sitemap.xml", sitemap_response, methods=["GET"])
router.add_api_route("/api/rss.xml", rss_response, methods=["GET"])
router.add_api_route("/rss.xml", rss_response, methods=["GET"])
router.add_api_route("/api/robots.txt", robots_response, methods=["GET"])
router.add_api_route("/robots.txt", robots_response, methods=["GET"])
