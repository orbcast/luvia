#!/usr/bin/env python3
"""Validate upstream SVG handling without weakening authored-text hygiene."""
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

spec = importlib.util.spec_from_file_location(
    "check_rules", Path(__file__).with_name("check-rules.py"))
rules = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rules)


class TextHygieneTests(unittest.TestCase):
    def check_file(self, path, content):
        with tempfile.TemporaryDirectory() as directory:
            file = Path(directory) / path
            file.parent.mkdir(parents=True, exist_ok=True)
            file.write_bytes(content)
            with patch.object(rules, "ROOT", directory):
                return rules.check_text_hygiene([path])

    def test_upstream_svg_can_preserve_absent_final_newline(self):
        self.assertEqual(self.check_file(
            "assets/ui-icons/tabler/tabler--search.svg", b"<svg/>"), [])

    def test_other_files_still_require_final_newline(self):
        for path in ("README.md", "assets/icons/mark.svg",
                     "assets/ui-icons/tabler/local.svg", "apps/desktop/main.go"):
            with self.subTest(path=path):
                self.assertTrue(any("缺少结尾换行" in item
                                    for item in self.check_file(path, b"text")))

    def test_upstream_svg_still_rejects_crlf_and_trailing_spaces(self):
        result = self.check_file("assets/ui-icons/tabler/tabler--search.svg",
                                 b"<svg>\r\n<g/> \n</svg>")
        self.assertTrue(any("CRLF" in item for item in result))
        self.assertTrue(any("多余空白" in item for item in result))


class ExampleEnvTests(unittest.TestCase):
    """示例模板可以入库，但只能列变量名，不能带真实值。"""

    def check(self, content):
        with tempfile.TemporaryDirectory() as directory:
            file = Path(directory) / ".env.example"
            file.write_text(content, encoding="utf-8")
            with patch.object(rules, "ROOT", directory):
                return rules.check_secrets([".env.example"])

    def test_example_with_empty_values_is_allowed(self):
        self.assertEqual(self.check("# 说明\nKANJU_SECRET=\n"), [])

    def test_real_env_files_stay_blocked(self):
        for path in (".env", ".env.local", "apps/desktop/.env.example.local"):
            with self.subTest(path=path):
                with tempfile.TemporaryDirectory() as directory:
                    file = Path(directory) / path
                    file.parent.mkdir(parents=True, exist_ok=True)
                    file.write_text("KANJU_SECRET=\n", encoding="utf-8")
                    with patch.object(rules, "ROOT", directory):
                        self.assertTrue(rules.check_secrets([path]),
                                        f"{path} 应当被当成密钥文件拦下")

    def test_example_with_a_value_is_rejected(self):
        self.assertTrue(any("必须留空" in item
                            for item in self.check("KANJU_SECRET=abc123\n")))


class IOSRuleTests(unittest.TestCase):
    def write_and_check_swift(self, path, content):
        with tempfile.TemporaryDirectory() as directory:
            file = Path(directory) / path
            file.parent.mkdir(parents=True, exist_ok=True)
            file.write_text(content, encoding="utf-8")
            with patch.object(rules, "ROOT", directory):
                return rules.check_ios_sources([path])

    def write_and_check_xcstrings(self, payload):
        path = "apps/ios/Luvia/Resources/Localizable.xcstrings"
        with tempfile.TemporaryDirectory() as directory:
            file = Path(directory) / path
            file.parent.mkdir(parents=True, exist_ok=True)
            file.write_text(json.dumps(payload), encoding="utf-8")
            with patch.object(rules, "ROOT", directory):
                return rules.check_ios_xcstrings([path])

    def test_ios_blocks_system_name_and_hardcoded_colors(self):
        path = "apps/ios/Luvia/Features/SampleView.swift"
        bad = 'let a = Image(systemName: "play")\nlet b = Color(hex: 0x112233)\nlet c = "#FF00AA"\n'
        problems = self.write_and_check_swift(path, bad)
        self.assertTrue(any("Image(systemName:)" in item for item in problems))
        self.assertTrue(any("十六进制色值构造" in item for item in problems))
        self.assertTrue(any("#FF00AA" in item for item in problems))

    def test_ios_allows_token_files_and_bitwise_masks(self):
        palette = self.write_and_check_swift(
            "apps/ios/LuviaKit/Sources/LuviaDesign/LuviaPalette.swift",
            "let accent = RGBA(hex: 0x1766B8)\n",
        )
        engine = self.write_and_check_swift(
            "apps/ios/LuviaKit/Sources/LuviaCore/Engine/RuleEngine.swift",
            "let mask = value & 0xFFFFFF\n// Image(systemName: \"ignored\")\n",
        )
        dynamic_danmaku = self.write_and_check_swift(
            "apps/ios/Luvia/Features/Player/DanmakuOverlayView.swift",
            "return LuviaPalette.fixed(LuviaPalette.RGBA(hex: rgb, alpha: 1.0))\n",
        )
        self.assertEqual(palette, [])
        self.assertEqual(engine, [])
        self.assertEqual(dynamic_danmaku, [])

    def test_ios_xcstrings_checks_missing_and_empty_translations(self):
        complete = {
            "sourceLanguage": "en",
            "strings": {
                "ok": {
                    "localizations": {
                        "en": {"stringUnit": {"state": "translated", "value": "OK"}},
                        "zh-Hans": {"stringUnit": {"state": "translated", "value": "确定"}},
                    }
                },
                "brand": {"shouldTranslate": False},
            },
        }
        self.assertEqual(self.write_and_check_xcstrings(complete), [])

        incomplete = {
            "sourceLanguage": "en",
            "strings": {
                "a": {
                    "localizations": {
                        "en": {"stringUnit": {"state": "translated", "value": "A"}},
                        "zh-Hans": {"stringUnit": {"state": "translated", "value": "甲"}},
                    }
                },
                "b": {
                    "localizations": {
                        "en": {"stringUnit": {"state": "translated", "value": "  "}},
                    }
                },
            },
        }
        problems = self.write_and_check_xcstrings(incomplete)
        self.assertTrue(any("缺少 en 译文" in item for item in problems))
        self.assertTrue(any("缺少 zh-Hans 译文" in item for item in problems))


if __name__ == "__main__":
    unittest.main()
