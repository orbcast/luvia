#!/usr/bin/env python3
"""版本号推进与改号脚本。

- `--start-next [patch|minor|major|x.y.z]`：要求当前版本已发布，更新 mygo.json 并新建双语骨架。
- `--retarget x.y.z`：要求当前版本未发布，改名说明文件、更新标题/链接与 mygo.json。
"""

from __future__ import annotations

import argparse
import json
import re
import subprocess
import sys
from pathlib import Path

from notes import (
    MYGO_MANIFEST,
    ROOT,
    SEMVER_RE,
    desktop_version,
    full_changelog_url,
    parse_release_status,
    release_notes_path,
    render_skeleton,
    require_release_notes,
)

TAG_RE = re.compile(r"^v(\d+\.\d+\.\d+)$")


def parse_semver(version: str) -> tuple[int, int, int]:
    clean = version.lstrip("v")
    if not SEMVER_RE.match(clean):
        raise ValueError(f"无效的语义化版本号：{version}")
    major, minor, patch = clean.split(".")
    return int(major), int(minor), int(patch)


def classify_bump(previous: str | None, current: str) -> str:
    cur = parse_semver(current)
    if previous is None:
        return "major"
    prev = parse_semver(previous)
    if cur <= prev:
        return "invalid"
    if cur == (prev[0], prev[1], prev[2] + 1):
        return "patch"
    if cur == (prev[0], prev[1] + 1, 0):
        return "minor"
    if cur == (prev[0] + 1, 0, 0):
        return "major"
    return "irregular"


def next_version(current: str, spec: str = "patch") -> str:
    major, minor, patch = parse_semver(current)
    if spec == "patch":
        return f"{major}.{minor}.{patch + 1}"
    if spec == "minor":
        return f"{major}.{minor + 1}.0"
    if spec == "major":
        return f"{major + 1}.0.0"
    clean = spec.lstrip("v")
    parse_semver(clean)
    return clean


def latest_released_version(root: Path = ROOT) -> str | None:
    out = subprocess.run(
        ["git", "tag", "-l", "v*"],
        cwd=root,
        check=True,
        capture_output=True,
        text=True,
    )
    versions: list[tuple[tuple[int, int, int], str]] = []
    for line in out.stdout.splitlines():
        match = TAG_RE.match(line.strip())
        if match:
            ver = match.group(1)
            versions.append((parse_semver(ver), ver))
    if not versions:
        return None
    versions.sort(key=lambda pair: pair[0])
    return versions[-1][1]


def write_desktop_version(version: str, root: Path = ROOT) -> None:
    path = root / MYGO_MANIFEST
    text = path.read_text(encoding="utf-8")
    data = json.loads(text)
    if "version" not in data:
        raise ValueError(f"{MYGO_MANIFEST} 缺少 version 字段")
    updated = re.sub(
        r'("version"\s*:\s*")[^"]*(")',
        rf"\g<1>{version}\g<2>",
        text,
        count=1,
    )
    if json.loads(updated)["version"] != version:
        raise ValueError(f"无法更新 {MYGO_MANIFEST} 的 version 字段")
    path.write_text(updated, encoding="utf-8")


def _assert_bump_ok(previous: str | None, version: str, allow_irregular: bool) -> str:
    bump = classify_bump(previous, version)
    if bump == "invalid":
        raise ValueError(f"v{version} 不比上一个已发布版本 v{previous} 大")
    if bump == "irregular" and not allow_irregular:
        raise ValueError(
            f"v{previous} → v{version} 跳了号或没有归零；确认是有意的，加 --allow-irregular"
        )
    return bump


def start_next(
    spec: str = "patch",
    root: Path = ROOT,
    previous_version: str | None = None,
    allow_irregular: bool = False,
) -> tuple[str, Path]:
    current = desktop_version(root)
    note_path = root / release_notes_path(current)
    if note_path.is_file():
        status = parse_release_status(note_path.read_text(encoding="utf-8"))
        if status.state == "unreleased":
            raise ValueError(
                f"v{current} 还没发布，不能开下一个版本。要改这一版的版本号请用 --retarget。"
            )
    version = next_version(current, spec)
    base_version = previous_version if previous_version is not None else current
    _assert_bump_ok(base_version, version, allow_irregular)

    next_note = root / release_notes_path(version)
    if next_note.exists():
        raise FileExistsError(f"发布说明已存在：{release_notes_path(version)}")

    next_note.parent.mkdir(parents=True, exist_ok=True)
    next_note.write_text(render_skeleton(version, f"v{base_version}"), encoding="utf-8")
    write_desktop_version(version, root)
    return version, next_note


def retarget(
    new_version_spec: str,
    root: Path = ROOT,
    previous_version: str | None = None,
    allow_irregular: bool = False,
) -> tuple[str, str, Path]:
    current = desktop_version(root)
    old_path = require_release_notes(current, root)
    text = old_path.read_text(encoding="utf-8")
    status = parse_release_status(text)
    if status.state != "unreleased":
        raise ValueError(f"v{current} 不是 unreleased 状态，不能改号")

    new_version = new_version_spec.lstrip("v")
    parse_semver(new_version)
    if new_version == current:
        raise ValueError(f"当前版本已经是 {current}")

    base = previous_version if previous_version is not None else latest_released_version(root)
    _assert_bump_ok(base, new_version, allow_irregular)

    new_path = root / release_notes_path(new_version)
    if new_path.exists():
        raise FileExistsError(f"目标发布说明已存在：{release_notes_path(new_version)}")

    updated = re.sub(
        rf"^# Luvia {re.escape(current)}\s*$",
        f"# Luvia {new_version}",
        text,
        count=1,
        flags=re.M,
    )
    if base:
        updated = re.sub(
            r"^\*\*Full Changelog\*\*:\s*\S+\s*$",
            f"**Full Changelog**: {full_changelog_url(f'v{base}', new_version)}",
            updated,
            count=1,
            flags=re.M,
        )
    new_path.write_text(updated, encoding="utf-8")
    old_path.unlink()
    write_desktop_version(new_version, root)
    return current, new_version, new_path


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Luvia 版本号推进与改号工具")
    group = parser.add_mutually_exclusive_group(required=True)
    group.add_argument(
        "--start-next",
        nargs="?",
        const="patch",
        metavar="SPEC",
        help="开下一个版本：patch | minor | major | x.y.z",
    )
    group.add_argument("--retarget", metavar="X.Y.Z", help="将当前未发布版本改为指定版本号")
    parser.add_argument("--allow-irregular", action="store_true", help="允许跳号或非标准递增")
    args = parser.parse_args(argv)

    try:
        if args.start_next is not None:
            version, path = start_next(args.start_next, ROOT, allow_irregular=args.allow_irregular)
            print(f"started v{version}: updated {MYGO_MANIFEST} and created {path.relative_to(ROOT)}")
        else:
            old, new, path = retarget(args.retarget, ROOT, allow_irregular=args.allow_irregular)
            print(f"retargeted v{old} -> v{new}: updated {MYGO_MANIFEST} and {path.relative_to(ROOT)}")
    except Exception as exc:  # noqa: BLE001
        print(str(exc), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
