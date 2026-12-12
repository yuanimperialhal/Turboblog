from datetime import datetime, timezone

from sqlalchemy import Boolean, CheckConstraint, DateTime, ForeignKey, Index, Integer, String, Text
from sqlalchemy.orm import DeclarativeBase, Mapped, mapped_column, relationship
from sqlalchemy.types import JSON


def utc_now_naive() -> datetime:
    return datetime.now(timezone.utc).replace(tzinfo=None)


class Base(DeclarativeBase):
    pass


class SiteSetting(Base):
    __tablename__ = "blog_sitesetting"

    id: Mapped[int] = mapped_column(Integer, primary_key=True, autoincrement=True)
    title: Mapped[str] = mapped_column(String(160), default="Turbo Blog")
    description: Mapped[str] = mapped_column(Text, default="记录代码、生活与灵感的个人博客。")
    public_url: Mapped[str] = mapped_column(String(200), default="http://localhost:5173")


class BlogUser(Base):
    __tablename__ = "blog_bloguser"

    id: Mapped[str] = mapped_column(String(80), primary_key=True)
    username: Mapped[str] = mapped_column(String(80), unique=True)
    password_hash: Mapped[str] = mapped_column(String(256))
    role: Mapped[str] = mapped_column(String(40), default="admin")
    created_at: Mapped[datetime] = mapped_column(DateTime, default=utc_now_naive)


class Session(Base):
    __tablename__ = "blog_session"
    __table_args__ = (Index("blog_session_token_hash_idx", "token_hash"),)

    id: Mapped[str] = mapped_column(String(80), primary_key=True)
    user_id: Mapped[str] = mapped_column(String(80), default="")
    username: Mapped[str] = mapped_column(String(80), default="admin")
    role: Mapped[str] = mapped_column(String(40), default="admin")
    token_hash: Mapped[str] = mapped_column(String(64))
    created_at: Mapped[datetime] = mapped_column(DateTime, default=utc_now_naive)
    expires_at: Mapped[datetime] = mapped_column(DateTime)
    revoked_at: Mapped[datetime | None] = mapped_column(DateTime, nullable=True)


class Post(Base):
    __tablename__ = "blog_post"
    __table_args__ = (CheckConstraint("JSON_VALID(tags)", name="blog_post_tags_valid"),)

    id: Mapped[str] = mapped_column(String(80), primary_key=True)
    title: Mapped[str] = mapped_column(String(240))
    slug: Mapped[str] = mapped_column(String(120), unique=True)
    excerpt: Mapped[str] = mapped_column(Text, default="")
    content: Mapped[str] = mapped_column(Text, default="")
    tags: Mapped[list] = mapped_column(JSON, default=list)
    status: Mapped[str] = mapped_column(String(20), default="published")
    created_at: Mapped[datetime] = mapped_column(DateTime)
    updated_at: Mapped[datetime] = mapped_column(DateTime)
    published_at: Mapped[datetime | None] = mapped_column(DateTime, nullable=True)

    comments: Mapped[list["Comment"]] = relationship(
        back_populates="post",
        order_by="Comment.created_at",
        passive_deletes=True,
    )


class Comment(Base):
    __tablename__ = "blog_comment"

    id: Mapped[str] = mapped_column(String(80), primary_key=True)
    author: Mapped[str] = mapped_column(String(40), default="匿名")
    content: Mapped[str] = mapped_column(Text)
    created_at: Mapped[datetime] = mapped_column(DateTime)
    approved: Mapped[bool] = mapped_column(Boolean, default=False)
    status: Mapped[str] = mapped_column(String(20), default="pending")
    reviewed_at: Mapped[datetime | None] = mapped_column(DateTime, nullable=True)
    post_id: Mapped[str] = mapped_column(
        String(80),
        ForeignKey("blog_post.id", ondelete="NO ACTION", onupdate="NO ACTION"),
    )

    post: Mapped[Post] = relationship(back_populates="comments")


class Captcha(Base):
    __tablename__ = "blog_captcha"

    id: Mapped[str] = mapped_column(String(80), primary_key=True)
    answer_hash: Mapped[str] = mapped_column(String(64))
    created_at: Mapped[datetime] = mapped_column(DateTime, default=utc_now_naive)
    expires_at: Mapped[datetime] = mapped_column(DateTime)
    used: Mapped[bool] = mapped_column(Boolean, default=False)
    failures: Mapped[int] = mapped_column(Integer, default=0)


class RateLimit(Base):
    __tablename__ = "blog_ratelimit"

    key: Mapped[str] = mapped_column(String(160), primary_key=True)
    count: Mapped[int] = mapped_column(Integer, default=0)
    expires_at: Mapped[datetime] = mapped_column(DateTime)
