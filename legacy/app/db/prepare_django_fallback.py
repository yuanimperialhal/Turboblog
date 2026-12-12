from app.core.config import get_settings
from app.db.bootstrap import initialize_database
from app.db.session import create_engine_for_path


def main() -> None:
    settings = get_settings()
    engine = create_engine_for_path(settings.sqlite_file)
    try:
        initialize_database(engine)
    finally:
        engine.dispose()
    print(f"Validated Django-compatible database: {settings.sqlite_file}")


if __name__ == "__main__":
    main()
