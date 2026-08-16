from __future__ import annotations

import os
import re
from dataclasses import dataclass, field


@dataclass(frozen=True)
class Credential:
    username: str
    password: str = field(repr=False)


class EnvironmentSecretProvider:
    """Demo resolver; production deployments should inject a vault-backed provider."""

    def resolve(self, reference: str) -> Credential:
        if not reference.startswith("env://"):
            raise ValueError("this worker accepts only env:// credential references")
        name = reference.removeprefix("env://")
        if not re.fullmatch(r"[A-Za-z][A-Za-z0-9_]{0,63}", name):
            raise ValueError("invalid credential reference")
        username = os.getenv(f"OPENNV_CREDENTIAL_{name.upper()}_USERNAME")
        password = os.getenv(f"OPENNV_CREDENTIAL_{name.upper()}_PASSWORD")
        if not username or not password:
            raise ValueError(f"credential reference {reference!r} is not configured")
        return Credential(username=username, password=password)
