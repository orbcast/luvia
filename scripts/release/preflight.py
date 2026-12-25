#!/usr/bin/env python3
"""打 tag 前的最后一道闸：在合并好的 main 上运行，确认要发的就是想发的那一版。

纯校验逻辑在 `evaluate_preflight(facts)` 中，事实采集在 `collect_facts()` 中，
测试只喂事实字典，不依赖真实远端仓库。
"""

from __future__ import annotations

import argparse
import re
import subprocess
import sys
from typing import Any

from notes import (
    CHANGELOG_FILE,
    MYGO_MANIFEST,
    ROOT,
    desktop_version,
    extract_changelog_body,
    parse_release_status,
    release_notes_path,
    render_changelog_section,
    summarize_notes,
    validate_release_notes,
)
from version import classify_bump, latest_released_version

TAG_PATTERN = re.compile(r"^v\d+\.\d+\.\d+$")


def evaluate_preflight(facts: dict[str, Any]) -> tuple[list[str], list[str], list[str]]:
    problems: list[str] = []
    warnings: list[str] = []
    tag = str(facts["tag"])
    version = tag.removeprefix("v")

    # 1. 版本号处处一致
    if not TAG_PATTERN.match(tag):
        problems.append(f"tag 必须是 v<major>.<minor>.<patch>，收到 {tag}")
    if facts["package_version"] != version:
        problems.append(f"{MYGO_MANIFEST} 是 {facts['package_version']}，要打的 tag 是 {tag}")

    notes = facts.get("notes")
    if not notes:
        problems.append(f"缺少发布说明 {release_notes_path(version)}")
    else:
        title_match = re.search(r"^# Luvia (.+)$", notes, re.M)
        title_ver = title_match.group(1).strip() if title_match else None
        if title_ver != version:
            problems.append(f"发布说明标题是「# Luvia {title_ver or '?'}」，应为「# Luvia {version}」")

    # 2. 还没发过
    if facts["local_tag_exists"]:
        problems.append(f"本地已有 tag {tag}")
    if facts["remote_tag_exists"]:
        problems.append(f"远端已有 tag {tag}")
    if facts["github_release_exists"] is True:
        problems.append(f"GitHub 上已有 Release {tag}")
    elif facts["github_release_exists"] is None:
        warnings.append("没能查询 GitHub Release（gh 不可用或未登录），这一项未核对")

    if notes:
        status = parse_release_status(notes)
        if status.state != "unreleased":
            label = (
                f"已于 {status.date or '某日'} 发布"
                if status.state == "released"
                else "无 release-status 标记（按已发布处理）"
            )
            problems.append(f"发布说明标着{label}")

    # 3. 比上一个已发布版本大，且无跳号
    latest = facts.get("latest_released")
    bump = classify_bump(latest, version)
    if bump == "invalid":
        problems.append(f"{tag} 不比最近一个已发布的 v{latest} 大")
    elif bump == "irregular":
        msg = f"v{latest} → {tag} 跳了号或没有归零"
        if facts.get("allow_irregular"):
            warnings.append(f"{msg}（已用 --allow-irregular 确认）")
        else:
            problems.append(f"{msg}；确认是有意的，加 --allow-irregular")

    # 4. 在合并好的 main 上，内容与 dev 一致且工作区干净
    branch = facts.get("branch") or ""
    if branch != "main":
        problems.append(f"当前分支是 {branch or '（游离 HEAD）'}，应在合并好的 main 上运行")
    if not facts.get("dev_merged"):
        problems.append("dev 还没有完整合并进当前 HEAD")
    if facts.get("tree_differs_from_dev"):
        problems.append(f"当前 HEAD 与 dev 的文件内容不一致：\n{facts['tree_differs_from_dev']}")
    if facts.get("dirty"):
        problems.append(f"工作区有未提交的改动：\n{facts['dirty']}")

    # 5. 双语发布说明定稿合规且 Full Changelog 指向上一版
    prev_tag = f"v{latest}" if latest else None
    if notes:
        note_problems, note_warnings = validate_release_notes(
            notes, version=version, previous_tag=prev_tag
        )
        problems.extend(note_problems)
        warnings.extend(note_warnings)

        # 6. CHANGELOG.md 与中文段一致（兼容 mygo build）
        try:
            expected_body = render_changelog_section(notes)
            actual_body = facts.get("changelog_body")
            if actual_body is None:
                problems.append(
                    f"{CHANGELOG_FILE} 缺少 ## {version} 小节；请运行 python3 -B scripts/release/notes.py --sync-changelog"
                )
            elif actual_body != expected_body:
                problems.append(
                    f"{CHANGELOG_FILE} 的 ## {version} 小节与 {release_notes_path(version)} 中文段不一致；"
                    "请运行 python3 -B scripts/release/notes.py --sync-changelog"
                )
        except ValueError:
            pass  # 缺失中文段已由 validate_release_notes 报告

    bump_text = {
        "patch": "修订号升级",
        "minor": "次版本号升级",
        "major": "主版本号升级",
        "irregular": "跳号",
        "invalid": "版本倒退",
    }[bump]
    summary = [
        f"将发布 {tag}（{bump_text}，上一个版本 {prev_tag or '无'}）",
        f"  tag 指向：{facts.get('head', '')}",
        f"  包含提交：{facts.get('commit_count', 0)} 个",
        f"  发布说明：{summarize_notes(notes) if notes else '（空）'}",
    ]
    return problems, warnings, summary


