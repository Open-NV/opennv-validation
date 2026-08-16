from __future__ import annotations

import hashlib
import os
from dataclasses import dataclass
from datetime import UTC, datetime
from threading import Lock, RLock
from typing import Any, Protocol

from .models import BatchRequest, ResultError, TaskResult
from .parser import MAX_OUTPUT_BYTES, ParseError, ParserRegistry
from .registry import driver_for, scrapli_extras_for, validate_driver_registry
from .secrets import Credential, EnvironmentSecretProvider

MAX_BATCH_OUTPUT_BYTES = 64 * 1024 * 1024

NETMIKO_DISABLED_ALGORITHMS = {
    "keys": ["ssh-rsa"],
    "pubkeys": ["ssh-rsa"],
    "kex": [
        "diffie-hellman-group-exchange-sha1",
        "diffie-hellman-group14-sha1",
        "diffie-hellman-group1-sha1",
    ],
    "macs": ["hmac-sha1", "hmac-sha1-96", "hmac-md5", "hmac-md5-96"],
}


class Connector(Protocol):
    def execute(self, request: BatchRequest, credential: Credential) -> list[TaskResult]: ...


class NornirConnector:
    """One request-local, bounded Nornir instance per admitted inventory shard."""

    def execute(self, request: BatchRequest, credential: Credential) -> list[TaskResult]:
        from nornir.core import Nornir
        from nornir.core.configuration import Config, LoggingConfig
        from nornir.plugins.runners import ThreadedRunner

        # Never register an inventory plugin backed by a request closure. A direct
        # inventory prevents a prior or concurrent request from reusing targets or
        # credentials from another request.
        inventory = build_inventory(request, credential)
        nr = Nornir(
            inventory=inventory,
            config=Config(logging=LoggingConfig(enabled=False)),
            runner=ThreadedRunner(num_workers=request.concurrency),
        )
        timings: dict[tuple[str, str], tuple[datetime, datetime]] = {}
        timings_lock = Lock()

        def task(task: Any) -> None:
            transport = task.host.data["transport"]
            if transport == "scrapli":
                from nornir_scrapli.tasks import send_command

                for command in request.commands:
                    started = datetime.now(UTC)
                    task.run(
                        task=send_command,
                        command=command,
                        name=command,
                        timeout_ops=float(request.timeout_seconds),
                    )
                    with timings_lock:
                        timings[(task.host.name, command)] = (started, datetime.now(UTC))
            else:
                from nornir_netmiko.tasks import netmiko_send_command

                for command in request.commands:
                    started = datetime.now(UTC)
                    task.run(
                        task=netmiko_send_command,
                        command_string=command,
                        name=command,
                        read_timeout=float(request.timeout_seconds),
                    )
                    with timings_lock:
                        timings[(task.host.name, command)] = (started, datetime.now(UTC))

        try:
            aggregate = nr.run(task=task, name=f"OpenNV {request.request_id}")
            results: list[TaskResult] = []
            for device in request.devices:
                multi = aggregate[device.id]
                by_name = {item.name: item for item in multi[1:]}
                for command in request.commands:
                    now = datetime.now(UTC)
                    started, finished = timings.get((device.id, command), (now, now))
                    item = by_name.get(command)
                    if item is None or item.failed:
                        exception = None if item is None else item.exception
                        timed_out = is_timeout(exception)
                        state = "timed_out" if timed_out else "failed"
                        output = None
                        error = ResultError(
                            code="COMMAND_TIMEOUT" if timed_out else "COMMAND_FAILED",
                            message=("command timed out" if timed_out else safe_error(exception)),
                            retryable=timed_out,
                        )
                    else:
                        state = "succeeded"
                        output = str(item.result)
                        error = None
                    results.append(
                        TaskResult(
                            runId=request.run_id,
                            taskId=task_id(request.run_id, device.id, command),
                            deviceId=device.id,
                            deviceName=device.name,
                            platform=device.platform,
                            command=command,
                            state=state,
                            output=output,
                            error=error,
                            startedAt=started,
                            finishedAt=finished,
                        )
                    )
        finally:
            nr.close_connections(on_good=True, on_failed=True)
        return sorted(results, key=lambda item: (item.device_name, item.command))


@dataclass(frozen=True)
class RegistrySnapshot:
    registry: ParserRegistry
    revision: str
    digest: str


class AtomicParserRegistry:
    """Publishes complete immutable parser snapshots with one locked swap."""

    def __init__(self, registry: ParserRegistry) -> None:
        self._lock = RLock()
        self._snapshot = RegistrySnapshot(registry=registry, revision="startup", digest="")

    def snapshot(self) -> RegistrySnapshot:
        with self._lock:
            return self._snapshot

    def replace(self, registry: ParserRegistry, *, revision: str, digest: str) -> None:
        candidate = RegistrySnapshot(registry=registry, revision=revision, digest=digest)
        with self._lock:
            self._snapshot = candidate


