from __future__ import annotations

import json
import math
import os
import re
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import yaml

SUPPORTED_API_VERSION = "opennv.io/v1alpha1"
SUPPORTED_KIND = "OutputFSM"
SUPPORTED_PLATFORMS = frozenset(
    {
        "cisco_ios",
        "cisco_iosxe",
        "cisco_nxos",
        "cisco_iosxr",
        "arista_eos",
        "juniper_junos",
        "f5_tmos",
        "citrix_adc",
    }
)

MAX_PACK_FILES = 10_000
MAX_PACK_BYTES = 2 * 1024 * 1024
MAX_TEMPLATE_BYTES = 256_000
MAX_OUTPUT_BYTES = 4 * 1024 * 1024
MAX_CAPTURE_CHARS = 65_536
MAX_VARIABLES = 256
MAX_RESULT_FIELDS = 256
MAX_COMMAND_LENGTH = 512

_TOKEN = re.compile(r"\$\{([A-Za-z_][A-Za-z0-9_]*)\}")
_VARIABLE_NAME = re.compile(r"^[A-Za-z_][A-Za-z0-9_]*$")
_SOURCE_PATH = re.compile(r"^inventory\.[a-z][A-Za-z0-9_]*(?:\.[a-z][A-Za-z0-9_]*)*$")
_RESULT_PATH = re.compile(r"^[a-z][a-z0-9_]*(?:\.[a-z][a-z0-9_]*)+$")
_INTEGER = re.compile(r"^[+-]?\d+$")
_NUMBER = re.compile(r"^[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?$")
_UPTIME = re.compile(r"^(?:(\d+)d\s+)?(\d{1,2}):(\d{2}):(\d{2})$")
_SPACE = re.compile(r"[ \t]+")
_CONTROL = re.compile(r"[\x00-\x1f\x7f]")
_UNSAFE_META = re.compile(r"[;&><`\\$(){}\[\]]")

_TOP_LEVEL_KEYS = frozenset({"apiVersion", "kind", "metadata", "spec"})
_METADATA_KEYS = frozenset({"id", "title", "description", "license", "synthetic", "category"})
_SPEC_KEYS = frozenset(
    {
        "platform",
        "platform_aliases",
        "command",
        "aliases",
        "variables",
        "template",
        "result_schema",
        "fixtures",
    }
)
_VARIABLE_KEYS = frozenset({"source", "literal", "generator"})
_GENERATOR_KEYS = frozenset({"name", "source", "precision", "separator"})
_RESULT_KEYS = frozenset({"path", "type", "source"})
_RESULT_TYPES = frozenset({"string", "integer", "number", "boolean", "array", "object"})
_REVERSIBLE_GENERATORS = frozenset(
    {"identity", "uptime_human", "yes_no", "up_down", "on_off", "percent", "join"}
)


class ParserRegistryError(ValueError):
    """A safe, operator-facing OutputFSM registry error."""


class ParseError(ValueError):
    """A response did not match its admitted declarative parser."""


@dataclass(frozen=True)
class VariableRule:
    source: str | None
    literal: Any
    has_literal: bool
    generator: str | None
    separator: str


@dataclass(frozen=True)
class ResultField:
    path: str
    value_type: str
    source: str
    variable: str
    generator: str | None
    separator: str


@dataclass(frozen=True)
class ParserDefinition:
    platform: str
    command: str
    aliases: tuple[str, ...]
    template: str
    variables: dict[str, VariableRule]
    result_fields: tuple[ResultField, ...]
    patterns: tuple[re.Pattern[str], ...]
    source: str

    def parse(self, output: str) -> dict[str, Any]:
        if not isinstance(output, str):
            raise ParseError("device output must be text")
        if len(output.encode("utf-8", errors="replace")) > MAX_OUTPUT_BYTES:
            raise ParseError("device output exceeds the parser byte limit")

        normalized = _normalize_output(output)
        match = None
        for pattern in self.patterns:
            match = pattern.fullmatch(normalized)
            if match is not None:
                break
        if match is None:
            raise ParseError("device output did not match the admitted parser definition")
        if any(
            len(capture) > MAX_CAPTURE_CHARS
            for capture in match.groupdict().values()
            if capture is not None
        ):
            raise ParseError("captured value exceeds the parser character limit")

        result: dict[str, Any] = {}
        for field in self.result_fields:
            captured = match.group(field.variable)
            value = _convert_value(
                captured,
                value_type=field.value_type,
                generator=field.generator,
                separator=field.separator,
            )
            _set_result_path(result, field.path, value)
        return result


