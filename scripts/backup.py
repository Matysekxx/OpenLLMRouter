#!/usr/bin/env python3
"""Back up, verify, and stage OLR JSON state without copying credentials."""
from __future__ import annotations

import argparse
import datetime
import hashlib
import json
import os
import re
import stat
import sys
from pathlib import Path
from typing import Any

STATE_LIMITS = {"catalog.json": 64 << 20, "routing-state.json": 16 << 20, "preferences.json": 2 << 20}
MANIFEST = "manifest.json"
MANIFEST_LIMIT = 32 << 10
SHA256_RE = re.compile(r"[0-9a-f]{64}\Z")
SENSITIVE_KEYS = {
    "apikey", "authorization", "accesstoken", "refreshtoken", "password",
    "secret", "clientsecret", "token", "headers", "credentials", "config",
    "providerconfig", "privatekey", "bearertoken",
}


class BackupError(Exception):
    pass


def fail(message: str) -> None:
    raise BackupError(message)


def no_duplicates(pairs: list[tuple[str, Any]]) -> dict[str, Any]:
    value: dict[str, Any] = {}
    for key, item in pairs:
        if key in value:
            fail("duplicate JSON field")
        value[key] = item
    return value


def no_constant(_: str) -> None:
    fail("invalid nonfinite JSON value")


def parse_json(raw: bytes) -> dict[str, Any]:
    try:
        value = json.loads(raw, object_pairs_hook=no_duplicates, parse_constant=no_constant)
    except (ValueError, UnicodeError, RecursionError):
        fail("invalid JSON")
    if not isinstance(value, dict):
        fail("expected a JSON object")
    return value


def reject_secret_fields(value: Any) -> None:
    # Metadata values may contain user-provided text; no tool can prove an
    # arbitrary string is credential-free. Reject credential-shaped fields
    # structurally and keep every backup private. Fingerprint-map keys are
    # provider IDs, not fields, so they are separately validated as hashes.
    if isinstance(value, dict):
        for key, item in value.items():
            normalized = re.sub(r"[^a-z0-9]", "", key.lower())
            if normalized in SENSITIVE_KEYS:
                fail("unexpected credential/config field in state")
            reject_secret_fields(item)
    elif isinstance(value, list):
        for item in value:
            reject_secret_fields(item)


def optional_array(value: Any) -> bool:
    # Go nil slices may be persisted as null.
    return value is None or isinstance(value, list)


def validate_state(name: str, raw: bytes) -> None:
    value = parse_json(raw)
    if name == "preferences.json":
        if len(value) > 4096:
            fail("too many preferences")
        for model, selection in value.items():
            if (not model or len(model) > 512 or not isinstance(selection, dict)
                    or set(selection) != {"provider_id", "model_id"}
                    or not isinstance(selection["provider_id"], str)
                    or not 1 <= len(selection["provider_id"]) <= 64
                    or not isinstance(selection["model_id"], str)
                    or not 1 <= len(selection["model_id"]) <= 512):
                fail("invalid preference state")
        return
    if type(value.get("version")) is not int or value["version"] != 1:
        fail(f"{name}: unsupported state version")
    try:
        if name == "catalog.json":
            if set(value) != {"version", "provider_fingerprints", "snapshot"}:
                fail("unexpected catalog fields")
            fingerprints = value["provider_fingerprints"]
            snapshot = value["snapshot"]
            if (not isinstance(fingerprints, dict) or
                    any(not isinstance(v, str) or not SHA256_RE.fullmatch(v)
                        for v in fingerprints.values()) or
                    not isinstance(snapshot, dict) or
                    set(snapshot) != {"offerings", "providers"} or
                    not optional_array(snapshot["offerings"]) or
                    not optional_array(snapshot["providers"]) or
                    any(not isinstance(o, dict) for o in (snapshot["offerings"] or [])) or
                    any(not isinstance(o, dict) for o in (snapshot["providers"] or []))):
                fail("invalid catalog state structure")
            reject_secret_fields(snapshot)
        elif name == "routing-state.json":
            required = {"version", "history", "health", "usage"}
            if not required <= set(value) or set(value) - required - {"reservations"}:
                fail("unexpected routing-state fields")
            if (not optional_array(value["history"]) or
                    any(not isinstance(a, dict) for a in (value["history"] or [])) or
                    not isinstance(value["health"], dict) or
                    not isinstance(value["usage"], dict) or
                    ("reservations" in value and
                     (type(value["reservations"]) is not int or not 0 <= value["reservations"] <= (1 << 64) - 1))):
                fail("invalid routing state structure")
            reject_secret_fields(value["history"])
            # Health and usage map keys contain provider IDs/endpoint names or
            # quota-group names (not JSON field names).
            for item in value["health"].values():
                if not isinstance(item, dict):
                    fail("invalid health state")
                reject_secret_fields(item)
            for item in value["usage"].values():
                if not isinstance(item, dict):
                    fail("invalid usage state")
                reject_secret_fields(item)
        else:
            fail("unexpected state filename")
    except (BackupError, RecursionError) as error:
        # Never reproduce untrusted input or a raw parse trace.
        if isinstance(error, BackupError):
            fail(f"{name}: {error}")
        fail(f"{name}: state nesting exceeds limit")


