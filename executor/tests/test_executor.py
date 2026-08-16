from __future__ import annotations

import json
import os
from concurrent.futures import ThreadPoolExecutor
from copy import deepcopy
from datetime import UTC, datetime
from pathlib import Path
from threading import Event

import pytest
import yaml
from fastapi.testclient import TestClient

from opennv_executor.app import create_app
from opennv_executor.models import BatchRequest, TaskResult
from opennv_executor.parser import ParseError, ParserRegistry, ParserRegistryError
from opennv_executor.registry import DRIVERS, driver_for
from opennv_executor.reload import (
    RELOAD_API_VERSION,
    RELOAD_KIND,
    ReloadConfigurationError,
    ReloadDocument,
    ReloadManager,
    compute_reload_digest,
)
from opennv_executor.runner import (
    NETMIKO_DISABLED_ALGORITHMS,
    AtomicParserRegistry,
    ExecutionService,
    build_inventory,
    safe_error,
    task_id,
)
from opennv_executor.secrets import Credential, EnvironmentSecretProvider

PACK_ROOT = Path(
    os.getenv(
        "OUTPUTFSM_PACK_ROOT",
        str(Path(__file__).resolve().parents[3] / "outputfsm-packs"),
    )
).resolve()
RELOAD_TOKEN = "unit-test-executor-reload-token-0123456789abcdef"


@pytest.fixture(scope="session")
def parser_registry() -> ParserRegistry:
    return ParserRegistry.load(PACK_ROOT)


def pack_fixture(platform: str, definition: str = "show_version") -> tuple[str, dict]:
    document = yaml.safe_load(
        (PACK_ROOT / "packs" / platform / "commands" / f"{definition}.yaml").read_text()
    )
    fixture = document["spec"]["fixtures"][0]
    return fixture["expected_output"], fixture["expected_result"]


def reload_documents() -> list[dict[str, str]]:
    return [
        {"source": path.relative_to(PACK_ROOT).as_posix(), "yaml": path.read_text()}
        for path in sorted(PACK_ROOT.glob("packs/*/commands/*.yaml"))
    ]


def refresh_reload_digest(bundle: dict) -> None:
    documents = [ReloadDocument.model_validate(item) for item in bundle["definitions"]]
    bundle["digest"] = compute_reload_digest(documents)


def reload_payload(revision: str = "git-0123456789abcdef") -> dict:
    documents = reload_documents()
    bundle = {
        "apiVersion": RELOAD_API_VERSION,
        "kind": RELOAD_KIND,
        "revision": revision,
        "complete": True,
        "expectedCount": len(documents),
        "digest": "",
        "definitions": documents,
    }
    refresh_reload_digest(bundle)
    return bundle


class FakeSecrets:
    def __init__(self) -> None:
        self.calls = 0

    def resolve(self, reference: str) -> Credential:
        self.calls += 1
        assert reference == "env://LAB"
        return Credential(username="tester", password="never-logged")


class FakeConnector:
    def __init__(self, output: str | None = None) -> None:
        fixture_output = pack_fixture("cisco_iosxe")[0]
        self.output = output if output is not None else "\n".join(fixture_output.splitlines()[1:])
        self.calls = 0

    def execute(self, request: BatchRequest, credential: Credential) -> list[TaskResult]:
        self.calls += 1
        assert credential.username == "tester"
        now = datetime.now(UTC)
        return [
            TaskResult(
                runId=request.run_id,
                taskId=task_id(request.run_id, request.devices[0].id, request.commands[0]),
                deviceId=request.devices[0].id,
                deviceName=request.devices[0].name,
                platform=request.devices[0].platform,
                command=request.commands[0],
                state="succeeded",
                output=self.output,
                startedAt=now,
                finishedAt=now,
            )
        ]


class EmptyConnector:
    def execute(self, request: BatchRequest, credential: Credential) -> list[TaskResult]:
        return []


class BlockingConnector(FakeConnector):
    def __init__(self, entered: Event, release: Event) -> None:
        super().__init__()
        self.entered = entered
        self.release = release

    def execute(self, request: BatchRequest, credential: Credential) -> list[TaskResult]:
        self.entered.set()
        assert self.release.wait(timeout=5)
        return super().execute(request, credential)


