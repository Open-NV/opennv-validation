# Development context

This file is the short orientation contract for contributors and coding agents.

## Ownership

- `backend/`: Go control plane and HTTP API.
- `web/`: React/TypeScript console. It must display persisted API evidence and
  clearly label demo or synthetic data; do not invent operational metrics.
- `executor/`: Python Nornir data plane for admitted read-only commands.
- `examples/`: synthetic, documentation-safe integration inputs.
- `.github/`, root `Makefile`, and root governance files: repository-wide
  release and contribution policy.

OutputFSM definitions, validation definitions, CliSynth, shared contracts, and
deployment composition are maintained in their own sibling repositories.

## Non-negotiable invariants

1. A run is pinned to immutable inventory and pack revisions.
2. One expected device-command task produces one persisted result; cardinality
   mismatches fail closed.
3. Real and synthetic backends never silently substitute for each other.
4. Synthetic evidence is labeled `synthetic: true` end to end.
5. Commands must be exact catalog entries or aliases for the selected platform.
6. Requests carry credential references, never credential material.
7. Pack and repository activation is complete, validated, and atomic.
8. User-visible counts and status come from the API or are explicitly presented
   as unavailable/demo values.
9. New network, filesystem, Git, expression, and parsing inputs require explicit
   bounds and fail-closed tests.

## Required checks

Run `make check` before a pull request. Run the component-specific security and
integration tests appropriate to the change. The root GitHub workflows are the
authoritative merge gates; nested component workflow files are not discovered
by GitHub Actions.

Changes spanning an API shape must update the shared contract repository first
or in a coordinated revision, then update backend, web adapter, executor or
CliSynth consumers, fixtures, and documentation together.

## Repository hygiene

Do not commit dependency directories, virtual environments, test output, build
artifacts, credentials, production inventory, raw production CLI output, or
reachable management addresses. Use RFC documentation networks and wholly
synthetic names, serials, and observations.

Avoid unrelated generated rewrites. Preserve contributor changes already in the
working tree, and explain any deliberate compatibility break in the pull
request.