def open_dir(path: Path) -> int:
    try:
        return os.open(path, os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW)
    except OSError:
        fail("cannot open requested directory (it must be an existing real directory)")


def read_regular(directory: int, name: str, limit: int, missing_ok: bool = False) -> bytes | None:
    try:
        fd = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK, dir_fd=directory)
    except FileNotFoundError:
        if missing_ok:
            return None
        fail(f"{name}: missing file")
    except OSError:
        fail(f"{name}: cannot open file (symbolic links are not allowed)")
    with os.fdopen(fd, "rb") as source:
        info = os.fstat(source.fileno())
        if not stat.S_ISREG(info.st_mode):
            fail(f"{name}: not a regular file")
        if info.st_size > limit:
            fail(f"{name}: exceeds maximum supported state size")
        data = source.read(limit + 1)
    if not data or len(data) > limit:
        fail(f"{name}: empty or oversized file")
    return data


def write_exclusive(directory: int, name: str, data: bytes) -> None:
    fd = os.open(name, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW,
                 0o600, dir_fd=directory)
    try:
        with os.fdopen(fd, "wb") as target:
            os.fchmod(target.fileno(), 0o600)
            target.write(data)
            target.flush()
            os.fsync(target.fileno())
    except OSError:
        # This specific file was created with O_EXCL by us.
        try:
            os.unlink(name, dir_fd=directory)
        except OSError:
            pass
        raise


def create_new_directory(path: Path, payloads: dict[str, bytes]) -> None:
    """Never replace a directory, file, symlink, or previously staged state."""
    try:
        path.mkdir(mode=0o700)
    except FileExistsError:
        fail("output already exists; choose a NEW directory; nothing was overwritten")
    except OSError:
        fail("cannot create output directory; its parent must exist")
    directory = None
    created: list[str] = []
    try:
        directory = open_dir(path)
        # Exact owner-only mode even under an unusual inherited umask.
        os.fchmod(directory, 0o700)
        for name, data in payloads.items():
            # Name comes exclusively from the hard-coded allowlist/manifest.
            write_exclusive(directory, name, data)
            created.append(name)
        os.fsync(directory)
    except (BackupError, OSError):
        # Remove only files created by this invocation, not unrelated contents.
        if directory is not None:
            for name in created:
                try:
                    os.unlink(name, dir_fd=directory)
                except OSError:
                    pass
        try:
            path.rmdir()
        except OSError:
            pass
        fail("cannot write complete output; any incomplete output must not be used")
    finally:
        if directory is not None:
            os.close(directory)


def digest(raw: bytes) -> str:
    return hashlib.sha256(raw).hexdigest()


def backup(data_dir: Path, output: Path) -> dict[str, Any]:
    directory = open_dir(data_dir)
    try:
        payloads = {}
        for name, limit in STATE_LIMITS.items():
            data = read_regular(directory, name, limit, missing_ok=True)
            if data is not None:
                validate_state(name, data)
                payloads[name] = data
    finally:
        os.close(directory)
    if not payloads:
        fail("no recognized OLR JSON state files exist")
    manifest = {
        "backup_format_version": 1,
        "created_utc": datetime.datetime.now(datetime.timezone.utc).isoformat(),
        "files": [{"name": name, "bytes": len(data), "sha256": digest(data)}
                  for name, data in payloads.items()],
        "missing": [name for name in STATE_LIMITS if name not in payloads],
    }
    # Written last. An interrupted or partial output cannot verify as complete.
    payloads[MANIFEST] = (json.dumps(manifest, indent=2) + "\n").encode()
    create_new_directory(output, payloads)
    return manifest


