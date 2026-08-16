from __future__ import annotations

import hashlib
import hmac
import json
import os
import posixpath
import re
import struct
import tempfile
from pathlib import Path, PurePosixPath
from threading import Lock
from typing import Any, Literal

from pydantic import BaseModel, ConfigDict, Field, ValidationError

from .parser import (
    MAX_PACK_BYTES,
    MAX_PACK_FILES,
    SUPPORTED_PLATFORMS,
    ParserRegistry,
    ParserRegistryError,
)

RELOAD_API_VERSION = "clisynth.opennv.io/v1alpha1"
RELOAD_KIND = "OutputFSMBundle"
DEFAULT_MAX_RELOAD_BODY_BYTES = 32 * 1024 * 1024
ABSOLUTE_MAX_RELOAD_BODY_BYTES = 256 * 1024 * 1024
ABSOLUTE_MAX_RELOAD_DEFINITIONS = 100_000
_SOURCE_FILENAME = re.compile(r"^[A-Za-z0-9][A-Za-z0-9_.-]*\.ya?ml$", re.IGNORECASE)


class ReloadConfigurationError(ValueError):
    pass


class ReloadRequestError(ValueError):
    def __init__(self, status_code: int, code: str, message: str) -> None:
        super().__init__(message)
        self.status_code = status_code
        self.code = code
        self.message = message


class ReloadDocument(BaseModel):
    model_config = ConfigDict(extra="forbid", populate_by_name=True, strict=True)

    source: str = Field(min_length=1, max_length=512)
    yaml_text: str = Field(alias="yaml", min_length=1)


class ReloadBundle(BaseModel):
    model_config = ConfigDict(extra="forbid", populate_by_name=True, strict=True)

    api_version: Literal[RELOAD_API_VERSION] = Field(alias="apiVersion")
    kind: Literal[RELOAD_KIND]
    revision: str = Field(min_length=1, max_length=256)
    complete: Literal[True]
    expected_count: int = Field(alias="expectedCount", ge=1, le=ABSOLUTE_MAX_RELOAD_DEFINITIONS)
    digest: str = Field(pattern=r"^sha256:[0-9a-f]{64}$")
    definitions: list[ReloadDocument] = Field(
        min_length=1, max_length=ABSOLUTE_MAX_RELOAD_DEFINITIONS
    )


class ReloadResponse(BaseModel):
    model_config = ConfigDict(extra="forbid", populate_by_name=True, strict=True)

    api_version: Literal[RELOAD_API_VERSION] = Field(default=RELOAD_API_VERSION, alias="apiVersion")
    revision: str
    count: int
    digest: str


