#!/usr/bin/env python3
"""双语发布说明的格式校验、状态管理与 CHANGELOG.md 同步入口。

单一事实源是 `.github/release-notes/v<major>.<minor>.<patch>.md`（英文在上、
中文在下，带 `release-status` 注释标记与 `Full Changelog` 链接）。GitHub Release
正文直接使用该文件；`mygo build` 读取的根目录 `CHANGELOG.md` 对应小节由本脚本
从中文段同步生成，避免两处手工维护导致分叉。
"""

from __future__ import annotations

import argparse
import datetime as dt
import json
import re
import sys
from dataclasses import dataclass, field
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
REPO_SLUG = "orbcast/luvia"
RELEASE_NOTES_DIR = ".github/release-notes"
MYGO_MANIFEST = "apps/desktop/mygo.json"
CHANGELOG_FILE = "CHANGELOG.md"

SEMVER_RE = re.compile(r"^\d+\.\d+\.\d+$")
STATUS_RE = re.compile(
    r"^<!-- release-status: (unreleased|released(?: (\d{4}-\d{2}-\d{2}))?) -->$", re.M
)
FOOTER_RE = re.compile(r"^\*\*Full Changelog\*\*:\s*(\S+)\s*$")

SECTION_LABELS = {
    "en": {
        "added": "New",
        "improved": "Improvements",
        "fixed": "Fixes",
        "upgrade": "Upgrade notes",
    },
    "zh": {
        "added": "新增",
        "improved": "改进",
        "fixed": "修复",
        "upgrade": "升级注意",
    },
}

LANGUAGE_BY_HEADING = {
    "english": "en",
    "中文": "zh",
}

SECTION_BY_HEADING = {
    "en": {label.lower(): key for key, label in SECTION_LABELS["en"].items()},
    "zh": {label.lower(): key for key, label in SECTION_LABELS["zh"].items()},
}

LIMITS = {
    "items_per_language": 6,
    "item_length": {"en": 240, "zh": 90},
}

PLACEHOLDER_RE = re.compile(
    r"\b(?:TODO|TBD|FIXME)\b|待补|待填|[（(【\[]\s*占位|占位\s*[）)】\]]|占位[文字符]"
)

INTERNAL_REFERENCES = [
    (
        re.compile(
            r"`[^`\n]*\.(?:go|py|ts|tsx|js|jsx|mjs|cjs|json|lock|yml|yaml|sh|swift|kt|md)`",
            re.I,
        ),
        "文件名",
    ),
    (
        re.compile(r"(?:^|[\s`(（])(?:apps|packages|scripts|assets|docs)/[\w.@/-]+"),
        "仓库路径",
    ),
    (re.compile(r"(?<![\w&/])#\d+"), "issue / PR 编号"),
]

INTERNAL_TERMS = (
    "重构",
    "单测",
    "守卫",
    "类型检查",
    "回归测试",
    "refactor",
    "unit test",
    "typecheck",
    "monorepo",
)


@dataclass
class LanguageNotes:
    items: list[tuple[str, str]] = field(default_factory=list)
    sections: dict[str, list[str]] = field(
        default_factory=lambda: {
            "added": [],
            "improved": [],
            "fixed": [],
            "upgrade": [],
        }
    )
    section_order: list[str] = field(default_factory=list)

    @property
    def total(self) -> int:
        return len(self.items)


@dataclass
class ParsedNotes:
    title: str | None = None
    version: str | None = None
    footer_url: str | None = None
    has_english: bool = False
    has_chinese: bool = False
    languages: dict[str, LanguageNotes] = field(
        default_factory=lambda: {"en": LanguageNotes(), "zh": LanguageNotes()}
    )
    stray_headings: list[tuple[int, str]] = field(default_factory=list)
    stray_bullets: list[tuple[int, str]] = field(default_factory=list)
    section_lines: dict[str, list[str]] = field(
        default_factory=lambda: {"en": [], "zh": []}
    )


@dataclass
class ReleaseStatus:
    state: str  # "unreleased" | "released" | "unmarked"
    date: str | None = None