class GenerationRegistry:
    definition_count = 1

    def __init__(self, generation: str) -> None:
        self.generation = generation

    def admit(self, platforms: set[str], commands: list[str]) -> None:
        assert platforms == {"cisco_iosxe"}
        assert commands == ["show version"]

    def parse(self, platform: str, command: str, output: str) -> dict[str, str]:
        return {"generation": self.generation}


def payload() -> dict:
    return {
        "apiVersion": "v1",
        "requestId": "req-1",
        "runId": "run-1",
        "mode": "real",
        "inventoryRevision": "snapshot-1",
        "packRevision": "packs-1",
        "devices": [
            {
                "id": "dev-1",
                "name": "lab-iosxe-01",
                "platform": "cisco_iosxe",
                "managementAddress": "192.0.2.10",
                "role": "lab",
                "site": "lab",
                "status": "active",
            }
        ],
        "commands": ["show version"],
        "concurrency": 10,
        "timeoutSeconds": 30,
        "credentialRef": "env://LAB",
    }


def authenticated_client(
    monkeypatch: pytest.MonkeyPatch, service: ExecutionService
) -> tuple[TestClient, dict[str, str]]:
    monkeypatch.setenv("EXECUTOR_TOKEN", "unit-test-executor-token")
    return TestClient(create_app(service)), {"Authorization": "Bearer unit-test-executor-token"}


def test_all_platforms_have_both_connection_handlers() -> None:
    from netmiko.ssh_dispatcher import CLASS_MAPPER
    from scrapli import Scrapli
    from scrapli.driver import GenericDriver

    assert len(DRIVERS) == 8
    for platform in DRIVERS:
        scrapli_driver = driver_for(platform, "scrapli")
        netmiko_driver = driver_for(platform, "netmiko")
        if scrapli_driver == "generic":
            assert isinstance(GenericDriver(host="192.0.2.1"), GenericDriver)
        else:
            assert Scrapli(platform=scrapli_driver, host="192.0.2.1")
        assert netmiko_driver in CLASS_MAPPER


def test_disabled_netmiko_algorithms_are_real_paramiko_algorithm_names() -> None:
    from paramiko import Transport

    for category, disabled in NETMIKO_DISABLED_ALGORITHMS.items():
        supported = set(getattr(Transport, f"_preferred_{category}"))
        assert set(disabled) <= supported


def test_all_160_pack_fixtures_parse_to_normalized_results(
    parser_registry: ParserRegistry,
) -> None:
    paths = sorted(PACK_ROOT.glob("packs/*/commands/*.yaml"))
    assert len(paths) == 160
    assert parser_registry.definition_count == 160
    platform_counts: dict[str, int] = {}
    for path in paths:
        document = yaml.safe_load(path.read_text())
        platform = document["spec"]["platform"]
        platform_counts[platform] = platform_counts.get(platform, 0) + 1
        for fixture in document["spec"]["fixtures"]:
            assert (
                parser_registry.parse(
                    platform, document["spec"]["command"], fixture["expected_output"]
                )
                == fixture["expected_result"]
            )
    assert platform_counts == {platform: 20 for platform in sorted(DRIVERS)}


def test_parser_accepts_crlf_and_spacing_variation(parser_registry: ParserRegistry) -> None:
    output, expected = pack_fixture("cisco_iosxe")
    varied = output.replace("Software version          :", "Software version :").replace(
        "\n", "\r\n"
    )
    assert parser_registry.parse("cisco_iosxe", "show version", varied) == expected


def test_parser_accepts_connection_output_with_prompt_and_echo_stripped(
    parser_registry: ParserRegistry,
) -> None:
    output, expected = pack_fixture("cisco_iosxe")
    without_prompt = "\n".join(output.splitlines()[1:])
    assert parser_registry.parse("cisco_iosxe", "show version", without_prompt) == expected


def test_parser_rejects_output_not_in_the_declarative_grammar(
    parser_registry: ParserRegistry,
) -> None:
    with pytest.raises(ParseError, match="did not match"):
        parser_registry.parse("cisco_iosxe", "show version", "Cisco IOS XE native output")