class ParserRegistry:
    """Strict allowlist and reverse parser loaded from OpenNV OutputFSM packs.

    Pack templates are treated as data. Static text is escaped before a regular
    expression is compiled, so packs cannot inject executable code or arbitrary
    regular expressions into this worker.
    """

    def __init__(self, definitions: list[ParserDefinition], root: Path) -> None:
        if not definitions:
            raise ParserRegistryError("no OutputFSM parser definitions were loaded")
        self.root = root
        self._definitions: dict[tuple[str, str], ParserDefinition] = {}
        self._canonical: dict[tuple[str, str], str] = {}
        for definition in definitions:
            for command in (definition.command, *definition.aliases):
                key = (definition.platform, _command_key(command))
                if key in self._definitions:
                    raise ParserRegistryError(
                        f"duplicate command or alias {command!r} for {definition.platform!r}"
                    )
                self._definitions[key] = definition
                self._canonical[key] = definition.command

    @classmethod
    def from_environment(cls) -> ParserRegistry:
        configured = os.getenv("OUTPUTFSM_PACK_ROOT")
        if configured:
            candidate = Path(configured)
            if (candidate / "packs").is_dir():
                return cls.load(candidate)
            raise ParserRegistryError("OUTPUTFSM_PACK_ROOT does not contain an OutputFSM pack")
        for candidate in _default_pack_roots():
            if (candidate / "packs").is_dir():
                return cls.load(candidate)
        raise ParserRegistryError("OUTPUTFSM_PACK_ROOT is required and no sibling pack was found")

    @classmethod
    def load(cls, root: str | Path) -> ParserRegistry:
        pack_root = Path(root).expanduser().resolve()
        commands_root = pack_root / "packs"
        if not commands_root.is_dir():
            raise ParserRegistryError("pack root must contain packs/<platform>/commands")
        paths = sorted(
            path
            for path in commands_root.glob("*/commands/*")
            if path.is_file() and path.suffix.casefold() in {".yaml", ".yml"}
        )
        if not paths:
            raise ParserRegistryError("pack root contains no command definitions")
        if len(paths) > MAX_PACK_FILES:
            raise ParserRegistryError(f"pack root exceeds {MAX_PACK_FILES} definitions")

        definitions: list[ParserDefinition] = []
        for path in paths:
            if path.is_symlink():
                raise ParserRegistryError("symbolic-link pack definitions are not allowed")
            try:
                path.resolve().relative_to(commands_root.resolve())
            except ValueError as exc:
                raise ParserRegistryError("pack definition escapes the pack root") from exc
            definitions.append(_load_definition(path, commands_root))
        return cls(definitions, pack_root)

    @property
    def definition_count(self) -> int:
        return len({id(definition) for definition in self._definitions.values()})

    @property
    def platforms(self) -> tuple[str, ...]:
        return tuple(sorted({platform for platform, _ in self._definitions}))

    def definition_for(self, platform: str, command: str) -> ParserDefinition:
        _validate_command_text(command)
        definition = self._definitions.get((platform, _command_key(command)))
        if definition is None:
            raise ParserRegistryError(
                f"command {command!r} is not admitted for platform {platform!r}"
            )
        return definition

    def admit(self, platforms: set[str], commands: list[str]) -> None:
        for platform in sorted(platforms):
            if platform not in SUPPORTED_PLATFORMS:
                raise ParserRegistryError(f"unsupported platform {platform!r}")
            for command in commands:
                self.definition_for(platform, command)

    def parse(self, platform: str, command: str, output: str) -> dict[str, Any]:
        return self.definition_for(platform, command).parse(output)


def _default_pack_roots() -> list[Path]:
    module = Path(__file__).resolve()
    workspace = module.parents[4] if len(module.parents) > 4 else module.parent
    cwd = Path.cwd()
    return [
        Path("/outputfsm-packs"),
        workspace / "outputfsm-packs",
        cwd / "outputfsm-packs",
        cwd.parent / "outputfsm-packs",
        cwd.parent.parent / "outputfsm-packs",
    ]