def _run(root, *args: str, check: bool = True) -> subprocess.CompletedProcess[str]:
    return subprocess.run(args, cwd=root, check=check, capture_output=True, text=True)


def _github_release_exists(root, tag: str) -> bool | None:
    try:
        res = _run(root, "gh", "release", "view", tag, check=False)
    except FileNotFoundError:
        return None
    if res.returncode == 0:
        return True
    err = (res.stderr or "").lower()
    if "not found" in err or "release not found" in err:
        return False
    return None


def collect_facts(root=ROOT, tag: str | None = None, allow_irregular: bool = False) -> dict[str, Any]:
    pkg_version = desktop_version(root)
    target_tag = tag or f"v{pkg_version}"
    version = target_tag.removeprefix("v")

    note_path = root / release_notes_path(version)
    notes = note_path.read_text(encoding="utf-8") if note_path.is_file() else None
    cl_path = root / CHANGELOG_FILE
    changelog_body = (
        extract_changelog_body(cl_path.read_text(encoding="utf-8"), version)
        if cl_path.is_file()
        else None
    )

    branch = _run(root, "git", "branch", "--show-current").stdout.strip()
    head = _run(root, "git", "log", "-1", "--format=%h %s").stdout.strip()
    dirty = _run(root, "git", "status", "--short").stdout.strip()
    local_tag = _run(root, "git", "rev-parse", "--verify", f"refs/tags/{target_tag}", check=False).returncode == 0
    remote_out = _run(root, "git", "ls-remote", "--tags", "origin", f"refs/tags/{target_tag}", check=False).stdout.strip()
    remote_tag = bool(remote_out)

    dev_merged = _run(root, "git", "merge-base", "--is-ancestor", "dev", "HEAD", check=False).returncode == 0
    tree_diff = _run(root, "git", "diff", "--stat", "dev", "HEAD", check=False).stdout.strip()

    latest = latest_released_version(root)
    count_range = f"v{latest}..HEAD" if latest else "HEAD"
    commit_count_out = _run(root, "git", "rev-list", "--no-merges", "--count", count_range, check=False).stdout.strip()
    commit_count = int(commit_count_out) if commit_count_out.isdigit() else 0

    return {
        "tag": target_tag,
        "package_version": pkg_version,
        "notes": notes,
        "changelog_body": changelog_body,
        "local_tag_exists": local_tag,
        "remote_tag_exists": remote_tag,
        "github_release_exists": _github_release_exists(root, target_tag),
        "latest_released": latest,
        "allow_irregular": allow_irregular,
        "branch": branch,
        "head": head,
        "dev_merged": dev_merged,
        "tree_differs_from_dev": tree_diff,
        "dirty": dirty,
        "commit_count": commit_count,
    }


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Luvia 发版预检脚本（打 tag 前在 main 上运行）")
    parser.add_argument("--tag", help="指定待发布的 tag（默认 v<mygo.json version>）")
    parser.add_argument("--allow-irregular", action="store_true", help="允许跳号或非标准递增")
    args = parser.parse_args(argv)

    try:
        facts = collect_facts(ROOT, tag=args.tag, allow_irregular=args.allow_irregular)
    except Exception as exc:  # noqa: BLE001
        print(str(exc), file=sys.stderr)
        return 1

    problems, warnings, summary = evaluate_preflight(facts)
    for line in summary:
        print(line)
    for warn in warnings:
        print(f"警告：{warn}", file=sys.stderr)
    if problems:
        print("预检未通过：", file=sys.stderr)
        for prob in problems:
            print(f"- {prob}", file=sys.stderr)
        return 1
    print("预检通过。")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