def desktop_version(root: Path = ROOT) -> str:
    data = json.loads((root / MYGO_MANIFEST).read_text(encoding="utf-8"))
    version = data.get("version")
    if not isinstance(version, str) or not SEMVER_RE.match(version):
        raise ValueError(f"Invalid desktop version in {MYGO_MANIFEST}: {version!r}")
    return version


def release_notes_path(version: str) -> str:
    if not SEMVER_RE.match(version):
        raise ValueError(f"Invalid release version: {version}")
    return f"{RELEASE_NOTES_DIR}/v{version}.md"


def unreleased_marker() -> str:
    return "<!-- release-status: unreleased -->"


def released_marker(date_str: str) -> str:
    if not re.match(r"^\d{4}-\d{2}-\d{2}$", date_str):
        raise ValueError(f"Invalid date (expected YYYY-MM-DD): {date_str}")
    return f"<!-- release-status: released {date_str} -->"


def full_changelog_url(previous_tag: str, version: str) -> str:
    prev = previous_tag if previous_tag.startswith("v") else f"v{previous_tag}"
    return f"https://github.com/{REPO_SLUG}/compare/{prev}...v{version}"


def render_skeleton(version: str, previous_tag: str | None) -> str:
    lines = [
        f"# Luvia {version}",
        unreleased_marker(),
        "",
        "## English",
        "",
        "### Improvements",
        "",
        "## 中文",
        "",
        "### 改进",
        "",
    ]
    if previous_tag:
        lines.append(f"**Full Changelog**: {full_changelog_url(previous_tag, version)}")
        lines.append("")
    return "\n".join(lines)


def parse_release_status(text: str) -> ReleaseStatus:
    match = STATUS_RE.search(text)
    if not match:
        return ReleaseStatus(state="unmarked")
    if match.group(1) == "unreleased":
        return ReleaseStatus(state="unreleased")
    return ReleaseStatus(state="released", date=match.group(2))


def mark_released_text(text: str, date_str: str) -> str:
    normalized = text.replace("\r\n", "\n")
    marker = released_marker(date_str)
    if STATUS_RE.search(normalized):
        return STATUS_RE.sub(marker, normalized, count=1)
    lines = normalized.split("\n")
    if lines and lines[0].startswith("# "):
        return "\n".join([lines[0], marker, *lines[1:]])
    return "\n".join([marker, *lines])


def parse_release_notes(text: str) -> ParsedNotes:
    parsed = ParsedNotes()
    language: str | None = None
    section: str | None = None

    for lineno, raw in enumerate(text.replace("\r\n", "\n").split("\n"), start=1):
        line = raw.rstrip()
        stripped = line.strip()
        if not stripped or stripped.startswith("<!--"):
            continue

        title_match = re.match(r"^# (.+)$", line)
        if title_match and language is None:
            parsed.title = title_match.group(1).strip()
            ver_match = re.match(r"^Luvia (\d+\.\d+\.\d+)$", parsed.title)
            parsed.version = ver_match.group(1) if ver_match else None
            continue

        footer_match = FOOTER_RE.match(line)
        if footer_match:
            parsed.footer_url = footer_match.group(1)
            continue

        h2_match = re.match(r"^## (.+)$", line)
        if h2_match:
            heading = h2_match.group(1).strip().lower()
            key = LANGUAGE_BY_HEADING.get(heading)
            if key:
                language = key
                section = None
                if key == "en":
                    parsed.has_english = True
                else:
                    parsed.has_chinese = True
            else:
                parsed.stray_headings.append((lineno, line))
                language = None
                section = None
            continue

        if language is None:
            if stripped.startswith("#"):
                parsed.stray_headings.append((lineno, line))
            elif stripped.startswith("- "):
                parsed.stray_bullets.append((lineno, line))
            continue

        parsed.section_lines[language].append(line)

        h3_match = re.match(r"^### (.+)$", line)
        if h3_match:
            heading = h3_match.group(1).strip().lower()
            sec_key = SECTION_BY_HEADING[language].get(heading)
            if sec_key:
                section = sec_key
                lang_notes = parsed.languages[language]
                if sec_key not in lang_notes.section_order:
                    lang_notes.section_order.append(sec_key)
            else:
                parsed.stray_headings.append((lineno, line))
                section = None
            continue

        bullet_match = re.match(r"^- (.+)$", line)
        if bullet_match:
            if section is None:
                parsed.stray_bullets.append((lineno, line))
            else:
                item = bullet_match.group(1).strip()
                lang_notes = parsed.languages[language]
                lang_notes.items.append((section, item))
                lang_notes.sections[section].append(item)
            continue

        if stripped.startswith("#"):
            parsed.stray_headings.append((lineno, line))

    return parsed


