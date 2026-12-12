import hashlib
import sqlite3

import pytest


def test_password_hash_is_django_compatible(isolated_environment):
    from app.core.security import hash_password, verify_password

    encoded = hash_password("secret-password")

    assert encoded.startswith("pbkdf2_sha256$1000000$")
    assert verify_password("secret-password", encoded)
    assert not verify_password("wrong-password", encoded)


def test_sha256_token_is_lowercase_hex(isolated_environment):
    from app.core.security import sha256_token

    assert sha256_token("Example") == hashlib.sha256(b"Example").hexdigest()


def test_admin_password_defaults_to_admin_token(isolated_environment):
    from app.core.config import Settings

    settings = Settings(admin_token="custom-token", admin_password="")

    assert settings.effective_admin_password == "custom-token"


def test_empty_database_is_created_and_seeded_idempotently(isolated_environment):
    from app.db.bootstrap import initialize_database
    from app.db.session import create_engine_for_path

    engine = create_engine_for_path(isolated_environment["sqlite_file"])
    initialize_database(engine)
    initialize_database(engine)

    with engine.connect() as connection:
        table_names = {
            row[0]
            for row in connection.exec_driver_sql(
                "SELECT name FROM sqlite_master WHERE type='table'"
            )
        }
        post_count = connection.exec_driver_sql(
            "SELECT COUNT(*) FROM blog_post"
        ).scalar_one()
        admin_count = connection.exec_driver_sql(
            "SELECT COUNT(*) FROM blog_bloguser WHERE username='admin'"
        ).scalar_one()
        foreign_keys = connection.exec_driver_sql("PRAGMA foreign_keys").scalar_one()
        busy_timeout = connection.exec_driver_sql("PRAGMA busy_timeout").scalar_one()
        journal_mode = connection.exec_driver_sql("PRAGMA journal_mode").scalar_one()

    assert {
        "blog_sitesetting",
        "blog_bloguser",
        "blog_session",
        "blog_post",
        "blog_comment",
        "blog_captcha",
        "blog_ratelimit",
    }.issubset(table_names)
    assert post_count == 4
    assert admin_count == 1
    assert foreign_keys == 1
    assert busy_timeout > 0
    assert journal_mode.lower() == "wal"


def test_incompatible_existing_schema_is_rejected(isolated_environment):
    from app.db.bootstrap import IncompatibleDatabaseError, initialize_database
    from app.db.session import create_engine_for_path

    with sqlite3.connect(isolated_environment["sqlite_file"]) as connection:
        connection.execute("CREATE TABLE blog_post (id TEXT PRIMARY KEY)")

    engine = create_engine_for_path(isolated_environment["sqlite_file"])

    try:
        initialize_database(engine)
    except IncompatibleDatabaseError as error:
        assert "blog_post" in str(error)
    else:
        raise AssertionError("incompatible schema was accepted")


def test_existing_compatible_schema_is_validated_without_seed(isolated_environment):
    from sqlalchemy import text

    from app.db.bootstrap import initialize_database
    from app.db.models import Base
    from app.db.session import create_engine_for_path

    engine = create_engine_for_path(isolated_environment["sqlite_file"])
    Base.metadata.create_all(engine)

    initialize_database(engine)

    with engine.connect() as connection:
        assert connection.execute(text("SELECT COUNT(*) FROM blog_post")).scalar_one() == 0
        assert connection.execute(text("SELECT COUNT(*) FROM blog_bloguser")).scalar_one() == 0


def test_existing_schema_missing_required_column_is_rejected(isolated_environment):
    from app.db.bootstrap import IncompatibleDatabaseError, initialize_database
    from app.db.models import Base
    from app.db.session import create_engine_for_path

    engine = create_engine_for_path(isolated_environment["sqlite_file"])
    Base.metadata.create_all(engine)
    with engine.begin() as connection:
        connection.exec_driver_sql(
            "ALTER TABLE blog_sitesetting DROP COLUMN description"
        )

    with pytest.raises(IncompatibleDatabaseError, match="description"):
        initialize_database(engine)


def test_existing_schema_missing_slug_unique_index_is_rejected(
    isolated_environment,
):
    from app.db.bootstrap import IncompatibleDatabaseError, initialize_database
    from app.db.models import Base
    from app.db.session import create_engine_for_path

    engine = create_engine_for_path(isolated_environment["sqlite_file"])
    Base.metadata.create_all(engine)
    with engine.begin() as connection:
        connection.exec_driver_sql("PRAGMA foreign_keys=OFF")
        connection.exec_driver_sql(
            """
            CREATE TABLE blog_post_without_unique (
                id VARCHAR(80) NOT NULL PRIMARY KEY,
                title VARCHAR(240) NOT NULL,
                slug VARCHAR(120) NOT NULL,
                excerpt TEXT NOT NULL,
                content TEXT NOT NULL,
                tags JSON NOT NULL,
                status VARCHAR(20) NOT NULL,
                created_at DATETIME NOT NULL,
                updated_at DATETIME NOT NULL,
                published_at DATETIME,
                CONSTRAINT blog_post_tags_valid CHECK (JSON_VALID(tags))
            )
            """
        )
        connection.exec_driver_sql("DROP TABLE blog_post")
        connection.exec_driver_sql(
            "ALTER TABLE blog_post_without_unique RENAME TO blog_post"
        )
        connection.exec_driver_sql("PRAGMA foreign_keys=ON")

    with pytest.raises(IncompatibleDatabaseError, match="slug"):
        initialize_database(engine)


def test_existing_schema_missing_token_hash_index_is_rejected(
    isolated_environment,
):
    from app.db.bootstrap import IncompatibleDatabaseError, initialize_database
    from app.db.models import Base
    from app.db.session import create_engine_for_path

    engine = create_engine_for_path(isolated_environment["sqlite_file"])
    Base.metadata.create_all(engine)
    with engine.begin() as connection:
        connection.exec_driver_sql("DROP INDEX blog_session_token_hash_idx")

    with pytest.raises(IncompatibleDatabaseError, match="token_hash"):
        initialize_database(engine)
