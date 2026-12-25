#!/usr/bin/env python3
"""收集上一已发布 tag 到 HEAD 的提交与触及区域，作为起草发布说明的素材。"""

from __future__ import annotations

import argparse
import re
import subprocess
import sys
from collections import Counter
from pathlib import Path

from notes import ROOT
from version import latest_released_version

FIELD = "\x1f"
RECORD = "\x1e"
ISSUE_REF_RE = re.compile(r"(?<![\w/])#(\d+)")


def git(root: Path, *args: str) -> str:
    return subprocess.run(
        ["git", *args],
        cwd=root,
        check=True,
        capture_output=True,
        text=True,
    ).stdout.strip()


def parse_commit_log(output: str) -> list[dict[str, str | None]]:
    commits: list[dict[str, str | None]] = []
    for raw in output.split(RECORD):
        record = raw.strip()
        if not record:
            continue
        parts = record.split(FIELD, 2)
        sha = parts[0].strip() if len(parts) > 0 else ""
        subject = parts[1].strip() if len(parts) > 1 else ""
        body = parts[2] if len(parts) > 2 else ""
        paragraphs = [p.strip() for p in re.split(r"\r?\n\r?\n", body) if p.strip()]
        why = paragraphs[0] if paragraphs else None
        commits.append({"sha": sha, "subject": subject, "why": why})
    return commits


def area_of(path: str) -> str:
    parts = path.split("/")
    if len(parts) == 1:
        return parts[0]
    if parts[0] in ("apps", "packages") and len(parts) >= 2:
        return f"{parts[0]}/{parts[1]}"
    return parts[0]


def summarize_areas(files: list[str]) -> list[tuple[str, int]]:
    counts = Counter(area_of(f) for f in files if f.strip())
    return sorted(counts.items(), key=lambda pair: (-pair[1], pair[0]))


def format_digest(
    from_ref: str | None,
    to_ref: str,
    commits: list[dict[str, str | None]],
    areas: list[tuple[str, int]],
    file_count: int,
) -> str:
    area_text = (
        "、".join(f"{name}（{count} 个文件）" for name, count in areas)
        if areas
        else "无文件变化"
    )
    lines = [
        f"# 发版素材：{from_ref or '仓库起点'} → {to_ref}",
        "",
        "这是起草发布说明的原料，不是正文。按「用户看到的区域」合并同类，写成双语条目：",
        "用户看不出差别的一律不写，细节留在 commit 与 PR 描述里。",
        "",
        f"涉及区域：{area_text}",
        "",
        f"## 提交（{len(commits)} 个，不含合并提交，共 {file_count} 个文件变化）",
        "",
    ]
    if not commits:
        lines.append("（这个区间没有提交）")
    else:
        for commit in commits:
            subject = commit["subject"] or ""
            lines.append(f"- {commit['sha']} {subject}")
            refs = [f"#{m.group(1)}" for m in ISSUE_REF_RE.finditer(subject)]
            if refs:
                lines.append(f"  - 关联：{'、'.join(refs)}")
            if commit["why"]:
                why_line = re.sub(r"\s*\n\s*", " ", commit["why"])
                lines.append(f"  - 动机：{why_line}")
    return "\n".join(lines) + "\n"


def collect(root: Path = ROOT, from_ref: str | None = None, to_ref: str = "HEAD") -> str:
    base = from_ref
    if base is None:
        latest = latest_released_version(root)
        base = f"v{latest}" if latest else None

    rev_range = f"{base}..{to_ref}" if base else to_ref
    log_out = git(root, "log", "--no-merges", f"--format=%h{FIELD}%s{FIELD}%b{RECORD}", rev_range)
    commits = parse_commit_log(log_out)

    if base:
        files_out = git(root, "diff", "--name-only", base, to_ref)
    else:
        files_out = git(root, "ls-files")
    files = [line for line in files_out.splitlines() if line.strip()]
    areas = summarize_areas(files)
    return format_digest(base, to_ref, commits, areas, len(files))


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="收集 Luvia 发版素材提交清单")
    parser.add_argument("--from", dest="from_ref", help="起始 tag 或 commit（默认上一已发布 tag）")
    parser.add_argument("--to", dest="to_ref", default="HEAD", help="结束 ref（默认 HEAD）")
    args = parser.parse_args(argv)
    try:
        sys.stdout.write(collect(ROOT, from_ref=args.from_ref, to_ref=args.to_ref))
    except Exception as exc:  # noqa: BLE001
        print(str(exc), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