class ExecutionService:
    def __init__(
        self,
        connector: Connector | None = None,
        secret_provider: EnvironmentSecretProvider | None = None,
        parser_registry: ParserRegistry | None = None,
    ) -> None:
        self.connector = connector or NornirConnector()
        self.secret_provider = secret_provider or EnvironmentSecretProvider()
        self._registries = AtomicParserRegistry(
            parser_registry or ParserRegistry.from_environment()
        )
        validate_driver_registry()

    @property
    def parser_registry(self) -> ParserRegistry:
        return self._registries.snapshot().registry

    @property
    def parser_snapshot(self) -> RegistrySnapshot:
        return self._registries.snapshot()

    @property
    def parser_revision(self) -> str:
        return self._registries.snapshot().revision

    @property
    def parser_digest(self) -> str:
        return self._registries.snapshot().digest

    def replace_parser_registry(
        self, registry: ParserRegistry, *, revision: str, digest: str
    ) -> None:
        self._registries.replace(registry, revision=revision, digest=digest)

    def execute(self, request: BatchRequest) -> list[TaskResult]:
        # Hold one immutable registry reference for the entire request so a
        # concurrent reload cannot mix parser generations within a batch.
        registry = self._registries.snapshot().registry
        registry.admit({device.platform for device in request.devices}, request.commands)
        credential = self.secret_provider.resolve(request.credential_ref)
        raw_results = self.connector.execute(request, credential)
        self._validate_cardinality(request, raw_results)

        output_bytes = 0
        results: list[TaskResult] = []
        for item in raw_results:
            if item.state != "succeeded":
                results.append(item)
                continue
            if item.output is None:
                results.append(parse_failure(item, "PARSE_FAILED"))
                continue
            item_bytes = len(item.output.encode("utf-8", errors="replace"))
            if item_bytes > MAX_OUTPUT_BYTES:
                results.append(parse_failure(item, "OUTPUT_TOO_LARGE"))
                continue
            if output_bytes + item_bytes > MAX_BATCH_OUTPUT_BYTES:
                results.append(parse_failure(item, "OUTPUT_BUDGET_EXCEEDED"))
                continue
            output_bytes += item_bytes
            try:
                parsed = registry.parse(item.platform, item.command, item.output)
            except ParseError:
                results.append(parse_failure(item, "PARSE_FAILED"))
                continue
            results.append(item.model_copy(update={"parsed": parsed}))
        return sorted(results, key=lambda item: (item.device_name, item.command))

    @staticmethod
    def _validate_cardinality(request: BatchRequest, results: list[TaskResult]) -> None:
        expected = {
            (device.id, command): device
            for device in request.devices
            for command in request.commands
        }
        observed = [(item.device_id, item.command) for item in results]
        if len(observed) != len(set(observed)) or set(observed) != set(expected):
            raise RuntimeError("connector returned an invalid device-command result set")
        for item in results:
            device = expected[(item.device_id, item.command)]
            valid = (
                item.run_id == request.run_id
                and item.task_id == task_id(request.run_id, device.id, item.command)
                and item.device_name == device.name
                and item.platform == device.platform
                and item.backend == "nornir"
                and item.synthetic is False
            )
            if not valid:
                raise RuntimeError("connector returned inconsistent result metadata")


def build_inventory(request: BatchRequest, credential: Credential) -> Any:
    from nornir.core.inventory import ConnectionOptions, Defaults, Host, Inventory

    hosts: dict[str, Host] = {}
    connect_timeout = float(min(request.timeout_seconds, 60))
    strict_host_keys = os.getenv("EXECUTOR_STRICT_HOST_KEYS", "true").casefold() != "false"
    known_hosts = os.getenv("EXECUTOR_KNOWN_HOSTS")
    for device in request.devices:
        transport = str(device.custom_fields.get("connectionDriver", "scrapli"))
        platform = driver_for(device.platform, transport)
        hosts[device.id] = Host(
            name=device.id,
            hostname=device.management_address,
            platform=platform,
            username=credential.username,
            password=credential.password,
            connection_options={
                "scrapli": ConnectionOptions(
                    extras={
                        **scrapli_extras_for(device.platform),
                        "auth_strict_key": strict_host_keys,
                        "ssh_known_hosts_file": known_hosts or strict_host_keys,
                        "timeout_socket": connect_timeout,
                        "timeout_transport": connect_timeout,
                        "timeout_ops": float(request.timeout_seconds),
                    }
                ),
                "netmiko": ConnectionOptions(
                    extras={
                        "conn_timeout": connect_timeout,
                        "auth_timeout": connect_timeout,
                        "banner_timeout": connect_timeout,
                        "ssh_strict": strict_host_keys,
                        "system_host_keys": strict_host_keys,
                        "alt_host_keys": bool(known_hosts),
                        "alt_key_file": known_hosts or "",
                        "disabled_algorithms": {
                            category: list(algorithms)
                            for category, algorithms in NETMIKO_DISABLED_ALGORITHMS.items()
                        },
                    }
                ),
            },
            data={
                "opennv_name": device.name,
                "opennv_platform": device.platform,
                "transport": transport,
            },
        )
    return Inventory(hosts=hosts, groups={}, defaults=Defaults())


def parse_failure(item: TaskResult, code: str) -> TaskResult:
    messages = {
        "PARSE_FAILED": "device output did not match the admitted parser definition",
        "OUTPUT_TOO_LARGE": "device output exceeded the per-command byte limit",
        "OUTPUT_BUDGET_EXCEEDED": "batch output exceeded the response byte budget",
    }
    return item.model_copy(
        update={
            "state": "failed",
            "output": None,
            "parsed": None,
            "error": ResultError(code=code, message=messages[code], retryable=False),
        }
    )


def task_id(run_id: str, device_id: str, command: str) -> str:
    digest = hashlib.sha256(f"{run_id}\0{device_id}\0{command}".encode()).hexdigest()[:24]
    return f"task_{digest}"


def safe_error(error: BaseException | None) -> str:
    if error is None:
        return "command failed"
    # Connection libraries sometimes include usernames or targets in repr; expose only the type.
    return f"{type(error).__name__}: connection or command execution failed"


def is_timeout(error: BaseException | None) -> bool:
    if error is None:
        return False
    name = type(error).__name__.casefold()
    return "timeout" in name or "timedout" in name
