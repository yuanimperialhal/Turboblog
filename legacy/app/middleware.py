from starlette.responses import JSONResponse, Response


CORS_RESPONSE_HEADERS = {
    "Access-Control-Allow-Origin": "*",
    "Access-Control-Allow-Methods": "GET,POST,PUT,DELETE,OPTIONS",
    "Access-Control-Allow-Headers": "Content-Type,Authorization",
}
CORS_ASGI_HEADERS = [
    (name.lower().encode("latin-1"), value.encode("latin-1"))
    for name, value in CORS_RESPONSE_HEADERS.items()
]


class BodyLimitCorsMiddleware:
    def __init__(self, app, body_limit: int):
        self.app = app
        self.body_limit = body_limit

    async def __call__(self, scope, receive, send):
        if scope["type"] != "http":
            await self.app(scope, receive, send)
            return

        headers = {
            key.lower(): value
            for key, value in scope.get("headers", [])
        }
        if scope["method"] == "OPTIONS":
            await self._send_response(Response(status_code=204), scope, receive, send)
            return
        content_length = headers.get(b"content-length")
        if content_length:
            try:
                if int(content_length) > self.body_limit:
                    await self._send_response(
                        JSONResponse({"error": "Body is too large"}, status_code=400),
                        scope,
                        receive,
                        send,
                    )
                    return
            except ValueError:
                pass

        async def cors_send(message):
            if message["type"] == "http.response.start":
                response_headers = list(message.get("headers", []))
                response_headers.extend(CORS_ASGI_HEADERS)
                message["headers"] = response_headers
            await send(message)

        await self.app(scope, receive, cors_send)

    async def _send_response(self, response, scope, receive, send):
        async def cors_send(message):
            if message["type"] == "http.response.start":
                message["headers"] = (
                    list(message.get("headers", [])) + CORS_ASGI_HEADERS
                )
            await send(message)

        await response(scope, receive, cors_send)
