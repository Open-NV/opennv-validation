# Contributing

Thank you for improving the OpenNV executor. Changes to this worker can reach production
device management planes, so security and compatibility are part of correctness.

## Development checks

```bash
python -m venv .venv
source .venv/bin/activate
pip install -e '.[test]'
export OUTPUTFSM_PACK_ROOT="$(cd ../../outputfsm-packs && pwd)"
ruff format --check src tests
ruff check src tests
pytest
```

A pull request that changes command admission or parsing must include negative tests.
Parser changes must pass every fixture in the 160-definition core OutputFSM pack. Driver
changes must resolve both the Scrapli and Netmiko handler for all eight platforms.

Never add production device output without sanitizing hostnames, addresses, serials,
credentials, keys, community strings, user data, and customer identifiers. Use the
documentation address ranges in RFC 5737 and synthetic fixtures.

## Design constraints

- Preserve `POST /v1/execution/render` compatibility unless the contract is versioned.
- Preserve the shared CliSynth `OutputFSMBundle` digest and response contract. Reload
  changes must prove dedicated authentication, complete-bundle rollback, and old-or-new
  generation behavior under concurrency.
- Keep command execution read-only and exact-allowlist based.
- Keep parsing declarative, bounded, and free of `eval`, arbitrary Python, shell calls,
  and pack-supplied regular expressions.
- Keep credentials as references; never add secrets to a request, response, log, fixture,
  exception, or object representation.
- Do not reintroduce global request closures or shared mutable Nornir inventories.

Report security-sensitive findings privately as described in [SECURITY.md](SECURITY.md).
Contributions are accepted under the Apache License 2.0.
