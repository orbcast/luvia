"""Unit tests for scripts/release/*.py."""

from __future__ import annotations

import json
import sys
import tempfile
import unittest
from pathlib import Path

RELEASE_DIR = Path(__file__).resolve().parent
if str(RELEASE_DIR) not in sys.path:
    sys.path.insert(0, str(RELEASE_DIR))

import collect_commits  # noqa: E402
import notes  # noqa: E402
import preflight  # noqa: E402
import version  # noqa: E402


VALID_NOTE = """# Luvia 0.7.5
<!-- release-status: unreleased -->

## English

### Improvements

- Switching lines now stops old downloads immediately for faster startup.

### Fixes

- Fixed missing window buttons on Windows and Linux.

## 中文

### 改进

- 切换播放线路时立即停止旧线路下载，换线与起播更快。

### 修复

- 修复 Windows 与 Linux 主窗口按钮缺失的问题。

**Full Changelog**: https://github.com/orbcast/luvia/compare/v0.7.4...v0.7.5
"""


def make_repo_fixture(tmp: Path, ver: str = "0.7.4", note_text: str | None = None) -> Path:
    (tmp / "apps/desktop").mkdir(parents=True, exist_ok=True)
    (tmp / "apps/desktop/mygo.json").write_text(
        json.dumps({"name": "Luvia", "version": ver}, indent=2) + "\n",
        encoding="utf-8",
    )
    (tmp / ".github/release-notes").mkdir(parents=True, exist_ok=True)
    if note_text is not None:
        (tmp / f".github/release-notes/v{ver}.md").write_text(note_text, encoding="utf-8")
    (tmp / "CHANGELOG.md").write_text(
        "# 更新日志\n\n说明。\n\n## 0.7.4\n\n- 旧条目。\n",
        encoding="utf-8",
    )
    return tmp


