from __future__ import annotations

import hmac
import os
import time
from typing import Annotated

from fastapi import Depends, FastAPI, Header, HTTPException, Request, Response
from fastapi.concurrency import run_in_threadpool
from fastapi.responses import JSONResponse

from . import __version__
from .models import BatchRequest, BatchResponse
from .parser import ParserRegistryError
from .registry import DriverRegistryError
from .reload import ReloadManager, ReloadRequestError, ReloadResponse
from .runner import ExecutionService


def authorize(authorization: Annotated[str | None, Header()] = None) -> None:
    expected = os.getenv("EXECUTOR_TOKEN")
    if not expected:
        raise HTTPException(status_code=503, detail="executor token is not configured")
    supplied = authorization.removeprefix("Bearer ") if authorization else ""
    if not hmac.compare_digest(supplied, expected):
        raise HTTPException(status_code=401, detail="invalid bearer token")


def create_app(service: ExecutionService | None = None) -> FastAPI:
    unavailable = False
    if service is not None:
        execution = service
    else:
        try:
            execution = ExecutionService()
        except (ParserRegistryError, DriverRegistryError):
            # Keep health diagnostics available while refusing readiness and work.
            execution = None
            unavailable = True
    app = FastAPI(
        title="OpenNV Nornir Executor",
        version=__version__,
        docs_url="/docs" if os.getenv("OPENNV_DOCS", "false").lower() == "true" else None,
    )
    reload_manager = ReloadManager.from_environment()

    @app.get("/healthz")
    def health() -> dict[str, str]:
        return {"status": "ok", "service": "opennv-executor", "version": __version__}

    @app.get("/readyz", dependencies=[Depends(authorize)])
    def ready() -> dict[str, str | int]:
        if unavailable or execution is None:
            raise HTTPException(status_code=503, detail="parser registry is not configured")
        snapshot = execution.parser_snapshot
        return {
            "status": "ready",
            "parserDefinitions": snapshot.registry.definition_count,
            "parserRevision": snapshot.revision,
            "parserDigest": snapshot.digest,
        }

    @app.post(
        "/v1/execution/render",
        response_model=BatchResponse,
        dependencies=[Depends(authorize)],
    )
    def execute(request: BatchRequest) -> BatchResponse:
        if unavailable or execution is None:
            raise HTTPException(status_code=503, detail="parser registry is not configured")
        start = time.monotonic()
        try:
            results = execution.execute(request)
        except ValueError as exc:
            raise HTTPException(status_code=422, detail=str(exc)) from exc
        return BatchResponse(
            requestId=request.request_id,
            results=results,
            durationMs=round((time.monotonic() - start) * 1000),
        )

    if reload_manager is not None:

        @app.put("/v1/admin/definitions", response_model=ReloadResponse)
        async def reload_definitions(request: Request, response: Response):
            response.headers["Cache-Control"] = "no-store"
            if not reload_manager.authorize(request.headers.getlist("authorization")):
                return _reload_error(
                    ReloadRequestError(401, "unauthorized", "valid reload bearer token required"),
                    authenticate=True,
                )

            content_types = request.headers.getlist("content-type")
            if len(content_types) != 1 or not _is_json_content_type(content_types[0]):
                return _reload_error(
                    ReloadRequestError(
                        415,
                        "unsupported_media_type",
                        "Content-Type must be application/json",
                    )
                )
            if unavailable or execution is None:
                return _reload_error(
                    ReloadRequestError(
                        503,
                        "service_unavailable",
                        "parser registry is not configured",
                    )
                )

            try:
                body = await _read_limited_body(request, reload_manager.max_body_bytes)
                return await run_in_threadpool(reload_manager.apply, body, execution)
            except ReloadRequestError as exc:
                return _reload_error(exc)

    return app


def _is_json_content_type(value: str) -> bool:
    media_type, _, _ = value.partition(";")
    return media_type.strip().casefold() == "application/json"


async def _read_limited_body(request: Request, max_body_bytes: int) -> bytes:
    content_lengths = request.headers.getlist("content-length")
    if len(content_lengths) > 1:
        raise ReloadRequestError(400, "invalid_request", "multiple Content-Length headers")
    if content_lengths:
        value = content_lengths[0]
        if len(value) > 20 or not value.isascii() or not value.isdecimal():
            raise ReloadRequestError(400, "invalid_request", "invalid Content-Length header")
        if int(value, 10) > max_body_bytes:
            raise ReloadRequestError(
                413,
                "bundle_too_large",
                f"reload body exceeds {max_body_bytes} bytes",
            )

    body = bytearray()
    async for chunk in request.stream():
        if len(body) + len(chunk) > max_body_bytes:
            raise ReloadRequestError(
                413,
                "bundle_too_large",
                f"reload body exceeds {max_body_bytes} bytes",
            )
        body.extend(chunk)
    return bytes(body)


def _reload_error(error: ReloadRequestError, *, authenticate: bool = False) -> JSONResponse:
    headers = {"Cache-Control": "no-store"}
    if authenticate:
        headers["WWW-Authenticate"] = 'Bearer realm="opennv-executor-reload"'
    return JSONResponse(
        status_code=error.status_code,
        content={"error": {"code": error.code, "message": error.message}},
        headers=headers,
    )


app = create_app()
