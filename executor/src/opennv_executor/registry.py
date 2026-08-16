from __future__ import annotations

from dataclasses import dataclass
from functools import lru_cache


@dataclass(frozen=True)
class DriverProfile:
    scrapli: str
    netmiko: str


DRIVERS: dict[str, DriverProfile] = {
    "cisco_ios": DriverProfile("cisco_iosxe", "cisco_ios"),
    "cisco_iosxe": DriverProfile("cisco_iosxe", "cisco_xe"),
    "cisco_nxos": DriverProfile("cisco_nxos", "cisco_nxos"),
    "cisco_iosxr": DriverProfile("cisco_iosxr", "cisco_xr"),
    "arista_eos": DriverProfile("arista_eos", "arista_eos"),
    "juniper_junos": DriverProfile("juniper_junos", "juniper_junos"),
    # Scrapli has no first-party/community F5 or Citrix network profile. Its
    # GenericDriver still provides bounded SSH command execution without
    # pretending an unavailable platform integration exists.
    "f5_tmos": DriverProfile("generic", "f5_tmsh"),
    "citrix_adc": DriverProfile("generic", "netscaler"),
}

GENERIC_SCRAPLI_PROMPT = r"^[^\r\n]{1,200}[#>][ \t]*$"


class DriverRegistryError(ValueError):
    pass


def driver_for(platform: str, transport: str) -> str:
    try:
        profile = DRIVERS[platform]
    except KeyError as exc:
        raise ValueError(f"unsupported platform {platform!r}") from exc
    if transport == "scrapli":
        return profile.scrapli
    if transport == "netmiko":
        return profile.netmiko
    raise ValueError(f"unsupported transport {transport!r}")


def scrapli_extras_for(platform: str) -> dict[str, str]:
    if driver_for(platform, "scrapli") == "generic":
        return {"comms_prompt_pattern": GENERIC_SCRAPLI_PROMPT}
    return {}


@lru_cache(maxsize=1)
def validate_driver_registry() -> None:
    """Resolve every declared driver without opening a network connection."""
    from netmiko.ssh_dispatcher import CLASS_MAPPER
    from scrapli import Scrapli
    from scrapli.driver import GenericDriver

    for platform, profile in DRIVERS.items():
        try:
            if profile.scrapli == "generic":
                GenericDriver(host="192.0.2.1", **scrapli_extras_for(platform))
            else:
                Scrapli(platform=profile.scrapli, host="192.0.2.1")
        except Exception as exc:
            raise DriverRegistryError(
                f"Scrapli driver {profile.scrapli!r} for {platform!r} is unavailable"
            ) from exc
        if profile.netmiko not in CLASS_MAPPER:
            raise DriverRegistryError(
                f"Netmiko driver {profile.netmiko!r} for {platform!r} is unavailable"
            )