class ReloadManager:
    """Validates and serializes complete OutputFSM snapshot activations."""

    def __init__(
        self,
        token: str,
        *,
        max_body_bytes: int = DEFAULT_MAX_RELOAD_BODY_BYTES,
        max_definitions: int = MAX_PACK_FILES,
        execution_token: str | None = None,
    ) -> None:
        validate_reload_token(token)
        if execution_token and hmac.compare_digest(token, execution_token):
            raise ReloadConfigurationError("EXECUTOR_RELOAD_TOKEN must not reuse EXECUTOR_TOKEN")
        if not 1 <= max_body_bytes <= ABSOLUTE_MAX_RELOAD_BODY_BYTES:
            raise ReloadConfigurationError(
                f"reload body limit must be between 1 and {ABSOLUTE_MAX_RELOAD_BODY_BYTES}"
            )
        if not 1 <= max_definitions <= min(MAX_PACK_FILES, ABSOLUTE_MAX_RELOAD_DEFINITIONS):
            raise ReloadConfigurationError(
                f"reload definition limit must be between 1 and {MAX_PACK_FILES}"
            )
        self._token_hash = hashlib.sha256(token.encode("ascii")).digest()
        self.max_body_bytes = max_body_bytes
        self.max_definitions = max_definitions
        self._reload_lock = Lock()

    @classmethod
    def from_environment(cls) -> ReloadManager | None:
        token = os.getenv("EXECUTOR_RELOAD_TOKEN")
        if token is None or token == "":
            return None
        return cls(
            token,
            max_body_bytes=_environment_int(
                "EXECUTOR_RELOAD_MAX_BODY_BYTES", DEFAULT_MAX_RELOAD_BODY_BYTES
            ),
            max_definitions=_environment_int("EXECUTOR_RELOAD_MAX_DEFINITIONS", MAX_PACK_FILES),
            execution_token=os.getenv("EXECUTOR_TOKEN"),
        )

    def authorize(self, authorization_values: list[str]) -> bool:
        if len(authorization_values) != 1:
            return False
        header = authorization_values[0]
        scheme, separator, token = header.partition(" ")
        if separator == "" or scheme.casefold() != "bearer":
            return False
        if not token or token.strip() != token or any(character.isspace() for character in token):
            return False
        candidate = hashlib.sha256(token.encode("utf-8", errors="replace")).digest()
        return hmac.compare_digest(candidate, self._token_hash)

    def apply(self, body: bytes, service: Any) -> ReloadResponse:
        with self._reload_lock:
            bundle = self._decode_bundle(body)
            registry = self._build_candidate(bundle)
            service.replace_parser_registry(
                registry, revision=bundle.revision, digest=bundle.digest
            )
            return ReloadResponse(
                revision=bundle.revision,
                count=registry.definition_count,
                digest=bundle.digest,
            )

    def _decode_bundle(self, body: bytes) -> ReloadBundle:
        if len(body) > self.max_body_bytes:
            raise ReloadRequestError(
                413,
                "bundle_too_large",
                f"reload body exceeds {self.max_body_bytes} bytes",
            )
        try:
            decoded = json.loads(body, object_pairs_hook=_unique_json_object)
        except (UnicodeDecodeError, json.JSONDecodeError, DuplicateJSONKeyError) as exc:
            raise ReloadRequestError(400, "invalid_request", "invalid JSON reload body") from exc
        try:
            bundle = ReloadBundle.model_validate(decoded)
        except ValidationError as exc:
            raise ReloadRequestError(
                422, "invalid_bundle", "reload bundle schema validation failed"
            ) from exc

        if bundle.expected_count != len(bundle.definitions):
            raise ReloadRequestError(
                422,
                "invalid_bundle",
                f"expectedCount is {bundle.expected_count} but bundle contains "
                f"{len(bundle.definitions)} definitions",
            )
        if len(bundle.definitions) > self.max_definitions:
            raise ReloadRequestError(
                422,
                "invalid_bundle",
                f"bundle exceeds {self.max_definitions} definitions",
            )
        _validate_revision(bundle.revision)

        sources: set[str] = set()
        for index, document in enumerate(bundle.definitions):
            _validate_document(document, index)
            if document.source in sources:
                raise ReloadRequestError(
                    422,
                    "invalid_bundle",
                    f"definition {index} duplicates source {document.source!r}",
                )
            sources.add(document.source)

        digest = compute_reload_digest(bundle.definitions)
        if not hmac.compare_digest(bundle.digest, digest):
            raise ReloadRequestError(422, "invalid_bundle", f"digest mismatch: computed {digest}")
        return bundle

    @staticmethod
    def _build_candidate(bundle: ReloadBundle) -> ParserRegistry:
        try:
            with tempfile.TemporaryDirectory(prefix="opennv-executor-reload-") as directory:
                root = Path(directory)
                for document in bundle.definitions:
                    target = root.joinpath(*PurePosixPath(document.source).parts)
                    target.parent.mkdir(parents=True, exist_ok=True)
                    target.write_text(document.yaml_text, encoding="utf-8")
                registry = ParserRegistry.load(root)
                if registry.definition_count != bundle.expected_count:
                    raise ParserRegistryError(
                        "candidate registry count does not match expectedCount"
                    )
                return registry
        except (OSError, UnicodeError, ValueError, ParserRegistryError) as exc:
            raise ReloadRequestError(
                422, "invalid_bundle", f"candidate parser registry is invalid: {exc}"
            ) from exc


