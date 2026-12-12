"""Shared public file allowlist for the two legacy servers."""
import re
from pathlib import Path


WEB_FILES = {"index.html", "script.js", "styles.css", "config.js", "assets/avatar-blue-anime.png"}
ART_FILES = {"art/avatar.png", "art/cat.webp", "art/hero.webp", "art/notes.webp", "art/tech.webp", "art/train.webp"}


def public_file(path: str, web: Path, art: Path, uploads: Path) -> Path | None:
    if path in WEB_FILES:
        target = web.resolve() / path
    elif path in ART_FILES:
        target = art.resolve() / Path(path).name
    elif re.fullmatch(r"assets/uploads/[\w-][\w.-]*\.(?:png|jpe?g|gif|webp)", path, re.IGNORECASE):
        target = uploads.resolve() / Path(path).name
    else:
        return None
    if target.is_symlink() or target.resolve() != target or not target.is_file():
        return None
    return target
