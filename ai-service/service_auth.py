"""Shared-secret authentication for calls into the AI service.

Every endpoint except GET /health requires the header
``X-AI-Service-Key: <AI_SERVICE_SHARED_KEY>``. The backend is the only
legitimate caller; the key keeps anyone else who can reach the port from
running the agent (which can create purchase orders), spending AI credits,
or reading business data through the model.

If no key is configured, protected endpoints answer 503 (fail closed), and the
service refuses to start in production.
"""

from __future__ import annotations

import hmac
import os

from fastapi import Request
from fastapi.responses import JSONResponse

HEADER = "X-AI-Service-Key"
OPEN_PATHS = {"/health"}
MIN_KEY_LENGTH = 16


def configured_key() -> str:
    return os.getenv("AI_SERVICE_SHARED_KEY", "").strip()


def check_startup() -> None:
    key = configured_key()
    production = os.getenv("APP_ENV", "").strip().lower() == "production"
    if production and len(key) < MIN_KEY_LENGTH:
        raise RuntimeError(
            f"AI_SERVICE_SHARED_KEY must be set (at least {MIN_KEY_LENGTH} characters) in production"
        )
    if not key:
        print("Warning: AI_SERVICE_SHARED_KEY is not set; all AI endpoints except /health will return 503.")


async def require_service_key(request: Request, call_next):
    if request.url.path in OPEN_PATHS:
        return await call_next(request)
    expected = configured_key()
    if not expected:
        return JSONResponse(
            status_code=503,
            content={"detail": "AI service is not configured: AI_SERVICE_SHARED_KEY is missing"},
        )
    supplied = request.headers.get(HEADER, "")
    if not hmac.compare_digest(supplied.encode(), expected.encode()):
        return JSONResponse(status_code=401, content={"detail": "Missing or invalid AI service key"})
    return await call_next(request)