class TestReleaseNotes(unittest.TestCase):
    def test_valid_bilingual_note_passes(self) -> None:
        problems, warnings = notes.validate_release_notes(
            VALID_NOTE, version="0.7.5", previous_tag="v0.7.4"
        )
        self.assertEqual(problems, [])
        self.assertEqual(warnings, [])

    def test_rejects_mismatched_counts_and_order(self) -> None:
        bad = VALID_NOTE.replace(
            "- 修复 Windows 与 Linux 主窗口按钮缺失的问题。\n",
            "",
        )
        problems, _ = notes.validate_release_notes(bad, version="0.7.5", previous_tag="v0.7.4")
        self.assertTrue(any("数量不一致" in p for p in problems))

    def test_rejects_internal_terms_paths_and_placeholders(self) -> None:
        bad = VALID_NOTE.replace(
            "Fixed missing window buttons on Windows and Linux.",
            "Refactor `main.go` in apps/desktop for #29 TODO",
        )
        problems, _ = notes.validate_release_notes(bad, version="0.7.5", previous_tag="v0.7.4")
        self.assertTrue(any("文件名" in p for p in problems))
        self.assertTrue(any("仓库路径" in p for p in problems))
        self.assertTrue(any("issue / PR 编号" in p for p in problems))
        self.assertTrue(any("内部工程术语" in p for p in problems))
        self.assertTrue(any("占位文字" in p for p in problems))

    def test_rejects_wrong_language_order(self) -> None:
        bad = """# Luvia 0.7.5
<!-- release-status: unreleased -->

## 中文

### 改进

- 改进一。

## English

### Improvements

- Improvement one.

**Full Changelog**: https://github.com/orbcast/luvia/compare/v0.7.4...v0.7.5
"""
        problems, _ = notes.validate_release_notes(bad, version="0.7.5", previous_tag="v0.7.4")
        self.assertTrue(any("语言顺序" in p for p in problems))

    def test_rejects_too_many_or_too_long_items(self) -> None:
        en_items = "\n".join(f"- Item {i}." for i in range(7))
        zh_items = "\n".join(f"- 条目 {i}。" for i in range(7))
        bad = (
            "# Luvia 0.7.5\n<!-- release-status: unreleased -->\n\n"
            f"## English\n\n### New\n\n{en_items}\n\n"
            f"## 中文\n\n### 新增\n\n{zh_items}\n\n"
            "**Full Changelog**: https://github.com/orbcast/luvia/compare/v0.7.4...v0.7.5\n"
        )
        problems, _ = notes.validate_release_notes(bad, version="0.7.5", previous_tag="v0.7.4")
        self.assertTrue(any("超过上限" in p for p in problems))

        long_zh = "很" * 95
        bad_len = VALID_NOTE.replace("切换播放线路时立即停止旧线路下载，换线与起播更快。", long_zh)
        problems, _ = notes.validate_release_notes(bad_len, version="0.7.5", previous_tag="v0.7.4")
        self.assertTrue(any("条目过长" in p for p in problems))

    def test_rejects_wrong_footer(self) -> None:
        bad = VALID_NOTE.replace("v0.7.4...v0.7.5", "v0.7.3...v0.7.5")
        problems, _ = notes.validate_release_notes(bad, version="0.7.5", previous_tag="v0.7.4")
        self.assertTrue(any("Full Changelog" in p for p in problems))

    def test_mark_released_and_sync_changelog(self) -> None:
        with tempfile.TemporaryDirectory() as td:
            root = make_repo_fixture(Path(td), ver="0.7.5", note_text=VALID_NOTE)
            notes.sync_changelog("0.7.5", root)
            notes.check_changelog_synced("0.7.5", root)
            cl = (root / "CHANGELOG.md").read_text(encoding="utf-8")
            self.assertIn("## 0.7.5", cl)
            self.assertIn("- 改进：切换播放线路时立即停止旧线路下载，换线与起播更快。", cl)
            self.assertIn("- 修复：修复 Windows 与 Linux 主窗口按钮缺失的问题。", cl)
            self.assertIn("## 0.7.4", cl)

            # Updating the same version replaces instead of duplicating.
            notes.sync_changelog("0.7.5", root)
            cl2 = (root / "CHANGELOG.md").read_text(encoding="utf-8")
            self.assertEqual(cl2.count("## 0.7.5"), 1)

            notes.mark_released("0.7.5", date_str="2026-12-25", root=root)
            status = notes.read_status("0.7.5", root)
            self.assertEqual(status.state, "released")
            self.assertEqual(status.date, "2026-12-25")

            with self.assertRaises(ValueError):
                notes.check_notes("0.7.5", root)

    def test_unmarked_note_treated_as_released(self) -> None:
        unmarked = VALID_NOTE.replace("<!-- release-status: unreleased -->\n", "")
        self.assertEqual(notes.parse_release_status(unmarked).state, "unmarked")


class TestReleaseVersion(unittest.TestCase):
    def test_classify_bump(self) -> None:
        self.assertEqual(version.classify_bump("0.7.4", "0.7.5"), "patch")
        self.assertEqual(version.classify_bump("0.7.4", "0.8.0"), "minor")
        self.assertEqual(version.classify_bump("0.7.4", "1.0.0"), "major")
        self.assertEqual(version.classify_bump("0.7.4", "0.7.6"), "irregular")
        self.assertEqual(version.classify_bump("0.7.4", "0.8.1"), "irregular")
        self.assertEqual(version.classify_bump("0.7.4", "0.7.4"), "invalid")
        self.assertEqual(version.classify_bump("0.7.4", "0.7.3"), "invalid")

    def test_start_next_and_retarget(self) -> None:
        released_note = VALID_NOTE.replace("unreleased", "released 2026-12-25")
        with tempfile.TemporaryDirectory() as td:
            root = make_repo_fixture(Path(td), ver="0.7.5", note_text=released_note)
            new_ver, note_path = version.start_next("patch", root, previous_version="0.7.5")
            self.assertEqual(new_ver, "0.7.6")
            self.assertTrue(note_path.is_file())
            self.assertEqual(notes.desktop_version(root), "0.7.6")
            self.assertEqual(notes.read_status("0.7.6", root).state, "unreleased")

            # Cannot start-next while current is unreleased.
            with self.assertRaises(ValueError):
                version.start_next("patch", root, previous_version="0.7.5")

            # Retarget unreleased 0.7.6 -> 0.8.0.
            old, new, retargeted = version.retarget("0.8.0", root, previous_version="0.7.5")
            self.assertEqual((old, new), ("0.7.6", "0.8.0"))
            self.assertFalse(note_path.exists())
            self.assertTrue(retargeted.is_file())
            self.assertIn("# Luvia 0.8.0", retargeted.read_text(encoding="utf-8"))
            self.assertIn("compare/v0.7.5...v0.8.0", retargeted.read_text(encoding="utf-8"))
            self.assertEqual(notes.desktop_version(root), "0.8.0")


