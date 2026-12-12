import re
from typing import Any

import httpx
from sqlalchemy import select
from sqlalchemy.orm import Session

from app.db.models import Post


def clean_ai_text(value: Any) -> str:
    text = re.sub(r"```[\s\S]*?```", " ", str(value or ""))
    text = re.sub(r"!\[[^\]]*\]\([^)]+\)", " ", text)
    text = re.sub(r"\[([^\]]+)\]\([^)]+\)", r"\1", text)
    text = re.sub(r"[#>*_`~-]+", " ", text)
    return re.sub(r"\s+", " ", text).strip()


def ai_terms(value: Any) -> list[str]:
    stop_words = {
        "一下", "这个", "那个", "什么", "怎么", "如何", "可以", "博客", "文章",
        "里面", "关于", "帮我", "告诉", "请问", "the", "and", "with", "from",
    }
    terms: list[str] = []
    for chunk in re.findall(r"[a-zA-Z0-9_+#.-]+|[\u4e00-\u9fff]+", str(value or "").lower()):
        if re.fullmatch(r"[\u4e00-\u9fff]+", chunk):
            if len(chunk) <= 2:
                terms.append(chunk)
            else:
                terms.append(chunk)
                terms.extend(chunk[index : index + 2] for index in range(len(chunk) - 1))
        elif len(chunk) >= 2:
            terms.append(chunk)
    return [term for term in dict.fromkeys(terms) if term not in stop_words]


def best_passages(post: Post, terms: list[str]) -> list[dict[str, Any]]:
    blocks: list[tuple[str, str, int]] = [
        ("标题", post.title, 6),
        ("摘要", post.excerpt, 4),
    ]
    for paragraph in re.split(r"(?:\n\s*){2,}|。|；|;|\n", clean_ai_text(post.content)):
        if len(paragraph.strip()) >= 12:
            blocks.append(("正文", paragraph.strip(), 1))
    matches = []
    for label, text, weight in blocks:
        score = sum(1 for term in terms if term in text.lower())
        if score:
            matches.append(
                {
                    "label": label,
                    "snippet": text[:180] + ("..." if len(text) > 180 else ""),
                    "score": score * weight,
                }
            )
    return sorted(matches, key=lambda item: item["score"], reverse=True)[:2]


def find_sources(session: Session, question: str) -> list[dict[str, Any]]:
    terms = ai_terms(question)
    sources = []
    posts = session.scalars(
        select(Post)
        .where(Post.status == "published")
        .order_by(Post.published_at.desc(), Post.created_at.desc())
    ).all()
    for post in posts:
        passages = best_passages(post, terms)
        if passages:
            sources.append(
                {
                    "title": post.title,
                    "slug": post.slug,
                    "url": f"/post/{post.slug}",
                    "excerpt": post.excerpt,
                    "score": sum(item["score"] for item in passages),
                    "passages": passages,
                }
            )
    return sorted(sources, key=lambda item: item["score"], reverse=True)[:3]


def public_sources(sources: list[dict[str, Any]]) -> list[dict[str, Any]]:
    return [
        {
            "title": item["title"],
            "slug": item["slug"],
            "url": item["url"],
            "excerpt": item["excerpt"],
            "passages": item["passages"],
        }
        for item in sources
    ]


def local_answer(sources: list[dict[str, Any]]) -> str:
    parts = [
        f"《{source['title']}》的{source['passages'][0]['label']}提到：{source['passages'][0]['snippet']}"
        for source in sources[:2]
    ]
    return "我从你的博客里找到了这些相关内容：\n\n" + "\n\n".join(parts)


def rag_messages(question: str, sources: list[dict[str, Any]], limit: int) -> list[dict[str, str]]:
    chunks = []
    used = 0
    for index, source in enumerate(sources, start=1):
        passages = "\n".join(
            f"- {item['label']}：{item['snippet']}" for item in source["passages"]
        )
        chunk = (
            f"[{index}] 标题：{source['title']}\n链接：{source['url']}\n"
            f"相关片段：\n{passages}"
        )
        if used + len(chunk) > limit:
            break
        chunks.append(chunk)
        used += len(chunk)
    return [
        {
            "role": "system",
            "content": (
                "你是 Turbo Blog 的博客知识问答助手。只能依据用户博客片段回答，"
                "不要编造博客里没有的信息。回答要简洁、中文。最后列出参考来源。"
            ),
        },
        {"role": "user", "content": f"问题：{question}\n\n可用博客片段：\n" + "\n\n".join(chunks)},
    ]


async def call_model(settings, question: str, sources: list[dict[str, Any]]) -> str:
    async with httpx.AsyncClient(timeout=settings.ai_timeout_seconds) as client:
        response = await client.post(
            settings.resolved_ai_url,
            headers={
                "Authorization": f"Bearer {settings.ai_api_key}",
                "Content-Type": "application/json",
            },
            json={
                "model": settings.resolved_ai_model,
                "messages": rag_messages(question, sources, settings.ai_max_context_chars),
                "temperature": 0.2,
                "max_tokens": 700,
            },
        )
        response.raise_for_status()
        data = response.json()
        answer = data["choices"][0]["message"]["content"]
        if not isinstance(answer, str) or not answer.strip():
            raise ValueError("invalid AI response")
        return answer.strip()