def _load_definition(path: Path, commands_root: Path) -> ParserDefinition:
    if path.stat().st_size > MAX_PACK_BYTES:
        raise ParserRegistryError(f"pack definition {path.name!r} exceeds the byte limit")
    try:
        document = yaml.safe_load(path.read_text(encoding="utf-8"))
    except (OSError, UnicodeError, yaml.YAMLError) as exc:
        raise ParserRegistryError(f"cannot decode pack definition {path.name!r}") from exc
    if not isinstance(document, dict):
        raise ParserRegistryError(f"pack definition {path.name!r} must be a mapping")
    _require_exact_keys(document, _TOP_LEVEL_KEYS, "pack")
    if document.get("apiVersion") != SUPPORTED_API_VERSION:
        raise ParserRegistryError(f"pack definition {path.name!r} has an unsupported apiVersion")
    if document.get("kind") != SUPPORTED_KIND:
        raise ParserRegistryError(f"pack definition {path.name!r} must have kind OutputFSM")

    metadata = _mapping(document.get("metadata"), "metadata")
    _require_exact_keys(metadata, _METADATA_KEYS, "metadata")
    if metadata.get("synthetic") is not True or metadata.get("license") != "Apache-2.0":
        raise ParserRegistryError("OutputFSM metadata must be synthetic and Apache-2.0 licensed")
    for required in ("id", "title", "description", "category"):
        if not isinstance(metadata.get(required), str) or not metadata[required].strip():
            raise ParserRegistryError(f"metadata.{required} is required")

    spec = _mapping(document.get("spec"), "spec")
    _require_exact_keys(spec, _SPEC_KEYS, "spec")
    platform = _nonempty_string(spec.get("platform"), "spec.platform")
    if platform not in SUPPORTED_PLATFORMS:
        raise ParserRegistryError(f"unsupported pack platform {platform!r}")
    expected_platform = path.relative_to(commands_root).parts[0]
    if platform != expected_platform:
        raise ParserRegistryError("pack platform does not match its directory")

    command = _nonempty_string(spec.get("command"), "spec.command")
    _validate_registered_command(platform, command, alias=False)
    aliases_value = spec.get("aliases")
    if not isinstance(aliases_value, list) or not aliases_value:
        raise ParserRegistryError("spec.aliases must be a non-empty list")
    aliases: list[str] = []
    for alias in aliases_value:
        parsed_alias = _nonempty_string(alias, "spec.aliases[]")
        _validate_registered_command(platform, parsed_alias, alias=True)
        aliases.append(parsed_alias)
    if len({_command_key(command), *(_command_key(alias) for alias in aliases)}) != 1 + len(
        aliases
    ):
        raise ParserRegistryError("command aliases must be unique")

    variables_value = _mapping(spec.get("variables"), "spec.variables")
    if not variables_value or len(variables_value) > MAX_VARIABLES:
        raise ParserRegistryError(f"spec.variables must contain 1..{MAX_VARIABLES} entries")
    variables: dict[str, VariableRule] = {}
    for name, value in variables_value.items():
        if not isinstance(name, str) or _VARIABLE_NAME.fullmatch(name) is None:
            raise ParserRegistryError(f"invalid variable name {name!r}")
        rule = _mapping(value, f"variable {name!r}")
        _require_allowed_keys(rule, _VARIABLE_KEYS, f"variable {name!r}")
        has_source = "source" in rule
        has_literal = "literal" in rule
        has_generator = "generator" in rule
        if sum((has_source, has_literal, has_generator)) != 1:
            raise ParserRegistryError(
                f"variable {name!r} must define exactly one source, literal, or generator"
            )
        source: str | None = None
        generator_name: str | None = None
        separator = ","
        if has_source:
            source = _parse_source(rule["source"], f"variable {name!r}")
        if has_generator:
            generator = _mapping(rule["generator"], f"variable {name!r} generator")
            _require_allowed_keys(generator, _GENERATOR_KEYS, f"variable {name!r} generator")
            generator_name = _nonempty_string(generator.get("name"), "generator.name")
            if generator_name not in _REVERSIBLE_GENERATORS:
                raise ParserRegistryError(
                    f"variable {name!r} uses non-reversible generator {generator_name!r}"
                )
            source = _parse_source(generator.get("source"), f"variable {name!r} generator")
            if "separator" in generator:
                separator_value = generator["separator"]
                if not isinstance(separator_value, str) or separator_value == "":
                    raise ParserRegistryError("generator.separator must be a non-empty string")
                separator = separator_value
                if len(separator) > 32:
                    raise ParserRegistryError("generator separator exceeds 32 characters")
        variables[name] = VariableRule(
            source=source,
            literal=rule.get("literal"),
            has_literal=has_literal,
            generator=generator_name,
            separator=separator,
        )

    template = _nonempty_string(spec.get("template"), "spec.template", strip=False)
    if len(template.encode("utf-8")) > MAX_TEMPLATE_BYTES:
        raise ParserRegistryError("spec.template exceeds the byte limit")
    tokens = _TOKEN.findall(template)
    if not tokens:
        raise ParserRegistryError("spec.template must contain variables")
    if "${" in _TOKEN.sub("", template):
        raise ParserRegistryError("spec.template contains a malformed variable token")
    for token in tokens:
        if token not in variables:
            raise ParserRegistryError(f"template variable {token!r} is not declared")
    for line in template.splitlines():
        dynamic = [
            match for match in _TOKEN.finditer(line) if not variables[match.group(1)].has_literal
        ]
        for previous, current in zip(dynamic, dynamic[1:], strict=False):
            if not line[previous.end() : current.start()].strip():
                raise ParserRegistryError(
                    "dynamic template captures on one line require a literal delimiter"
                )

    source_variables: dict[str, str] = {}
    for name, rule in variables.items():
        if rule.source is not None:
            source_variables.setdefault(rule.source, name)

    result_value = spec.get("result_schema")
    if not isinstance(result_value, list) or not result_value:
        raise ParserRegistryError("spec.result_schema must be a non-empty list")
    if len(result_value) > MAX_RESULT_FIELDS:
        raise ParserRegistryError(f"spec.result_schema exceeds {MAX_RESULT_FIELDS} fields")
    fields: list[ResultField] = []
    result_paths: set[str] = set()
    for item in result_value:
        field = _mapping(item, "result_schema[]")
        _require_exact_keys(field, _RESULT_KEYS, "result_schema[]")
        result_path = _nonempty_string(field.get("path"), "result_schema.path")
        if _RESULT_PATH.fullmatch(result_path) is None or result_path in result_paths:
            raise ParserRegistryError(f"invalid or duplicate result path {result_path!r}")
        result_paths.add(result_path)
        value_type = _nonempty_string(field.get("type"), "result_schema.type")
        if value_type not in _RESULT_TYPES:
            raise ParserRegistryError(f"unsupported result type {value_type!r}")
        source = _parse_source(field.get("source"), "result_schema.source")
        variable_name = source_variables.get(source)
        if variable_name is None or variable_name not in tokens:
            raise ParserRegistryError(f"result source {source!r} has no captured template variable")
        variable = variables[variable_name]
        fields.append(
            ResultField(
                path=result_path,
                value_type=value_type,
                source=source,
                variable=variable_name,
                generator=variable.generator,
                separator=variable.separator,
            )
        )

    result_types = {field.variable: field.value_type for field in fields}
    patterns = [_compile_template(template, variables, result_types)]
    lines = template.splitlines()
    first_line_tokens = set(_TOKEN.findall(lines[0])) if lines else set()
    result_variables = {field.variable for field in fields}
    # Connection libraries normally strip the command echo and device prompt.
    # OpenNV synthetic fixtures retain that first line, so admit both forms only
    # when the line contains no normalized result value.
    if len(lines) > 1 and first_line_tokens.isdisjoint(result_variables):
        patterns.append(_compile_template("\n".join(lines[1:]), variables, result_types))
    return ParserDefinition(
        platform=platform,
        command=command,
        aliases=tuple(aliases),
        template=template,
        variables=variables,
        result_fields=tuple(fields),
        patterns=tuple(patterns),
        source=str(path.relative_to(commands_root.parent)),
    )