class TestPreflight(unittest.TestCase):
    def _base_facts(self) -> dict:
        return {
            "tag": "v0.7.5",
            "package_version": "0.7.5",
            "notes": VALID_NOTE,
            "changelog_body": notes.render_changelog_section(VALID_NOTE),
            "local_tag_exists": False,
            "remote_tag_exists": False,
            "github_release_exists": False,
            "latest_released": "0.7.4",
            "allow_irregular": False,
            "branch": "main",
            "head": "abc1234 chore(release): 合并 dev 发布 v0.7.5",
            "dev_merged": True,
            "tree_differs_from_dev": "",
            "dirty": "",
            "commit_count": 3,
        }

    def test_passing_preflight(self) -> None:
        problems, warnings, summary = preflight.evaluate_preflight(self._base_facts())
        self.assertEqual(problems, [])
        self.assertEqual(warnings, [])
        self.assertTrue(any("v0.7.5" in line for line in summary))

    def test_blocks_irregular_bump_unless_allowed(self) -> None:
        facts = self._base_facts()
        facts["latest_released"] = "0.7.2"
        problems, _, _ = preflight.evaluate_preflight(facts)
        self.assertTrue(any("跳了号" in p for p in problems))

        facts["allow_irregular"] = True
        facts["notes"] = VALID_NOTE.replace("v0.7.4...v0.7.5", "v0.7.2...v0.7.5")
        problems, warnings, _ = preflight.evaluate_preflight(facts)
        self.assertEqual(problems, [])
        self.assertTrue(any("allow-irregular" in w for w in warnings))

    def test_blocks_branch_dirty_and_existing_tag(self) -> None:
        facts = self._base_facts()
        facts["branch"] = "dev"
        facts["dirty"] = " M README.md"
        facts["remote_tag_exists"] = True
        facts["changelog_body"] = "- 旧内容"
        problems, _, _ = preflight.evaluate_preflight(facts)
        self.assertTrue(any("当前分支是 dev" in p for p in problems))
        self.assertTrue(any("未提交的改动" in p for p in problems))
        self.assertTrue(any("远端已有 tag" in p for p in problems))
        self.assertTrue(any("不一致" in p for p in problems))


class TestCollectCommits(unittest.TestCase):
    def test_parse_and_format_digest(self) -> None:
        raw = (
            f"a1b2c3d{collect_commits.FIELD}fix(desktop): 修复换线 #29{collect_commits.FIELD}"
            f"旧线路下载没停导致抢带宽。\n\n第二段忽略。{collect_commits.RECORD}"
        )
        commits = collect_commits.parse_commit_log(raw)
        self.assertEqual(len(commits), 1)
        self.assertEqual(commits[0]["why"], "旧线路下载没停导致抢带宽。")
        areas = collect_commits.summarize_areas(["apps/desktop/a.go", "apps/desktop/b.go", "docs/x.md"])
        self.assertEqual(areas, [("apps/desktop", 2), ("docs", 1)])
        digest = collect_commits.format_digest("v0.7.4", "HEAD", commits, areas, 3)
        self.assertIn("a1b2c3d fix(desktop): 修复换线 #29", digest)
        self.assertIn("关联：#29", digest)
        self.assertIn("动机：旧线路下载没停导致抢带宽。", digest)


if __name__ == "__main__":
    unittest.main()
