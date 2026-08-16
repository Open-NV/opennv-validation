# Security Policy

## Reporting a vulnerability

Do not open a public issue for a suspected credential leak, authentication bypass,
command-admission bypass, parser denial of service, or device-target isolation defect.
Use GitHub's private vulnerability reporting feature for the OpenNV executor repository.
Include the affected version, reproduction steps, impact, and any proposed mitigation.

Do not include production credentials, device output, customer inventory, or reachable
management addresses in a report. Use documentation-only example addresses and redacted
fixtures.

## Supported versions

Until the first stable release, security fixes are applied to the latest `main` revision.
Operators should pin an immutable commit and update after reviewing release notes.

## Deployment boundary

The service is not an internet-facing API. Run it on a private control network with an
authenticated control-plane caller, a restricted device egress network, read-only device
accounts, and externally managed secrets. A healthy process is not ready unless both the
bearer token and OutputFSM parser registry are configured.

## Administrative parser activation

`EXECUTOR_RELOAD_TOKEN` protects the optional atomic registry replacement endpoint. It
must be 32--4,096 visible ASCII bytes, must be generated and stored as a separate service
secret, and cannot equal `EXECUTOR_TOKEN`. When it is unset, the route is not registered.
Rotate it independently of user, device, GitHub, and execution credentials.

Reload authentication is checked before reading the bounded body. Only complete,
counted, SHA-256-addressed bundles are accepted. Every path and YAML document is
validated and every parser is compiled before the immutable registry reference changes.
A rejected bundle leaves the active snapshot intact, and in-flight batches retain their
original complete generation. Keep this endpoint on the private control network and
allow only the trusted GitOps activation service to reach it.

## Dependency advisory note

As of August 2026, Netmiko 4.7 constrains Paramiko to `<5`; that resolves to Paramiko
4.0, which vulnerability databases flag as `PYSEC-2026-2858` / `CVE-2026-44405` for
allowing SHA-1 RSA signatures. Paramiko 5 removes that support but is outside Netmiko's
declared compatibility range.

The executor mitigates the affected path in every Netmiko connection by disabling the
`ssh-rsa` host-key and public-key algorithms, all SHA-1 key exchanges, and SHA-1/MD5
MACs through Paramiko's `disabled_algorithms` option. Do not remove that configuration to
support a legacy device. Prefer Scrapli or upgrade to a Netmiko release compatible with
Paramiko 5 when one is available. Package scanners will continue to report the installed
Paramiko version even though the affected algorithms are disabled at runtime.