def test_explicit_missing_pack_root_does_not_fall_back_to_a_sibling(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path
) -> None:
    missing = tmp_path / "not-a-pack"
    monkeypatch.setenv("OUTPUTFSM_PACK_ROOT", str(missing))
    with pytest.raises(ParserRegistryError, match="does not contain"):
        ParserRegistry.from_environment()


def test_parser_loads_yaml_and_yml_definition_extensions(tmp_path: Path) -> None:
    target = tmp_path / "packs" / "cisco_iosxe" / "commands" / "show_version.yml"
    target.parent.mkdir(parents=True)
    target.write_text((PACK_ROOT / "packs/cisco_iosxe/commands/show_version.yaml").read_text())
    assert ParserRegistry.load(tmp_path).definition_count == 1


def test_api_batch_returns_normalized_parsed_data(
    monkeypatch: pytest.MonkeyPatch, parser_registry: ParserRegistry
) -> None:
    service = ExecutionService(FakeConnector(), FakeSecrets(), parser_registry)
    client, headers = authenticated_client(monkeypatch, service)
    response = client.post("/v1/execution/render", json=payload(), headers=headers)
    assert response.status_code == 200, response.text
    body = response.json()
    assert body["requestId"] == "req-1"
    assert body["results"][0]["backend"] == "nornir"
    assert body["results"][0]["synthetic"] is False
    assert body["results"][0]["parsed"] == pack_fixture("cisco_iosxe")[1]


def test_parser_failure_fails_result_closed(
    monkeypatch: pytest.MonkeyPatch, parser_registry: ParserRegistry
) -> None:
    service = ExecutionService(FakeConnector("unrecognized output"), FakeSecrets(), parser_registry)
    client, headers = authenticated_client(monkeypatch, service)
    response = client.post("/v1/execution/render", json=payload(), headers=headers)
    assert response.status_code == 200
    result = response.json()["results"][0]
    assert result["state"] == "failed"
    assert result["output"] is None
    assert result["parsed"] is None
    assert result["error"]["code"] == "PARSE_FAILED"
    assert "unrecognized" not in result["error"]["message"]


@pytest.mark.parametrize(
    "command",
    [
        "reload",
        "configure terminal",
        "show version; reload",
        "show version && reload",
        "show version | redirect bootflash:loot",
        "show running-config",
    ],
)
def test_non_admitted_commands_are_rejected_before_secrets_or_network(
    monkeypatch: pytest.MonkeyPatch, parser_registry: ParserRegistry, command: str
) -> None:
    connector = FakeConnector()
    secrets = FakeSecrets()
    service = ExecutionService(connector, secrets, parser_registry)
    client, headers = authenticated_client(monkeypatch, service)
    request = payload()
    request["commands"] = [command]
    response = client.post("/v1/execution/render", json=request, headers=headers)
    assert response.status_code == 422
    assert secrets.calls == 0
    assert connector.calls == 0


def test_platform_aware_command_admission(
    monkeypatch: pytest.MonkeyPatch, parser_registry: ParserRegistry
) -> None:
    service = ExecutionService(FakeConnector(), FakeSecrets(), parser_registry)
    client, headers = authenticated_client(monkeypatch, service)
    request = payload()
    request["devices"][0]["platform"] = "f5_tmos"
    response = client.post("/v1/execution/render", json=request, headers=headers)
    assert response.status_code == 422
    assert "not admitted for platform" in response.json()["detail"]


def test_control_characters_and_duplicate_commands_fail_validation(
    monkeypatch: pytest.MonkeyPatch, parser_registry: ParserRegistry
) -> None:
    service = ExecutionService(FakeConnector(), FakeSecrets(), parser_registry)
    client, headers = authenticated_client(monkeypatch, service)
    for commands in (
        ["show version\nreload"],
        ["show version", "SHOW VERSION"],
    ):
        request = payload()
        request["commands"] = commands
        assert client.post("/v1/execution/render", json=request, headers=headers).status_code == 422


