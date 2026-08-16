# OpenNV Nornir Executor

The OpenNV executor is the bounded, authenticated data-plane worker for real-device
read-only command execution. The Go control plane owns global scheduling and sends
immutable inventory shards to this service. Each request gets a fresh in-memory Nornir
inventory and a threaded runner backed by Scrapli or Netmiko.

The worker supports the eight OpenNV launch platforms:

- Cisco IOS, IOS XE, NX-OS, and IOS XR
- Arista EOS
- Juniper Junos
- F5 BIG-IP TMOS
- Citrix ADC

Scrapli has no dedicated F5 or Citrix platform profile, so those two platforms use its
bounded `GenericDriver`; their Netmiko mappings use the native `f5_tmsh` and `netscaler`
drivers. A device can select `customFields.connectionDriver: netmiko`; the default is
`scrapli`. Certify prompt handling for your load-balancer release before production use.

## Security model

The executor is intentionally fail closed:

- `EXECUTOR_TOKEN` is mandatory for readiness and execution. `OPENNV_DEMO_MODE` does
  not bypass authentication.
- Parser activation uses a separate `EXECUTOR_RELOAD_TOKEN` of 32--4,096 visible
  ASCII bytes. Reusing `EXECUTOR_TOKEN` is a startup configuration error, and the
  administrative route does not exist when the reload token is unset.
- Request bodies contain only `env://NAME` credential references. They never carry a
  username, password, or key. Password fields are excluded from credential repr output.
- The worker admits only exact commands or aliases declared for that device platform
  in the mounted `outputfsm-packs` repository. Configuration commands, command
  concatenation, redirection, unregistered pipelines, and control characters are
  rejected before credentials are resolved or a connection is opened.
- Static OutputFSM template text is escaped. Pack files cannot inject Python, regular
  expressions, shell syntax, or general-purpose templates into the parser.
- A successful connection-library result becomes an OpenNV success only when its output
  parses into the pack's normalized `result_schema`. Parser mismatches fail the task.
- Connection failures are redacted; exception messages that may contain usernames,
  targets, or library connection strings are not returned.
- SSH host-key verification is enabled by default for both transports. Mount a known-hosts
  file and set `EXECUTOR_KNOWN_HOSTS`; an explicit `EXECUTOR_STRICT_HOST_KEYS=false` is
  available only for isolated labs and is not appropriate for production.
- Netmiko connections disable `ssh-rsa`, SHA-1 key exchange, and SHA-1/MD5 MACs. Legacy
  devices that cannot negotiate modern SSH algorithms fail closed instead of weakening
  the worker; see [SECURITY.md](SECURITY.md) for the current Paramiko advisory note.
- Requests are limited to 10,000 devices, 100 commands, 100,000 device-command tasks,
  1,000 workers, and bounded operation timeouts. Output is limited to 4 MiB per command
  and 64 MiB per response.

Deploy the executor on a private control network. Restrict its device-facing network
with egress policy to managed address ranges, use least-privilege read-only accounts,
and source tokens and credentials from an orchestrator secret manager.

Scrapli and Netmiko buffer a command response before the executor can apply its response
byte limits. A production scheduler should use smaller shards, and the worker container
must have a memory limit so a faulty device cannot create unbounded process impact.

## OutputFSM normalization

Set `OUTPUTFSM_PACK_ROOT` to the root of the actual
[`outputfsm-packs`](../../outputfsm-packs) checkout. At startup, the worker loads and
strictly validates every `packs/<platform>/commands/*.yaml` definition. The current core
pack contains 160 definitions: 20 commands for each of eight platforms.

For an admitted response the worker uses the pack as a reverse grammar:

1. Literal template text and whitespace are matched literally (with flexible horizontal
   spacing and CRLF normalization).
2. `${variable}` positions become bounded line captures. No pack-supplied regex executes.
3. Captures are converted according to `result_schema` types and reversible generators
   such as `yes_no`, `percent`, and `uptime_human`.
4. Values are written to normalized paths such as `system.os_version`.

Both the complete fixture form and the form with its prompt/command-echo line removed are
admitted, because Scrapli and Netmiko normally strip that line from command results.

The included pack templates are deterministic OpenNV fixture grammars, not a complete
model of every native vendor software release and localization. Native output that does
not match an admitted grammar fails with `PARSE_FAILED`; it is never treated as validated.
Before enabling a platform in production, certify its OS versions against captured,
sanitized device output and extend the declarative pack grammar where necessary. Do not
replace this guard with `eval`, arbitrary Python, or unbounded user regex.

## Atomic GitOps pack reload

Set a dedicated high-entropy token to enable `PUT /v1/admin/definitions`:

```bash
export EXECUTOR_RELOAD_TOKEN="$(openssl rand -hex 32)"
```

The endpoint accepts the same complete `OutputFSMBundle` sent to CliSynth. This lets
the backend validate one repository snapshot and activate those exact YAML bytes in
both the synthetic and real execution data planes:

```json
{
  "apiVersion": "clisynth.opennv.io/v1alpha1",
  "kind": "OutputFSMBundle",
  "revision": "f2c47bd88d7a04a13f95c7dc2a458f5192e2f301",
  "complete": true,
  "expectedCount": 160,
  "digest": "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
  "definitions": [
    {
      "source": "packs/cisco_ios/commands/show_version.yaml",
      "yaml": "apiVersion: opennv.io/v1alpha1\nkind: OutputFSM\n..."
    }
  ]
}
```

`source` must be exactly `packs/<platform>/commands/<name>.yaml` (or `.yml`), and
`yaml` is the unmodified UTF-8 file content. The lowercase digest is SHA-256 over
documents sorted lexically by `source`. For each document, hash the unsigned 64-bit
big-endian source byte length, the source UTF-8 bytes, the unsigned 64-bit big-endian
YAML byte length, and the exact YAML bytes, in that order.

Authentication happens before the request body is read. The worker then enforces the
complete flag, count, digest, clean paths, a 2 MiB per-definition limit, a 10,000-file
limit, and a 32 MiB default body limit. It strictly loads and compiles every definition
into a candidate registry before one locked pointer swap. Any failure leaves the active
snapshot unchanged. An in-flight execution batch retains one immutable registry
reference, so it observes either the complete old generation or the complete new one.

A successful activation returns:

```json
{
  "apiVersion": "clisynth.opennv.io/v1alpha1",
  "revision": "f2c47bd88d7a04a13f95c7dc2a458f5192e2f301",
  "count": 160,
  "digest": "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
}
```

Send `Authorization: Bearer $EXECUTOR_RELOAD_TOKEN` and `Content-Type:
application/json`. Responses use `Cache-Control: no-store`; status codes are `401` for
invalid reload authentication, `413` for an oversized body, `415` for a non-JSON media
type, and `400`/`422` for malformed or invalid bundles. Configuration limits are
`EXECUTOR_RELOAD_MAX_BODY_BYTES` (maximum 256 MiB) and
`EXECUTOR_RELOAD_MAX_DEFINITIONS` (maximum 10,000).

## Local development

Python 3.11 or newer is required.

```bash
cd opennv-validation/executor
python -m venv .venv
source .venv/bin/activate
pip install -e '.[test]'
export OUTPUTFSM_PACK_ROOT="$(cd ../../outputfsm-packs && pwd)"
ruff check src tests
pytest
```

The exhaustive pack test loads all 160 definitions and parses every included fixture to
its expected normalized result. Isolation tests also build sequential and concurrent
inventories with different targets and credentials to prevent cross-request reuse.

## Run

```bash
export OUTPUTFSM_PACK_ROOT="$(cd ../../outputfsm-packs && pwd)"
export EXECUTOR_TOKEN='replace-from-secret-manager'
export EXECUTOR_RELOAD_TOKEN='replace-with-a-distinct-random-token'
export OPENNV_CREDENTIAL_LAB_USERNAME='automation-user'
export OPENNV_CREDENTIAL_LAB_PASSWORD='replace-from-secret-manager'
export EXECUTOR_KNOWN_HOSTS='/etc/opennv/ssh_known_hosts'
uvicorn opennv_executor.app:app --host 0.0.0.0 --port 8081 --no-access-log
```

Health is intentionally unauthenticated and contains no sensitive state:

```bash
curl http://127.0.0.1:8081/healthz
curl -H "Authorization: Bearer $EXECUTOR_TOKEN" http://127.0.0.1:8081/readyz
```

Readiness returns the loaded parser definition count. A missing token or parser catalog
returns HTTP 503.

Example execution request:

```bash
curl -sS http://127.0.0.1:8081/v1/execution/render \
  -H "Authorization: Bearer $EXECUTOR_TOKEN" \
  -H 'Content-Type: application/json' \
  --data @request.json
```

`timeoutSeconds` is applied to each Scrapli operation and each Netmiko read operation;
connection establishment is capped at the lesser of that value and 60 seconds.

## Container

The image deliberately does not bake a mutable pack checkout into the service. Mount a
pinned, read-only pack revision and pass its path:

```bash
docker run --rm -p 8081:8081 \
  -e OUTPUTFSM_PACK_ROOT=/packs \
  -e EXECUTOR_TOKEN \
  -e EXECUTOR_RELOAD_TOKEN \
  -e OPENNV_CREDENTIAL_LAB_USERNAME \
  -e OPENNV_CREDENTIAL_LAB_PASSWORD \
  -v "$PWD/../../outputfsm-packs:/packs:ro" \
  opennv-executor:local
```

For production, replace the environment resolver with a Vault, cloud secret manager, or
workload-identity-backed `SecretProvider` implementation while preserving the public
`credentialRef` contract.

## API compatibility

The public endpoint remains `POST /v1/execution/render`, with the existing `BatchRequest`
and `BatchResponse` JSON shapes. Results remain one-per-device-per-command and are sorted
by device name and command. Real results always report `backend: "nornir"` and
`synthetic: false`. The optional administrative `PUT /v1/admin/definitions` contract is
byte-for-byte compatible with the production OutputFSM bundle contract documented above.

## License

Apache License 2.0. See [LICENSE](LICENSE).