def _compile_template(
    template: str,
    variables: dict[str, VariableRule],
    result_types: dict[str, str],
) -> re.Pattern[str]:
    normalized = _normalize_output(template)
    pieces: list[str] = []
    cursor = 0
    captured: set[str] = set()
    for match in _TOKEN.finditer(normalized):
        pieces.append(_literal_pattern(normalized[cursor : match.start()]))
        name = match.group(1)
        rule = variables[name]
        if rule.has_literal:
            pieces.append(_literal_pattern(str(rule.literal)))
        elif name in captured:
            pieces.append(f"(?P={name})")
        else:
            capture = _capture_pattern(rule, result_types.get(name))
            pieces.append(f"(?P<{name}>{capture})")
            captured.add(name)
        cursor = match.end()
    pieces.append(_literal_pattern(normalized[cursor:]))
    try:
        return re.compile("".join(pieces))
    except re.error as exc:  # pragma: no cover - all dynamic content is escaped
        raise ParserRegistryError("cannot compile the escaped OutputFSM template") from exc


def _capture_pattern(rule: VariableRule, value_type: str | None) -> str:
    if rule.generator == "join" and "\n" in rule.separator:
        return rf"[\s\S]{{0,{MAX_CAPTURE_CHARS}}}?"
    if rule.generator == "uptime_human":
        return r"(?:\d+d[ \t]+)?\d{1,2}:\d{2}:\d{2}"
    if rule.generator == "percent":
        return r"[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?[ \t]*%"
    if rule.generator in {"yes_no", "up_down", "on_off"} or value_type == "boolean":
        return r"(?i:true|false|yes|no|up|down|on|off|0|1)"
    if value_type == "integer":
        return rf"[+-]?\d{{1,{MAX_CAPTURE_CHARS}}}"
    if value_type == "number":
        return r"[+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:[eE][+-]?\d+)?"
    return rf"[^\n]{{0,{MAX_CAPTURE_CHARS}}}?"