def test_token_auth_is_fail_closed_even_in_demo_mode(
    monkeypatch: pytest.MonkeyPatch, parser_registry: ParserRegistry
) -> None:
    monkeypatch.delenv("EXECUTOR_TOKEN", raising=False)
    monkeypatch.setenv("OPENNV_DEMO_MODE", "true")
    service = ExecutionService(FakeConnector(), FakeSecrets(), parser_registry)
    client = TestClient(create_app(service))
    assert client.get("/readyz").status_code == 503
    monkeypatch.setenv("EXECUTOR_TOKEN", "configured-token")
    assert client.get("/readyz").status_code == 401
    assert client.get("/readyz", headers={"Authorization": "Bearer wrong-token"}).status_code == 401
    ready = client.get("/readyz", headers={"Authorization": "Bearer configured-token"})
    assert ready.status_code == 200
    assert ready.json()["parserDefinitions"] == 160


def test_reload_route_is_absent_without_dedicated_token(
    monkeypatch: pytest.MonkeyPatch, parser_registry: ParserRegistry
) -> None:
    monkeypatch.delenv("EXECUTOR_RELOAD_TOKEN", raising=False)
    service = ExecutionService(FakeConnector(), FakeSecrets(), parser_registry)
    client = TestClient(create_app(service))
    response = client.put("/v1/admin/definitions", json={})
    assert response.status_code == 404


def test_reload_requires_dedicated_token_and_atomically_activates_complete_bundle(
    monkeypatch: pytest.MonkeyPatch, parser_registry: ParserRegistry
) -> None:
    monkeypatch.setenv("EXECUTOR_TOKEN", "unit-test-executor-token")
    monkeypatch.setenv("EXECUTOR_RELOAD_TOKEN", RELOAD_TOKEN)
    service = ExecutionService(FakeConnector(), FakeSecrets(), parser_registry)
    original = service.parser_snapshot
    client = TestClient(create_app(service))
    bundle = reload_payload()

    for authorization in (
        None,
        "Bearer wrong-reload-token-that-is-long-enough",
        "Bearer unit-test-executor-token",
    ):
        headers = {} if authorization is None else {"Authorization": authorization}
        response = client.put("/v1/admin/definitions", json=bundle, headers=headers)
        assert response.status_code == 401
        assert response.headers["www-authenticate"] == ('Bearer realm="opennv-executor-reload"')
        assert response.headers["cache-control"] == "no-store"
        assert service.parser_snapshot == original

    response = client.put(
        "/v1/admin/definitions",
        json=bundle,
        headers={"Authorization": f"Bearer {RELOAD_TOKEN}"},
    )
    assert response.status_code == 200, response.text
    assert response.headers["cache-control"] == "no-store"
    assert response.json() == {
        "apiVersion": RELOAD_API_VERSION,
        "revision": bundle["revision"],
        "count": 160,
        "digest": bundle["digest"],
    }
    activated = service.parser_snapshot
    assert activated.registry is not original.registry
    assert activated.registry.definition_count == 160
    assert activated.revision == bundle["revision"]
    assert activated.digest == bundle["digest"]

    ready = client.get("/readyz", headers={"Authorization": "Bearer unit-test-executor-token"})
    assert ready.json() == {
        "status": "ready",
        "parserDefinitions": 160,
        "parserRevision": bundle["revision"],
        "parserDigest": bundle["digest"],
    }


def test_reload_authenticates_before_reading_and_bounds_body(
    monkeypatch: pytest.MonkeyPatch, parser_registry: ParserRegistry
) -> None:
    monkeypatch.setenv("EXECUTOR_RELOAD_TOKEN", RELOAD_TOKEN)
    monkeypatch.setenv("EXECUTOR_RELOAD_MAX_BODY_BYTES", "1024")
    service = ExecutionService(FakeConnector(), FakeSecrets(), parser_registry)
    client = TestClient(create_app(service))
    oversized = b"x" * 1025

    unauthorized = client.put(
        "/v1/admin/definitions",
        content=oversized,
        headers={"Authorization": "Bearer wrong", "Content-Type": "application/json"},
    )
    assert unauthorized.status_code == 401

    too_large = client.put(
        "/v1/admin/definitions",
        content=oversized,
        headers={
            "Authorization": f"Bearer {RELOAD_TOKEN}",
            "Content-Type": "application/json",
        },
    )
    assert too_large.status_code == 413
    assert too_large.json()["error"]["code"] == "bundle_too_large"
    assert service.parser_registry is parser_registry


