from contextlib import asynccontextmanager
from pathlib import Path

from fastapi import FastAPI, Request
from fastapi.exceptions import RequestValidationError
from fastapi.responses import FileResponse, JSONResponse
from starlette.exceptions import HTTPException as StarletteHTTPException

from app.api import auth, comments, media, posts, site
from app.core.config import ART_DIR, WEB_DIR, get_settings
from app.db.bootstrap import initialize_database
from app.db.session import create_engine_for_path, create_session_factory
from app.middleware import BodyLimitCorsMiddleware, CORS_RESPONSE_HEADERS
from app.public_files import public_file


PRIVATE_ROUTE_PREFIXES = {
    "agent",
    "app",
    "art",
    "assets",
    "backend",
    "blog",
    "every_tasks_harness",
    "frontend",
    "legacy",
    "scripts",
    "tests",
    "turboblog",
}


def create_app() -> FastAPI:
    settings = get_settings()

    @asynccontextmanager
    async def lifespan(application: FastAPI):
        engine = create_engine_for_path(settings.sqlite_file)
        initialize_database(engine)
        application.state.engine = engine
        application.state.session_factory = create_session_factory(engine)
        application.state.settings = settings
        try:
            yield
        finally:
            engine.dispose()

    application = FastAPI(
        title="Turbo Blog API",
        version="1.0.0",
        lifespan=lifespan,
    )
    application.add_middleware(
        BodyLimitCorsMiddleware,
        body_limit=settings.json_body_limit,
    )
    for router in (site.router, auth.router, posts.router, comments.router, media.router):
        application.include_router(router)

    @application.exception_handler(RequestValidationError)
    async def validation_error(_request: Request, _error: RequestValidationError):
        return JSONResponse({"error": "Invalid JSON body"}, status_code=400)

    @application.exception_handler(StarletteHTTPException)
    async def http_error(_request: Request, error: StarletteHTTPException):
        if error.status_code in {404, 405}:
            return JSONResponse({"error": "Route not found"}, status_code=404)
        return JSONResponse({"error": str(error.detail)}, status_code=error.status_code)

    @application.exception_handler(Exception)
    async def unhandled_error(_request: Request, _error: Exception):
        return JSONResponse(
            {"error": "Internal server error"},
            status_code=500,
            headers=CORS_RESPONSE_HEADERS,
        )

    @application.api_route(
        "/{requested_path:path}",
        methods=["GET", "POST", "PUT", "DELETE", "PATCH", "HEAD"],
        include_in_schema=False,
    )
    async def frontend(requested_path: str, request: Request):
        if request.method != "GET":
            return JSONResponse({"error": "Route not found"}, status_code=404)
        if requested_path == "api" or requested_path.startswith("api/"):
            return JSONResponse({"error": "Route not found"}, status_code=404)
        parts = Path(requested_path).parts
        if not requested_path or not Path(requested_path).suffix:
            if (
                any(part.startswith(".") for part in parts)
                or (parts and parts[0].lower() in PRIVATE_ROUTE_PREFIXES)
            ):
                return JSONResponse({"error": "Route not found"}, status_code=404)
            requested_path = "index.html"
        target = public_file(requested_path, WEB_DIR, ART_DIR, settings.upload_dir)
        if target is not None:
            return FileResponse(target)
        return JSONResponse({"error": "Route not found"}, status_code=404)

    return application


app = create_app()
