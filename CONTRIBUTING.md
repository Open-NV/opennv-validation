# Contributing to OpenNV Validation

Thank you for helping make network validation safer and reproducible.

## Before you start

For a substantial feature, open a design issue describing the user problem,
trust boundary, API or pack-contract impact, migration path, and verification
plan. Security-sensitive fixes should follow [SECURITY.md](SECURITY.md), not a
public issue.

By submitting a contribution, you agree that it is licensed under Apache-2.0
and that you have the right to submit it. Do not include vendor-confidential
material, production device output, customer inventory, credentials, tokens,
or personal data.

## Development workflow

1. Fork the repository and create a focused branch.
2. Follow [docs/development-context.md](docs/development-context.md) and preserve
   the architecture invariants.
3. Add tests that fail without the change, including negative and bounded-input
   coverage when a trust boundary changes.
4. Run `make check` and the relevant integration or security targets.
5. Open a pull request with the problem, solution, compatibility impact, test
   evidence, and rollout or rollback considerations.

Keep changes scoped. Generated files and dependency locks should change only
when the contribution requires them. Do not weaken authentication, TLS/host-key
verification, command admission, parser bounds, or evidence lineage to make a
test pass.

## Commit and review expectations

- Use clear, imperative commit subjects.
- Keep public API and document contracts versioned.
- Call out breaking behavior and provide an upgrade path.
- Add or update operator documentation for configuration changes.
- Treat claims about scale, vendor compatibility, and production safety as
  testable statements that require linked evidence.

Maintainers may ask that cross-repository changes be split into coordinated
pull requests. All required checks and reviews must pass before merge.