def _literal_pattern(value: str) -> str:
    pieces: list[str] = []
    cursor = 0
    for match in _SPACE.finditer(value):
        pieces.append(re.escape(value[cursor : match.start()]))
        pieces.append(r"[ \t]+")
        cursor = match.end()
    pieces.append(re.escape(value[cursor:]))
    return "".join(pieces)


def _convert_value(raw: str, *, value_type: str, generator: str | None, separator: str) -> Any:
    value = raw.strip()
    if len(value) > MAX_CAPTURE_CHARS:
        raise ParseError("captured value exceeds the parser character limit")
    if generator == "uptime_human":
        match = _UPTIME.fullmatch(value)
        if match is None:
            raise ParseError("uptime value has an invalid format")
        try:
            days = int(match.group(1) or 0)
            hours, minutes, seconds = (int(match.group(index)) for index in (2, 3, 4))
        except ValueError as exc:
            raise ParseError("uptime value is too large") from exc
        if hours > 23 or minutes > 59 or seconds > 59:
            raise ParseError("uptime value is out of range")
        value = str(days * 86_400 + hours * 3_600 + minutes * 60 + seconds)
    elif generator == "percent":
        if not value.endswith("%"):
            raise ParseError("percent value is missing its suffix")
        value = value[:-1].strip()
    elif generator in {"yes_no", "up_down", "on_off"}:
        return _parse_boolean(value)
    elif generator == "join":
        if value_type != "array":
            raise ParseError("join generators can only populate arrays")
        return [] if value == "" else [item.strip() for item in value.split(separator)]

    if value_type == "string":
        return value
    if value_type == "integer":
        if _INTEGER.fullmatch(value) is None:
            raise ParseError("integer value has an invalid format")
        try:
            return int(value)
        except ValueError as exc:
            raise ParseError("integer value is too large") from exc
    if value_type == "number":
        if _NUMBER.fullmatch(value) is None:
            raise ParseError("number value has an invalid format")
        number = float(value)
        if not math.isfinite(number):
            raise ParseError("number value must be finite")
        return number
    if value_type == "boolean":
        return _parse_boolean(value)
    if value_type in {"array", "object"}:
        try:
            decoded = json.loads(value)
        except (json.JSONDecodeError, RecursionError) as exc:
            raise ParseError(f"{value_type} value is not valid JSON") from exc
        expected = list if value_type == "array" else dict
        if not isinstance(decoded, expected):
            raise ParseError(f"{value_type} value has the wrong JSON type")
        return decoded
    raise ParseError("result type is unsupported")