def test_reload_rejects_non_json_and_duplicate_json_keys(
    monkeypatch: pytest.MonkeyPatch, parser_registry: ParserRegistry
) -> None:
    monkeypatch.setenv("EXECUTOR_RELOAD_TOKEN", RELOAD_TOKEN)
    service = ExecutionService(FakeConnector(), FakeSecrets(), parser_registry)
    client = TestClient(create_app(service))
    auth = {"Authorization": f"Bearer {RELOAD_TOKEN}"}

    unsupported = client.put(
        "/v1/admin/definitions",
        content=b"{}",
        headers={**auth, "Content-Type": "text/plain"},
    )
    assert unsupported.status_code == 415
    assert unsupported.json()["error"]["code"] == "unsupported_media_type"

    duplicate = client.put(
        "/v1/admin/definitions",
        content=(
            b'{"apiVersion":"clisynth.opennv.io/v1alpha1",'
            b'"apiVersion":"clisynth.opennv.io/v1alpha1"}'
        ),
        headers={**auth, "Content-Type": "application/json"},
    )
    assert duplicate.status_code == 400
    assert duplicate.json()["error"]["code"] == "invalid_request"
    assert service.parser_registry is parser_registry


def test_invalid_reload_bundles_never_change_active_snapshot(
    monkeypatch: pytest.MonkeyPatch, parser_registry: ParserRegistry
) -> None:
    monkeypatch.setenv("EXECUTOR_RELOAD_TOKEN", RELOAD_TOKEN)
    service = ExecutionService(FakeConnector(), FakeSecrets(), parser_registry)
    client = TestClient(create_app(service))
    headers = {"Authorization": f"Bearer {RELOAD_TOKEN}"}
    original = service.parser_snapshot

    invalid_bundles: list[dict] = []

    incomplete = reload_payload("incomplete")
    incomplete["complete"] = False
    invalid_bundles.append(incomplete)

    wrong_count = reload_payload("wrong-count")
    wrong_count["expectedCount"] -= 1
    invalid_bundles.append(wrong_count)

    coerced_count = reload_payload("coerced-count")
    coerced_count["expectedCount"] = str(coerced_count["expectedCount"])
    invalid_bundles.append(coerced_count)

    wrong_digest = reload_payload("wrong-digest")
    wrong_digest["digest"] = "sha256:" + "0" * 64
    invalid_bundles.append(wrong_digest)

    duplicate_source = reload_payload("duplicate-source")
    duplicate_source["definitions"].append(deepcopy(duplicate_source["definitions"][0]))
    duplicate_source["expectedCount"] += 1
    refresh_reload_digest(duplicate_source)
    invalid_bundles.append(duplicate_source)

    invalid_yaml = reload_payload("invalid-yaml")
    invalid_yaml["definitions"][0]["yaml"] = "not: [valid"
    refresh_reload_digest(invalid_yaml)
    invalid_bundles.append(invalid_yaml)

    invalid_source = reload_payload("invalid-source")
    invalid_source["definitions"][0]["source"] = "packs/cisco_iosxe/commands/invalid\x00.yaml"
    refresh_reload_digest(invalid_source)
    invalid_bundles.append(invalid_source)

    for bundle in invalid_bundles:
        response = client.put("/v1/admin/definitions", json=bundle, headers=headers)
        assert response.status_code == 422, response.text
        assert response.json()["error"]["code"] == "invalid_bundle"
        assert service.parser_snapshot == original

    invalid_utf8 = reload_payload("invalid-utf8")
    invalid_utf8["definitions"][0]["yaml"] = "\ud800"
    invalid_utf8["digest"] = "sha256:" + "0" * 64
    response = client.put(
        "/v1/admin/definitions",
        content=json.dumps(invalid_utf8).encode("ascii"),
        headers={**headers, "Content-Type": "application/json"},
    )
    assert response.status_code == 422
    assert service.parser_snapshot == original