def validate_release_notes(
    text: str,
    version: str,
    previous_tag: str | None = None,
) -> tuple[list[str], list[str]]:
    problems: list[str] = []
    warnings: list[str] = []
    parsed = parse_release_notes(text)

    if parsed.title != f"Luvia {version}":
        problems.append(f"标题应为「# Luvia {version}」，实际是「{parsed.title or '（缺失）'}」")

    if not parsed.has_english:
        problems.append("缺少「## English」段")
    if not parsed.has_chinese:
        problems.append("缺少「## 中文」段")

    if parsed.has_english and parsed.has_chinese:
        en_pos = text.find("## English")
        zh_pos = text.find("## 中文")
        if en_pos > zh_pos:
            problems.append("语言顺序应为「## English」在上、「## 中文」在下")

    for lineno, heading in parsed.stray_headings:
        problems.append(f"第 {lineno} 行使用了不允许的小节标题：{heading}")
    for lineno, bullet in parsed.stray_bullets:
        problems.append(f"第 {lineno} 行条目不在允许的小节内：{bullet}")

    en = parsed.languages["en"]
    zh = parsed.languages["zh"]
    limit_items = LIMITS["items_per_language"]

    for lang_key, lang_label, notes in (("en", "English", en), ("zh", "中文", zh)):
        if notes.total == 0:
            problems.append(f"{lang_label} 段没有条目")
        if notes.total > limit_items:
            problems.append(f"{lang_label} 段有 {notes.total} 条，超过上限 {limit_items} 条，请先合并同类")
        max_len = LIMITS["item_length"][lang_key]
        for section, item in notes.items:
            if len(item) > max_len:
                problems.append(f"{lang_label} 条目过长（{len(item)} > {max_len}）：{item[:30]}...")
            if PLACEHOLDER_RE.search(item):
                problems.append(f"{lang_label} 条目含占位文字：{item}")
            for pattern, kind in INTERNAL_REFERENCES:
                match = pattern.search(item)
                if match:
                    problems.append(f"{lang_label} 条目包含{kind}（{match.group(0).strip()}）：{item}")
            lower_item = item.lower()
            for term in INTERNAL_TERMS:
                if term.lower() in lower_item:
                    problems.append(f"{lang_label} 条目包含内部工程术语「{term}」：{item}")
            if not item:
                problems.append(f"{lang_label} 的 {section} 小节存在空条目")

    if en.total > 0 and zh.total > 0:
        if en.total != zh.total:
            problems.append(f"中英文条目数量不一致：English {en.total} 条，中文 {zh.total} 条")
        if en.section_order != zh.section_order:
            problems.append(
                f"中英文小节顺序不一致：English {en.section_order}，中文 {zh.section_order}"
            )
        else:
            for sec in en.section_order:
                if len(en.sections[sec]) != len(zh.sections[sec]):
                    problems.append(
                        f"小节「{sec}」中英文条数不一致：English {len(en.sections[sec])}，中文 {len(zh.sections[sec])}"
                    )

    if PLACEHOLDER_RE.search(text):
        # 避免重复漏检标题或独立段落里的占位符
        if not any("占位文字" in p for p in problems):
            problems.append("发布说明包含 TODO / TBD / FIXME / 待补 等占位文字")

    if not parsed.footer_url:
        problems.append("缺少文末 **Full Changelog** 对比链接")
    elif previous_tag:
        expected = full_changelog_url(previous_tag, version)
        if parsed.footer_url != expected:
            problems.append(f"Full Changelog 链接应为 {expected}，实际是 {parsed.footer_url}")

    return problems, warnings