def _parse_boolean(value: str) -> bool:
    normalized = value.casefold()
    if normalized in {"true", "yes", "up", "on", "1"}:
        return True
    if normalized in {"false", "no", "down", "off", "0"}:
        return False
    raise ParseError("boolean value has an invalid format")


def _set_result_path(document: dict[str, Any], path: str, value: Any) -> None:
    parts = path.split(".")
    current = document
    for part in parts[:-1]:
        existing = current.get(part)
        if existing is None:
            child: dict[str, Any] = {}
            current[part] = child
            current = child
        elif isinstance(existing, dict):
            current = existing
        else:
            raise ParseError("normalized result paths conflict")
    if parts[-1] in current:
        raise ParseError("normalized result path is duplicated")
    current[parts[-1]] = value


def _normalize_output(value: str) -> str:
    normalized = value.replace("\r\n", "\n").replace("\r", "\n")
    return "\n".join(line.rstrip(" \t") for line in normalized.split("\n")).strip("\n")


def _command_key(command: str) -> str:
    return _SPACE.sub(" ", command.strip()).casefold()


def _validate_command_text(command: str) -> None:
    if not isinstance(command, str) or not command.strip():
        raise ParserRegistryError("commands may not be empty")
    if len(command) > MAX_COMMAND_LENGTH or _CONTROL.search(command):
        raise ParserRegistryError("command contains invalid characters or exceeds the length limit")
    if command != command.strip():
        raise ParserRegistryError("commands may not have leading or trailing whitespace")


def _validate_registered_command(platform: str, command: str, *, alias: bool) -> None:
    _validate_command_text(command)
    if _UNSAFE_META.search(command):
        raise ParserRegistryError(f"command {command!r} contains unsafe metacharacters")
    first = _command_key(command).split(" ", 1)[0]
    allowed = {"show"}
    if alias:
        allowed.add("sh")
    if platform == "citrix_adc":
        allowed.add("stat")
    if first not in allowed:
        raise ParserRegistryError(
            f"command {command!r} is not a read-only command for platform {platform!r}"
        )
    segments = [segment.strip().casefold() for segment in command.split("|")]
    if len(segments) > 1:
        safe_pipeline = len(segments) == 2 and (
            (platform in {"cisco_ios", "arista_eos"} and segments[1] == "include hostname")
            or (platform == "juniper_junos" and segments[1] == "last 50")
        )
        if not safe_pipeline:
            raise ParserRegistryError(f"command {command!r} contains an unsafe pipeline")


def _mapping(value: Any, field: str) -> dict[str, Any]:
    if not isinstance(value, dict) or not all(isinstance(key, str) for key in value):
        raise ParserRegistryError(f"{field} must be a string-keyed mapping")
    return value


def _nonempty_string(value: Any, field: str, *, strip: bool = True) -> str:
    if not isinstance(value, str) or not value.strip():
        raise ParserRegistryError(f"{field} must be a non-empty string")
    return value.strip() if strip else value


def _parse_source(value: Any, field: str) -> str:
    source = _nonempty_string(value, field)
    if _SOURCE_PATH.fullmatch(source) is None:
        raise ParserRegistryError(f"{field} must be a safe inventory field path")
    return source


def _require_exact_keys(value: dict[str, Any], allowed: frozenset[str], field: str) -> None:
    _require_allowed_keys(value, allowed, field)
    missing = sorted(allowed - value.keys())
    if missing:
        raise ParserRegistryError(f"{field} is missing required fields: {', '.join(missing)}")


def _require_allowed_keys(value: dict[str, Any], allowed: frozenset[str], field: str) -> None:
    unknown = sorted(value.keys() - allowed)
    if unknown:
        raise ParserRegistryError(f"{field} contains unsupported fields: {', '.join(unknown)}")
