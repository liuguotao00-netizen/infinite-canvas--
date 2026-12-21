#!/usr/bin/env python3
"""校验 plugin-packages/*.yingce-plugin 与 scripts/yingce-plugin-packages.lock.json 一致。

跨平台替代 PowerShell 脚本，供 CI（plugin-conformance）与本地直接执行：
    python3 scripts/verify-plugin-packages-lock.py
"""
from __future__ import annotations

import hashlib
import json
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
TARGET_DIR = ROOT / "plugin-packages"
LOCK_PATH = Path(__file__).resolve().parent / "yingce-plugin-packages.lock.json"


def sha256_file(path: Path) -> str:
    digest = hashlib.sha256()
    with path.open("rb") as handle:
        for chunk in iter(lambda: handle.read(1024 * 1024), b""):
            digest.update(chunk)
    return digest.hexdigest().lower()


def main() -> int:
    if not LOCK_PATH.is_file():
        print(f"缺少锁文件：{LOCK_PATH}", file=sys.stderr)
        return 1
    if not TARGET_DIR.is_dir():
        print(f"缺少插件目录：{TARGET_DIR}", file=sys.stderr)
        return 1

    lock = json.loads(LOCK_PATH.read_text(encoding="utf-8"))
    packages = lock.get("packages") or []
    if not packages:
        print("锁文件未包含任何插件包", file=sys.stderr)
        return 1

    expected = {item["name"]: str(item["sha256"]).lower() for item in packages}
    actual = {
        path.name: sha256_file(path)
        for path in sorted(TARGET_DIR.glob("*.yingce-plugin"))
        if path.is_file()
    }

    errors: list[str] = []
    for name in sorted(expected):
        if name not in actual:
            errors.append(f"缺失：{name}")
        elif actual[name] != expected[name]:
            errors.append(f"哈希不一致：{name}")
    for name in sorted(actual):
        if name not in expected:
            errors.append(f"本地多余插件包：{name}")

    if errors:
        print(f"FAIL: 共 {len(errors)} 处插件包漂移", file=sys.stderr)
        for item in errors[:40]:
            print(f"  {item}", file=sys.stderr)
        if len(errors) > 40:
            print(f"  ... 另有 {len(errors) - 40} 项", file=sys.stderr)
        return 2

    print(f"OK: {len(actual)} 个归档与 yingce-plugin-packages.lock.json 一致")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