def render_changelog_section(text: str) -> str:
    """将双语发布说明的中文段渲染为 CHANGELOG.md 小节正文（兼容 mygo build）。"""
    parsed = parse_release_notes(text)
    zh = parsed.languages["zh"]
    if zh.total == 0:
        raise ValueError("中文段没有条目，无法同步 CHANGELOG.md")

    blocks: list[str] = []
    for sec in zh.section_order:
        items = zh.sections[sec]
        if not items:
            continue
        label = SECTION_LABELS["zh"][sec]
        for item in items:
            blocks.append(f"- {label}：{item}")
    return "\n".join(blocks)


def _find_section_bounds(changelog: str, version: str) -> tuple[int, int] | None:
    pattern = re.compile(
        rf"^## (?:\[{re.escape(version)}\]|{re.escape(version)})(?:\s+-\s+\S+)?\s*$",
        re.M,
    )
    match = pattern.search(changelog)
    if not match:
        return None
    next_heading = re.search(r"^##\s+", changelog[match.end() :], re.M)
    end = match.end() + next_heading.start() if next_heading else len(changelog)
    return match.start(), end


def sync_changelog_text(changelog: str, version: str, note_text: str) -> str:
    normalized = changelog.replace("\r\n", "\n")
    body = render_changelog_section(note_text)
    new_section = f"## {version}\n\n{body}\n"

    bounds = _find_section_bounds(normalized, version)
    if bounds is not None:
        start, end = bounds
        prefix = normalized[:start]
        suffix = normalized[end:]
        if suffix and not suffix.startswith("\n"):
            suffix = "\n" + suffix
        return (prefix + new_section + suffix).rstrip("\n") + "\n"

    first_heading = re.search(r"^##\s+", normalized, re.M)
    if first_heading:
        prefix = normalized[: first_heading.start()].rstrip("\n")
        suffix = normalized[first_heading.start() :]
        return f"{prefix}\n\n{new_section}\n{suffix}".rstrip("\n") + "\n"

    return (normalized.rstrip("\n") + f"\n\n{new_section}").lstrip("\n")


def extract_changelog_body(changelog: str, version: str) -> str | None:
    normalized = changelog.replace("\r\n", "\n")
    bounds = _find_section_bounds(normalized, version)
    if bounds is None:
        return None
    start, end = bounds
    section = normalized[start:end]
    lines = section.split("\n")[1:]
    return "\n".join(lines).strip()


def require_release_notes(version: str, root: Path = ROOT) -> Path:
    path = root / release_notes_path(version)
    if not path.is_file():
        raise FileNotFoundError(
            f"缺少发布说明：{release_notes_path(version)}\n"
            f"写法见 {RELEASE_NOTES_DIR}/README.md。"
        )
    return path


def read_status(version: str, root: Path = ROOT) -> ReleaseStatus:
    text = require_release_notes(version, root).read_text(encoding="utf-8")
    return parse_release_status(text)


def check_notes(
    version: str,
    root: Path = ROOT,
    previous_tag: str | None = None,
    require_unreleased: bool = True,
) -> Path:
    path = require_release_notes(version, root)
    text = path.read_text(encoding="utf-8")
    status = parse_release_status(text)
    if require_unreleased and status.state != "unreleased":
        reason = (
            f"已于 {status.date or '某日'} 发布"
            if status.state == "released"
            else "缺少 release-status 标记，按已发布处理"
        )
        raise ValueError(
            f"v{version} {reason}，不能再发一次：{release_notes_path(version)}"
        )
    problems, _ = validate_release_notes(text, version, previous_tag=previous_tag)
    if problems:
        detail = "\n".join(f"- {p}" for p in problems)
        raise ValueError(
            f"发布说明未通过门禁：{release_notes_path(version)}\n{detail}\n"
            f"写法见 {RELEASE_NOTES_DIR}/README.md。"
        )
    return path


