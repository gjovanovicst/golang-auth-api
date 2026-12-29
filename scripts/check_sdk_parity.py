#!/usr/bin/env python3
"""Check the Go and TypeScript SDK method map against the shared parity manifest."""

import json
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parents[1]
MANIFEST = ROOT / "sdk" / "contract" / "parity.json"


def read_sources(directory: pathlib.Path) -> str:
    return "\n".join(
        path.read_text(encoding="utf-8")
        for path in sorted(directory.rglob("*"))
        if path.suffix in {".go", ".ts"} and not path.name.endswith("_test.go")
    )


def main() -> int:
    manifest = json.loads(MANIFEST.read_text(encoding="utf-8"))
    go_source = read_sources(ROOT / "sdk" / "go" / "authapi")
    ts_source = read_sources(ROOT / "sdk" / "ts" / "src")
    missing: list[str] = []

    for pair in manifest["methods"]:
        go_name, ts_name = pair["go"], pair["ts"]
        if not re.search(rf"func \(c \*Client\) {re.escape(go_name)}\(", go_source):
            missing.append(f"Go method {go_name} (counterpart {ts_name})")
        if not re.search(rf"\b{re.escape(ts_name)}\s*\(", ts_source):
            missing.append(f"TypeScript method {ts_name} (counterpart {go_name})")

    for pair in manifest["functions"]:
        go_name, ts_name = pair["go"], pair["ts"]
        if not re.search(rf"^func {re.escape(go_name)}\(", go_source, re.MULTILINE):
            missing.append(f"Go function {go_name} (counterpart {ts_name})")
        if not re.search(rf"\bfunction {re.escape(ts_name)}\(", ts_source):
            missing.append(f"TypeScript function {ts_name} (counterpart {go_name})")

    for name in manifest["go_only"]:
        if not re.search(rf"func \(c \*Client\) {re.escape(name)}\(", go_source):
            missing.append(f"Go-only helper {name}")

    if missing:
        print("SDK parity check failed:", file=sys.stderr)
        for item in missing:
            print(f"  - {item}", file=sys.stderr)
        return 1
    print(
        f"SDK parity OK: {len(manifest['methods'])} mirrored methods, "
        f"{len(manifest['functions'])} helpers, {len(manifest['go_only'])} documented Go-only helpers."
    )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