def test_reload_configuration_requires_independent_high_entropy_token(
    monkeypatch: pytest.MonkeyPatch, parser_registry: ParserRegistry
) -> None:
    with pytest.raises(ReloadConfigurationError, match="between 32 and 4096"):
        ReloadManager("too-short")
    with pytest.raises(ReloadConfigurationError, match="visible ASCII"):
        ReloadManager("x" * 31 + " ")

    reused = "same-executor-and-reload-token-0123456789abcdef"
    monkeypatch.setenv("EXECUTOR_TOKEN", reused)
    monkeypatch.setenv("EXECUTOR_RELOAD_TOKEN", reused)
    service = ExecutionService(FakeConnector(), FakeSecrets(), parser_registry)
    with pytest.raises(ReloadConfigurationError, match="must not reuse"):
        create_app(service)


def test_reload_digest_contract_is_order_independent_and_length_delimited() -> None:
    documents = [
        ReloadDocument(source="packs/b/commands/two.yaml", yaml="two\n"),
        ReloadDocument(source="packs/a/commands/one.yaml", yaml="one\n"),
    ]
    expected = "sha256:f60d132a939d2ba8f13d519ac4c1be56b6aaa76e11996d3dcd47eed77ef5011e"
    assert compute_reload_digest(documents) == expected
    assert compute_reload_digest(list(reversed(documents))) == expected


def test_registry_snapshot_metadata_is_atomic_under_concurrent_swaps() -> None:
    old = GenerationRegistry("old")
    new = GenerationRegistry("new")
    registry = AtomicParserRegistry(old)  # type: ignore[arg-type]
    allowed = {
        (id(old), "startup", ""),
        (id(old), "old", "sha256:old"),
        (id(new), "new", "sha256:new"),
    }

    def replace_many() -> None:
        for _ in range(2_000):
            registry.replace(new, revision="new", digest="sha256:new")  # type: ignore[arg-type]
            registry.replace(old, revision="old", digest="sha256:old")  # type: ignore[arg-type]

    def read_many() -> set[tuple[int, str, str]]:
        observed = set()
        for _ in range(4_000):
            snapshot = registry.snapshot()
            observed.add((id(snapshot.registry), snapshot.revision, snapshot.digest))
        return observed

    with ThreadPoolExecutor(max_workers=5) as pool:
        writer = pool.submit(replace_many)
        readers = [pool.submit(read_many) for _ in range(4)]
        writer.result()
        observed = set().union(*(future.result() for future in readers))
    assert observed <= allowed


def test_in_flight_execution_uses_one_complete_parser_generation() -> None:
    entered = Event()
    release = Event()
    old = GenerationRegistry("old")
    new = GenerationRegistry("new")
    service = ExecutionService(
        BlockingConnector(entered, release),
        FakeSecrets(),
        old,  # type: ignore[arg-type]
    )
    request = BatchRequest.model_validate(payload())

    with ThreadPoolExecutor(max_workers=1) as pool:
        future = pool.submit(service.execute, request)
        assert entered.wait(timeout=5)
        service.replace_parser_registry(  # type: ignore[arg-type]
            new, revision="next", digest="sha256:next"
        )
        release.set()
        result = future.result(timeout=5)

    assert result[0].parsed == {"generation": "old"}
    assert service.parser_registry is new


def test_missing_parser_registry_is_healthy_but_not_ready(
    monkeypatch: pytest.MonkeyPatch, tmp_path: Path
) -> None:
    monkeypatch.setenv("OUTPUTFSM_PACK_ROOT", str(tmp_path / "missing"))
    monkeypatch.setenv("EXECUTOR_TOKEN", "configured-token")
    client = TestClient(create_app())
    headers = {"Authorization": "Bearer configured-token"}
    assert client.get("/healthz").status_code == 200
    assert client.get("/readyz", headers=headers).status_code == 503
    assert client.post("/v1/execution/render", json=payload(), headers=headers).status_code == 503


def test_connector_result_cardinality_is_enforced(parser_registry: ParserRegistry) -> None:
    service = ExecutionService(EmptyConnector(), FakeSecrets(), parser_registry)
    with pytest.raises(RuntimeError, match="invalid device-command result set"):
        service.execute(BatchRequest.model_validate(payload()))


