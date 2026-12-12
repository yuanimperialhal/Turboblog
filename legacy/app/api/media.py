import base64
import binascii
import re
import time
import uuid
from pathlib import Path

from fastapi import APIRouter, Request

from app.services.common import json_error, read_json, require_admin


router = APIRouter()

IMAGE_EXTENSIONS = {
    "image/png": ".png",
    "image/jpeg": ".jpg",
    "image/webp": ".webp",
    "image/gif": ".gif",
}


def valid_image_signature(content_type: str, payload: bytes) -> bool:
    if content_type == "image/png":
        return payload.startswith(b"\x89PNG\r\n\x1a\n")
    if content_type == "image/jpeg":
        return payload.startswith(b"\xff\xd8\xff")
    if content_type == "image/webp":
        return len(payload) >= 12 and payload.startswith(b"RIFF") and payload[8:12] == b"WEBP"
    if content_type == "image/gif":
        return payload.startswith((b"GIF87a", b"GIF89a"))
    return False


@router.post("/api/uploads", status_code=201)
async def upload_image(request: Request):
    with request.app.state.session_factory() as session:
        denied = require_admin(request, session)
        if denied:
            return denied
    try:
        body = await read_json(request)
    except ValueError as error:
        return json_error(str(error))
    content_type = str(body.get("type") or "").lower()
    extension = IMAGE_EXTENSIONS.get(content_type)
    if extension is None:
        return json_error("Only PNG, JPG, WEBP and GIF images are supported.")
    raw_data = str(body.get("data") or "")
    if "," in raw_data:
        raw_data = raw_data.split(",", 1)[1]
    try:
        payload = base64.b64decode(raw_data, validate=True)
    except (ValueError, binascii.Error):
        return json_error("Invalid image data")
    settings = request.app.state.settings
    if not payload or len(payload) > settings.image_upload_limit:
        return json_error("Image is empty or larger than the configured upload limit.")
    if not valid_image_signature(content_type, payload):
        return json_error("Invalid image data")
    settings.upload_dir.mkdir(parents=True, exist_ok=True)
    stem = Path(str(body.get("name") or "image")).stem
    safe_name = re.sub(r"[^a-z0-9_-]+", "-", stem, flags=re.I).strip("-")[:48] or "image"
    filename = f"{int(time.time() * 1000)}-{uuid.uuid4().hex[:8]}-{safe_name}{extension}"
    target = settings.upload_dir / filename
    target.write_bytes(payload)
    return {
        "image": {
            "url": f"/assets/uploads/{filename}",
            "filename": filename,
            "size": len(payload),
            "type": content_type,
        }
    }