def verified_bundle(path: Path) -> tuple[dict[str, Any], dict[str, bytes]]:
    directory = open_dir(path)
    try:
        manifest = parse_json(read_regular(directory, MANIFEST, MANIFEST_LIMIT))
        if (set(manifest) != {"backup_format_version", "created_utc", "files", "missing"} or
                type(manifest["backup_format_version"]) is not int or
                manifest["backup_format_version"] != 1 or
                not isinstance(manifest["created_utc"], str) or
                not isinstance(manifest["files"], list) or not manifest["files"] or
                not isinstance(manifest["missing"], list)):
            fail("invalid or unsupported backup manifest")
        try:
            created = datetime.datetime.fromisoformat(manifest["created_utc"])
            if created.utcoffset() != datetime.timedelta(0) or created.isoformat() != manifest["created_utc"]:
                fail("invalid backup timestamp")
        except ValueError:
            fail("invalid backup timestamp")
        payloads: dict[str, bytes] = {}
        for entry in manifest["files"]:
            if (not isinstance(entry, dict) or set(entry) != {"name", "bytes", "sha256"} or
                    not isinstance(entry["name"], str) or entry["name"] not in STATE_LIMITS or
                    entry["name"] in payloads or type(entry["bytes"]) is not int or
                    not 0 < entry["bytes"] <= STATE_LIMITS[entry["name"]] or
                    not isinstance(entry["sha256"], str) or not SHA256_RE.fullmatch(entry["sha256"])):
                fail("invalid or unexpected file in backup manifest")
            name = entry["name"]
            data = read_regular(directory, name, STATE_LIMITS[name])
            if len(data) != entry["bytes"] or digest(data) != entry["sha256"]:
                fail(f"{name}: backup checksum/size mismatch")
            validate_state(name, data)
            payloads[name] = data
        missing = [name for name in STATE_LIMITS if name not in payloads]
        if sorted(missing) != sorted(m for m in manifest["missing"] if isinstance(m, str)) or len(missing) != len(manifest["missing"]):
            fail("invalid missing-file list in manifest")
        return manifest, payloads
    finally:
        os.close(directory)


def stage_restore(backup_dir: Path, output: Path) -> dict[str, Any]:
    # Validate exactly the bytes to be copied, not a path that will be read
    # a second time after validation. The destination must be a NEW directory.
    manifest, payloads = verified_bundle(backup_dir)
    create_new_directory(output, payloads)
    return manifest


def parser() -> argparse.ArgumentParser:
    p = argparse.ArgumentParser(description=__doc__)
    cmd = p.add_subparsers(dest="action", required=True)
    b = cmd.add_parser("backup", help="copy only recognized state to new private directory")
    b.add_argument("--data-dir", type=Path, required=True)
    b.add_argument("--output", type=Path, required=True)
    b.add_argument("--router-stopped", action="store_true",
                   help="confirm that the router is stopped; tool cannot check process state")
    v = cmd.add_parser("verify", help="verify manifest, checksums and state schemas")
    v.add_argument("--backup-dir", type=Path, required=True)
    r = cmd.add_parser("stage-restore", help="verify backup and copy to NEW inactive directory; never activate")
    r.add_argument("--backup-dir", type=Path, required=True)
    r.add_argument("--output", type=Path, required=True)
    return p


def run(argv: list[str] | None = None) -> int:
    p = parser()
    args = p.parse_args(argv)
    try:
        if args.action == "backup":
            if not args.router_stopped:
                p.error("stop the router for a coherent backup and confirm using --router-stopped")
            result = backup(args.data_dir, args.output)
        elif args.action == "verify":
            result, _ = verified_bundle(args.backup_dir)
        else:
            result = stage_restore(args.backup_dir, args.output)
        print(json.dumps(result, indent=2))
        if args.action == "stage-restore":
            print("Staged only; no active state was overwritten. See docs/tools.md before activation.", file=sys.stderr)
        return 0
    except (BackupError, OSError) as error:
        # BackupError strings are controlled and never contain credential values.
        # Avoid repr/OS error detail in case a user puts a secret in a path.
        print("Error: " + (str(error) if isinstance(error, BackupError) else "state file operation failed"), file=sys.stderr)
        return 1


if __name__ == "__main__":
    sys.exit(run())