def test_duplicate_device_ids_fail_validation() -> None:
    request = payload()
    request["devices"].append(deepcopy(request["devices"][0]))
    with pytest.raises(ValueError, match="device ids must be unique"):
        BatchRequest.model_validate(request)


def test_request_local_inventories_isolate_targets_and_credentials() -> None:
    first = payload()
    second = payload()
    second["requestId"] = "req-2"
    second["runId"] = "run-2"
    second["devices"][0]["id"] = "dev-2"
    second["devices"][0]["name"] = "lab-iosxe-02"
    second["devices"][0]["managementAddress"] = "192.0.2.20"
    first_request = BatchRequest.model_validate(first)
    second_request = BatchRequest.model_validate(second)

    first_inventory = build_inventory(first_request, Credential("first-user", "first-secret"))
    second_inventory = build_inventory(second_request, Credential("second-user", "second-secret"))

    assert set(first_inventory.hosts) == {"dev-1"}
    assert set(second_inventory.hosts) == {"dev-2"}
    assert first_inventory.hosts["dev-1"].hostname == "192.0.2.10"
    assert second_inventory.hosts["dev-2"].hostname == "192.0.2.20"
    assert first_inventory.hosts["dev-1"].username == "first-user"
    assert second_inventory.hosts["dev-2"].username == "second-user"
    assert first_inventory.hosts["dev-1"].password == "first-secret"
    assert second_inventory.hosts["dev-2"].password == "second-secret"
    scrapli_options = first_inventory.hosts["dev-1"].get_connection_parameters("scrapli")
    netmiko_options = first_inventory.hosts["dev-1"].get_connection_parameters("netmiko")
    assert scrapli_options.extras["auth_strict_key"] is True
    assert scrapli_options.extras["timeout_ops"] == 30.0
    assert netmiko_options.extras["ssh_strict"] is True
    assert netmiko_options.extras["conn_timeout"] == 30.0
    assert "ssh-rsa" in netmiko_options.extras["disabled_algorithms"]["keys"]
    assert "ssh-rsa" in netmiko_options.extras["disabled_algorithms"]["pubkeys"]
    assert "diffie-hellman-group1-sha1" in netmiko_options.extras["disabled_algorithms"]["kex"]


def test_concurrent_inventory_builds_do_not_share_state() -> None:
    def build(index: int) -> tuple[str, str, str]:
        request = payload()
        request["requestId"] = f"req-{index}"
        request["runId"] = f"run-{index}"
        request["devices"][0]["id"] = f"dev-{index}"
        request["devices"][0]["managementAddress"] = f"192.0.2.{index}"
        inventory = build_inventory(
            BatchRequest.model_validate(request), Credential(f"user-{index}", f"secret-{index}")
        )
        host = inventory.hosts[f"dev-{index}"]
        return host.hostname, host.username, host.password

    with ThreadPoolExecutor(max_workers=16) as pool:
        results = list(pool.map(build, range(1, 65)))
    assert results == [
        (f"192.0.2.{index}", f"user-{index}", f"secret-{index}") for index in range(1, 65)
    ]


def test_environment_credentials_are_references_only(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setenv("OPENNV_CREDENTIAL_LAB_USERNAME", "automation")
    monkeypatch.setenv("OPENNV_CREDENTIAL_LAB_PASSWORD", "top-secret")
    credential = EnvironmentSecretProvider().resolve("env://LAB")
    assert credential == Credential("automation", "top-secret")
    assert "top-secret" not in repr(credential)
    with pytest.raises(ValueError, match="only env://"):
        EnvironmentSecretProvider().resolve("vault://LAB")


def test_connection_errors_are_redacted() -> None:
    error = RuntimeError("password=top-secret target=192.0.2.10")
    message = safe_error(error)
    assert "top-secret" not in message
    assert "192.0.2.10" not in message
    assert message == "RuntimeError: connection or command execution failed"


def test_invalid_connection_driver_fails_request_validation() -> None:
    request = payload()
    request["devices"][0]["customFields"] = {"connectionDriver": "shell"}
    with pytest.raises(ValueError, match="must be scrapli or netmiko"):
        BatchRequest.model_validate(request)
