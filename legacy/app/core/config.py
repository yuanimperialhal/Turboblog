from functools import lru_cache
from pathlib import Path

from pydantic_settings import BaseSettings, SettingsConfigDict


LEGACY_DIR = Path(__file__).resolve().parents[2]
ROOT_DIR = LEGACY_DIR.parent
WEB_DIR = LEGACY_DIR / "web"
ART_DIR = ROOT_DIR / "frontend" / "public" / "art"


class Settings(BaseSettings):
    model_config = SettingsConfigDict(env_file=".env", extra="ignore")

    sqlite_file: Path = ROOT_DIR / "backend" / "data" / "turbo-blog-django.sqlite"
    upload_dir: Path = ROOT_DIR / "assets" / "uploads"
    seed_data_file: Path = ROOT_DIR / "backend" / "data" / "db.json"
    admin_token: str = ""
    admin_password: str = ""
    json_body_limit: int = 8 * 1024 * 1024
    image_upload_limit: int = 5 * 1024 * 1024
    comment_rate_limit_window_ms: int = 60_000
    comment_rate_limit_max: int = 6
    captcha_failure_limit: int = 5
    sensitive_words: str = "spam,广告,博彩,辱骂"
    ai_provider: str = "local"
    ai_api_key: str = ""
    ai_api_base: str = ""
    ai_api_url: str = ""
    ai_model: str = ""
    ai_timeout_seconds: float = 20
    ai_max_context_chars: int = 5000

    @property
    def sensitive_word_list(self) -> list[str]:
        return [word.strip().lower() for word in self.sensitive_words.split(",") if word.strip()]

    @property
    def effective_admin_password(self) -> str:
        return self.admin_password or self.admin_token

    @property
    def resolved_ai_url(self) -> str:
        if self.ai_api_url:
            return self.ai_api_url
        base = self.ai_api_base.rstrip("/")
        if not base and self.ai_provider == "deepseek":
            base = "https://api.deepseek.com"
        elif not base and self.ai_provider == "openai":
            base = "https://api.openai.com/v1"
        return f"{base}/chat/completions" if base else ""

    @property
    def resolved_ai_model(self) -> str:
        if self.ai_model:
            return self.ai_model
        if self.ai_provider == "deepseek":
            return "deepseek-chat"
        if self.ai_provider == "openai":
            return "gpt-4o-mini"
        return ""


@lru_cache
def get_settings() -> Settings:
    return Settings()