class DuplicateJSONKeyError(ValueError):
    pass


def _unique_json_object(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    result: dict[str, Any] = {}
    for key, value in pairs:
        if key in result:
            raise DuplicateJSONKeyError(f"duplicate JSON key {key!r}")
        result[key] = value
    return result


def validate_reload_token(token: str) -> None:
    try:
        encoded = token.encode("ascii")
    except UnicodeEncodeError as exc:
        raise ReloadConfigurationError(
            "reload token must contain visible ASCII without whitespace"
        ) from exc
    if not 32 <= len(encoded) <= 4_096:
        raise ReloadConfigurationError("reload token must contain between 32 and 4096 bytes")
    if any(value < 0x21 or value > 0x7E for value in encoded):
        raise ReloadConfigurationError("reload token must contain visible ASCII without whitespace")


def compute_reload_digest(documents: list[ReloadDocument]) -> str:
    digest = hashlib.sha256()
    for document in sorted(documents, key=lambda item: item.source):
        source = document.source.encode("utf-8")
        yaml_bytes = document.yaml_text.encode("utf-8")
        digest.update(struct.pack(">Q", len(source)))
        digest.update(source)
        digest.update(struct.pack(">Q", len(yaml_bytes)))
        digest.update(yaml_bytes)
    return "sha256:" + digest.hexdigest()


def _validate_revision(revision: str) -> None:
    try:
        encoded = revision.encode("ascii")
    except UnicodeEncodeError as exc:
        raise ReloadRequestError(
            422, "invalid_bundle", "revision must contain visible ASCII without whitespace"
        ) from exc
    if not 1 <= len(encoded) <= 256 or any(value < 0x21 or value > 0x7E for value in encoded):
        raise ReloadRequestError(
            422, "invalid_bundle", "revision must contain visible ASCII without whitespace"
        )


def _validate_document(document: ReloadDocument, index: int) -> None:
    source = document.source
    clean = posixpath.normpath(source)
    path = PurePosixPath(source)
    valid_path = (
        source.isascii()
        and not source.startswith("/")
        and "\\" not in source
        and clean == source
        and source != "."
        and ".." not in path.parts
        and len(path.parts) == 4
        and path.parts[0] == "packs"
        and path.parts[1] in SUPPORTED_PLATFORMS
        and path.parts[2] == "commands"
        and _SOURCE_FILENAME.fullmatch(path.parts[3]) is not None
    )
    if not valid_path:
        raise ReloadRequestError(
            422,
            "invalid_bundle",
            f"definition {index} source must be packs/<platform>/commands/<name>.yaml",
        )
    try:
        source_bytes = source.encode("utf-8")
        yaml_bytes = document.yaml_text.encode("utf-8")
    except UnicodeEncodeError as exc:
        raise ReloadRequestError(
            422, "invalid_bundle", f"definition {index} must contain valid UTF-8 text"
        ) from exc
    if len(source_bytes) > 512:
        raise ReloadRequestError(422, "invalid_bundle", f"definition {index} source is too large")
    if not yaml_bytes or len(yaml_bytes) > MAX_PACK_BYTES:
        raise ReloadRequestError(
            422,
            "invalid_bundle",
            f"definition {index} YAML must contain 1..{MAX_PACK_BYTES} UTF-8 bytes",
        )


def _environment_int(name: str, default: int) -> int:
    value = os.getenv(name)
    if value is None or value == "":
        return default
    try:
        return int(value, 10)
    except ValueError as exc:
        raise ReloadConfigurationError(f"{name} must be an integer") from exc