def sync_changelog(version: str, root: Path = ROOT) -> Path:
    note_text = require_release_notes(version, root).read_text(encoding="utf-8")
    cl_path = root / CHANGELOG_FILE
    current = cl_path.read_text(encoding="utf-8") if cl_path.is_file() else "# 更新日志\n"
    updated = sync_changelog_text(current, version, note_text)
    cl_path.write_text(updated, encoding="utf-8")
    return cl_path


def check_changelog_synced(version: str, root: Path = ROOT) -> None:
    note_text = require_release_notes(version, root).read_text(encoding="utf-8")
    expected = render_changelog_section(note_text)
    cl_path = root / CHANGELOG_FILE
    if not cl_path.is_file():
        raise ValueError(f"缺少 {CHANGELOG_FILE}")
    actual = extract_changelog_body(cl_path.read_text(encoding="utf-8"), version)
    if actual is None:
        raise ValueError(
            f"{CHANGELOG_FILE} 缺少 ## {version} 小节；"
            f"请先运行 python3 -B scripts/release/notes.py --sync-changelog"
        )
    if actual != expected:
        raise ValueError(
            f"{CHANGELOG_FILE} 的 ## {version} 小节与 {release_notes_path(version)} 中文段不一致；"
            f"请运行 python3 -B scripts/release/notes.py --sync-changelog"
        )


def mark_released(version: str, date_str: str | None = None, root: Path = ROOT) -> Path:
    path = require_release_notes(version, root)
    target_date = date_str or dt.date.today().isoformat()
    text = path.read_text(encoding="utf-8")
    status = parse_release_status(text)
    if status.state == "released":
        raise ValueError(f"v{version} 已经是 released（{status.date}）")
    updated = mark_released_text(text, target_date)
    path.write_text(updated, encoding="utf-8")
    return path


def summarize_notes(text: str) -> str:
    parsed = parse_release_notes(text)
    return f"English {parsed.languages['en'].total} 条 / 中文 {parsed.languages['zh'].total} 条"


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Luvia 双语发布说明工具")
    group = parser.add_mutually_exclusive_group(required=True)
    group.add_argument("--status", action="store_true", help="输出当前版本发布状态")
    group.add_argument("--check", action="store_true", help="校验发布说明是否定稿合规")
    group.add_argument("--sync-changelog", action="store_true", help="同步中文段到 CHANGELOG.md")
    group.add_argument("--check-changelog", action="store_true", help="校验 CHANGELOG.md 已同步")
    group.add_argument("--mark-released", nargs="?", const="", metavar="YYYY-MM-DD", help="标记为已发布")
    group.add_argument("--path", action="store_true", help="输出发布说明相对路径")
    group.add_argument("--render-changelog", action="store_true", help="打印同步用的 CHANGELOG 小节")
    parser.add_argument("--version", help="指定版本号（默认读 apps/desktop/mygo.json）")
    parser.add_argument("--previous-tag", help="指定上一版本 tag（如 v0.7.3）")
    args = parser.parse_args(argv)

    try:
        version = (args.version or desktop_version(ROOT)).lstrip("v")
        if args.path:
            print(release_notes_path(version))
        elif args.status:
            status = read_status(version, ROOT)
            if status.state == "released":
                print(f"v{version}: released {status.date or ''}".strip())
            else:
                print(f"v{version}: {status.state}")
        elif args.check:
            path = check_notes(version, ROOT, previous_tag=args.previous_tag)
            print(f"ok: {path.relative_to(ROOT)}")
        elif args.sync_changelog:
            cl_path = sync_changelog(version, ROOT)
            print(f"synced: {cl_path.relative_to(ROOT)} (## {version})")
        elif args.check_changelog:
            check_changelog_synced(version, ROOT)
            print(f"ok: {CHANGELOG_FILE} (## {version}) matches {release_notes_path(version)}")
        elif args.mark_released is not None:
            date_arg = args.mark_released or None
            path = mark_released(version, date_str=date_arg, root=ROOT)
            print(f"marked released: {path.relative_to(ROOT)}")
        elif args.render_changelog:
            text = require_release_notes(version, ROOT).read_text(encoding="utf-8")
            print(render_changelog_section(text))
    except Exception as exc:  # noqa: BLE001
        print(str(exc), file=sys.stderr)
        return 1
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
