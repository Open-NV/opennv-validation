# Quickstart

This guide starts with the smallest truthful local setup, then adds the actual
OutputFSM emulator and real-device executor. Commands assume the repositories
are sibling directories.

## Prerequisites

- Go 1.26.6, or an older Go installation with automatic toolchain download
- Node.js 22 and npm
- Python 3.11 or newer
- Git
- MongoDB only when durable local history is required

Clone the application and content catalogs:

```bash
mkdir opennv-workspace && cd opennv-workspace
git clone https://github.com/open-nv/opennv-validation.git
git clone https://github.com/open-nv/outputfsm-packs.git
git clone https://github.com/open-nv/validation-packs.git
git clone https://github.com/open-nv/clisynth.git
```

## 1. Install development dependencies

```bash
cd opennv-validation
make bootstrap
make check
```

`make check` does not contact a device, start a container, or mutate pack
definitions.

## 2. Start OutputFSM emulation

In terminal one:

```bash
cd opennv-workspace/clisynth
OUTPUTFSM_ROOT="$(cd ../outputfsm-packs && pwd)" \
CLISYNTH_ADDR=127.0.0.1:8082 \
go run ./cmd/clisynth serve
```

Confirm readiness:

```bash
curl --fail http://127.0.0.1:8082/readyz
```

## 3. Start the validation API

In terminal two:

```bash
cd opennv-workspace/opennv-validation
OPENNV_DEMO_MODE=true \
CLISYNTH_URL=http://127.0.0.1:8082 \
OUTPUTFSM_PACK_ROOT="$(cd ../outputfsm-packs && pwd)" \
VALIDATION_PACK_ROOT="$(cd ../validation-packs && pwd)" \
go -C backend run ./cmd/server
```

Confirm the service is live and inspect whether it reports demo mode:

```bash
curl --fail http://127.0.0.1:8080/healthz
curl --fail http://127.0.0.1:8080/readyz
```

Demo mode uses ephemeral inventory and run history unless `MONGODB_URI` is set.
It is suitable for local UI and contract testing only.

## 4. Start the console

In terminal three:

```bash
cd opennv-workspace/opennv-validation/web
VITE_API_URL=http://127.0.0.1:8080/v1 \
VITE_DEMO_FALLBACK=false \
npm run dev -- --host 127.0.0.1
```

Open the address printed by Vite. Runs created in `emulated` mode now go through
CliSynth and return explicitly synthetic OutputFSM evidence.

## Durable local state

Start MongoDB separately, then add these variables to the API process:

```bash
MONGODB_URI=mongodb://127.0.0.1:27017 \
MONGODB_DATABASE=opennv
```

Do not expose an unauthenticated local database beyond the development host.

## Real-device execution

Read `executor/README.md` and `executor/SECURITY.md` first. Create distinct,
high-entropy service and reload tokens and a known-hosts file. Then run:

```bash
cd opennv-workspace/opennv-validation
python3 -m venv executor/.venv
executor/.venv/bin/pip install -e 'executor[test]'

OUTPUTFSM_PACK_ROOT="$(cd ../outputfsm-packs && pwd)" \
EXECUTOR_TOKEN='replace-with-random-secret' \
EXECUTOR_RELOAD_TOKEN='replace-with-another-random-secret' \
EXECUTOR_KNOWN_HOSTS='/absolute/path/to/ssh_known_hosts' \
executor/.venv/bin/uvicorn opennv_executor.app:app \
  --app-dir executor/src --host 127.0.0.1 --port 8081 --no-access-log
```

Restart the API outside demo mode with exact browser origin and role tokens:

```bash
OPENNV_ADMIN_TOKEN='replace-with-at-least-32-characters' \
OPENNV_OPERATOR_TOKEN='replace-with-a-distinct-operator-token' \
OPENNV_VIEWER_TOKEN='replace-with-a-distinct-viewer-token' \
ALLOWED_ORIGIN=http://127.0.0.1:5173 \
NORNIR_EXECUTOR_URL=http://127.0.0.1:8081 \
EXECUTOR_TOKEN='same-service-secret-used-by-the-executor' \
EXECUTOR_RELOAD_TOKEN='same-reload-secret-used-by-the-executor' \
OUTPUTFSM_PACK_ROOT="$(cd ../outputfsm-packs && pwd)" \
VALIDATION_PACK_ROOT="$(cd ../validation-packs && pwd)" \
go -C backend run ./cmd/server
```

The browser console can send one API token through `VITE_API_TOKEN` for local
development. Do not bake production secrets into a frontend build; terminate
interactive authentication through an appropriate identity-aware gateway.

Only inventory `credentialRef` values such as `env://LAB` cross the control
plane. Configure the matching executor-side secret variables described in its
README. Test with a non-production lab and read-only account before expanding
target selectors.
