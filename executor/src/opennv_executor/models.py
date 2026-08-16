from __future__ import annotations

import json
from datetime import datetime
from typing import Any, Literal

from pydantic import BaseModel, ConfigDict, Field, field_validator, model_validator

Platform = Literal[
    "cisco_ios",
    "cisco_iosxe",
    "cisco_nxos",
    "cisco_iosxr",
    "arista_eos",
    "juniper_junos",
    "f5_tmos",
    "citrix_adc",
]


class Device(BaseModel):
    model_config = ConfigDict(extra="forbid")

    id: str = Field(min_length=1, max_length=256)
    name: str = Field(min_length=1, max_length=253)
    platform: Platform
    management_address: str = Field(alias="managementAddress", min_length=1, max_length=255)
    role: str = Field(min_length=1, max_length=128)
    site: str = Field(min_length=1, max_length=128)
    status: str = Field(min_length=1, max_length=64)
    os_version: str | None = Field(default=None, alias="osVersion", max_length=512)
    image_file: str | None = Field(default=None, alias="imageFile", max_length=1_024)
    vendor: str | None = Field(default=None, max_length=256)
    model: str | None = Field(default=None, max_length=256)
    serial: str | None = Field(default=None, max_length=256)
    tags: list[str] = Field(default_factory=list, max_length=128)
    custom_fields: dict[str, Any] = Field(
        default_factory=dict, alias="customFields", max_length=256
    )

    @field_validator("id", "name", "role", "site", "status")
    @classmethod
    def identifiers_have_no_control_characters(cls, value: str) -> str:
        if any(ord(character) < 32 or ord(character) == 127 for character in value):
            raise ValueError("device identity fields may not contain control characters")
        return value

    @field_validator("management_address")
    @classmethod
    def management_address_is_a_host(cls, value: str) -> str:
        if any(character.isspace() for character in value) or any(
            character in value for character in ("/", "@")
        ):
            raise ValueError("managementAddress must be an IP address or hostname")
        return value

    @field_validator("tags")
    @classmethod
    def tags_are_bounded(cls, value: list[str]) -> list[str]:
        if any(not tag or len(tag) > 128 for tag in value):
            raise ValueError("tags must contain 1..128 characters")
        return value

    @model_validator(mode="after")
    def custom_fields_are_bounded(self) -> Device:
        encoded = json.dumps(self.custom_fields, separators=(",", ":")).encode("utf-8")
        if len(encoded) > 65_536:
            raise ValueError("customFields exceeds the 64 KiB limit")
        transport = self.custom_fields.get("connectionDriver", "scrapli")
        if transport not in {"scrapli", "netmiko"}:
            raise ValueError("customFields.connectionDriver must be scrapli or netmiko")
        return self


class BatchRequest(BaseModel):
    model_config = ConfigDict(extra="forbid")

    api_version: Literal["v1"] = Field(alias="apiVersion")
    request_id: str = Field(alias="requestId", min_length=1, max_length=128)
    run_id: str = Field(alias="runId", min_length=1, max_length=128)
    mode: Literal["real"]
    inventory_revision: str = Field(default="", alias="inventoryRevision", max_length=256)
    pack_revision: str = Field(default="", alias="packRevision", max_length=256)
    devices: list[Device] = Field(min_length=1, max_length=10_000)
    commands: list[str] = Field(min_length=1, max_length=100)
    concurrency: int = Field(default=50, ge=1, le=1_000)
    timeout_seconds: int = Field(default=120, alias="timeoutSeconds", ge=1, le=3_600)
    credential_ref: str = Field(alias="credentialRef", min_length=1, max_length=512)

    @field_validator("commands")
    @classmethod
    def commands_are_unique(cls, value: list[str]) -> list[str]:
        cleaned = [command.strip() for command in value]
        if any(not command for command in cleaned):
            raise ValueError("commands may not be empty")
        if any(
            any(ord(character) < 32 or ord(character) == 127 for character in command)
            for command in cleaned
        ):
            raise ValueError("commands may not contain control characters")
        normalized = [" ".join(command.split()).casefold() for command in cleaned]
        if len(set(normalized)) != len(normalized):
            raise ValueError("commands must be unique")
        return cleaned

    @model_validator(mode="after")
    def batch_is_bounded_and_unambiguous(self) -> BatchRequest:
        device_ids = [device.id for device in self.devices]
        if len(set(device_ids)) != len(device_ids):
            raise ValueError("device ids must be unique within a batch")
        if len(self.devices) * len(self.commands) > 100_000:
            raise ValueError("a batch may contain at most 100000 device-command tasks")
        return self


class ResultError(BaseModel):
    code: str
    message: str
    retryable: bool = False


class TaskResult(BaseModel):
    run_id: str = Field(alias="runId")
    task_id: str = Field(alias="taskId")
    device_id: str = Field(alias="deviceId")
    device_name: str = Field(alias="deviceName")
    platform: Platform
    command: str
    state: Literal["succeeded", "failed", "timed_out", "cancelled", "unsupported"]
    output: str | None = None
    parsed: dict[str, Any] | list[Any] | None = None
    error: ResultError | None = None
    started_at: datetime = Field(alias="startedAt")
    finished_at: datetime = Field(alias="finishedAt")
    attempt: int = 1
    backend: Literal["nornir"] = "nornir"
    synthetic: Literal[False] = False


class BatchResponse(BaseModel):
    request_id: str = Field(alias="requestId")
    results: list[TaskResult]
    duration_ms: int = Field(alias="durationMs")
