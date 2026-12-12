import json
from datetime import datetime, timezone
from pathlib import Path

from sqlalchemy import Engine, inspect, select
from sqlalchemy.orm import Session

from app.core.config import get_settings
from app.core.security import hash_password
from app.db.models import Base, BlogUser, Comment, Post, SiteSetting


class IncompatibleDatabaseError(RuntimeError):
    pass


REQUIRED_COLUMNS = {
    table.name: {column.name for column in table.columns}
    for table in Base.metadata.sorted_tables
}


def _parse_datetime(value: str | None) -> datetime:
    if not value:
        return datetime.utcnow()
    return datetime.fromisoformat(str(value).replace("Z", "+00:00")).astimezone(timezone.utc).replace(tzinfo=None)


def _validate_schema(engine: Engine) -> None:
    inspector = inspect(engine)
    existing_tables = set(inspector.get_table_names())
    missing_tables = set(REQUIRED_COLUMNS) - existing_tables
    if missing_tables:
        raise IncompatibleDatabaseError(
            "Existing blog schema is incomplete; "
            f"blog_post was found but required tables are missing: {', '.join(sorted(missing_tables))}"
        )
    for table, required in REQUIRED_COLUMNS.items():
        actual = {column["name"] for column in inspector.get_columns(table)}
        missing = required - actual
        if missing:
            raise IncompatibleDatabaseError(
                f"{table} is missing required columns: {', '.join(sorted(missing))}"
            )

    def sqlite_indexes(table: str):
        unique: set[tuple[str, ...]] = set()
        regular: set[tuple[str, ...]] = set()
        with engine.connect() as connection:
            for row in connection.exec_driver_sql(f'PRAGMA index_list("{table}")').mappings():
                columns = tuple(
                    item["name"]
                    for item in connection.exec_driver_sql(
                        f'PRAGMA index_info("{row["name"]}")'
                    ).mappings()
                )
                (unique if row["unique"] else regular).add(columns)
        return unique, regular

    post_unique, _ = sqlite_indexes("blog_post")
    user_unique, _ = sqlite_indexes("blog_bloguser")
    _, session_indexes = sqlite_indexes("blog_session")
    if ("slug",) not in post_unique:
        raise IncompatibleDatabaseError("blog_post.slug must have a unique index")
    if ("username",) not in user_unique:
        raise IncompatibleDatabaseError("blog_bloguser.username must have a unique index")
    if ("token_hash",) not in session_indexes:
        raise IncompatibleDatabaseError("blog_session.token_hash must have an index")


def _seed(session: Session, seed_file: Path) -> None:
    settings = get_settings()
    data = json.loads(seed_file.read_text(encoding="utf-8")) if seed_file.exists() else {}
    site_data = data.get("site") or {}
    site = session.get(SiteSetting, 1)
    if site is None:
        site = SiteSetting(
            id=1,
            title=site_data.get("title") or "Turbo Blog",
            description=site_data.get("description") or "记录代码、生活与灵感的个人博客。",
            public_url=site_data.get("publicUrl") or "http://localhost:5173",
        )
        session.add(site)
    if session.scalar(select(BlogUser).where(BlogUser.username == "admin")) is None:
        # Match the Go server's Django-compatible unusable password marker.
        password = settings.effective_admin_password
        session.add(
            BlogUser(
                id="user_admin",
                username="admin",
                password_hash=hash_password(password) if password else "!",
                role="admin",
            )
        )

    for item in data.get("posts") or []:
        post_id = item.get("id") or f"post_{item.get('slug')}"
        existing = session.get(Post, post_id)
        if existing is None and item.get("slug"):
            existing = session.scalar(select(Post).where(Post.slug == item["slug"]))
        if existing is not None:
            continue
        post = Post(
            id=post_id,
            title=item.get("title") or "未命名文章",
            slug=item.get("slug") or post_id,
            excerpt=item.get("excerpt") or "",
            content=item.get("content") or "",
            tags=item.get("tags") or [],
            status=item.get("status") or "published",
            created_at=_parse_datetime(item.get("createdAt")),
            updated_at=_parse_datetime(item.get("updatedAt")),
            published_at=_parse_datetime(item.get("publishedAt")) if item.get("publishedAt") else None,
        )
        session.add(post)
        for comment_data in item.get("comments") or []:
            session.add(
                Comment(
                    id=comment_data.get("id"),
                    post=post,
                    author=comment_data.get("author") or "匿名",
                    content=comment_data.get("content") or "",
                    created_at=_parse_datetime(comment_data.get("createdAt")),
                    approved=bool(comment_data.get("approved")),
                    status=comment_data.get("status")
                    or ("approved" if comment_data.get("approved") else "pending"),
                    reviewed_at=(
                        _parse_datetime(comment_data.get("reviewedAt"))
                        if comment_data.get("reviewedAt")
                        else None
                    ),
                )
            )
    session.commit()


def initialize_database(engine: Engine) -> None:
    inspector = inspect(engine)
    existing_tables = set(inspector.get_table_names())
    required_tables = set(REQUIRED_COLUMNS)
    created = not existing_tables.intersection(required_tables)
    if created:
        Base.metadata.create_all(engine)
    else:
        _validate_schema(engine)

    _validate_schema(engine)
    with engine.begin() as connection:
        connection.exec_driver_sql("PRAGMA journal_mode=WAL")
    if created:
        with Session(engine) as session:
            _seed(session, get_settings().seed_data_file)
