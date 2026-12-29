#!/usr/bin/env python3
"""Tests for iOS Assets.xcassets generation from shared Tabler and brand masters."""
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest

spec = importlib.util.spec_from_file_location(
    "generate_ios_icons", Path(__file__).with_name("generate-ios-icons.py")
)
generator = importlib.util.module_from_spec(spec)
spec.loader.exec_module(generator)


class GenerateIOSIconsTests(unittest.TestCase):
    def test_normalizes_template_svg_for_actool(self):
        raw = '<svg xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" viewBox="0 0 24 24"><path stroke="currentColor" d="M0 0"/></svg>'
        normalized = generator.normalize_template_svg(raw)
        self.assertIn('width="24"', normalized)
        self.assertIn('height="24"', normalized)
        self.assertIn("#000000", normalized)
        self.assertNotIn("currentColor", normalized)
        self.assertTrue(normalized.endswith("\n"))

    def test_rejects_svg_without_viewbox(self):
        with self.assertRaises(ValueError):
            generator.normalize_template_svg('<svg width="1em" height="1em"></svg>')

    def test_generates_imagesets_with_template_intent_and_namespace(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            source = root / "src"
            source.mkdir()
            assets = root / "Assets.xcassets"
            for name in generator.ICONS:
                (source / f"tabler--{name}.svg").write_text(
                    '<svg xmlns="http://www.w3.org/2000/svg" width="1em" height="1em" viewBox="0 0 24 24"><path stroke="currentColor" d="M1 1"/></svg>',
                    encoding="utf-8",
                )
            generator.generate_icons(source, assets)

            icons_contents = json.loads((assets / "Icons" / "Contents.json").read_text(encoding="utf-8"))
            self.assertTrue(icons_contents["properties"]["provides-namespace"])

            for name in generator.ICONS:
                imageset = assets / "Icons" / f"{name}.imageset"
                meta = json.loads((imageset / "Contents.json").read_text(encoding="utf-8"))
                self.assertEqual(meta["properties"]["template-rendering-intent"], "template")
                self.assertTrue(meta["properties"]["preserves-vector-representation"])
                self.assertTrue((imageset / f"{name}.svg").is_file())

    def test_missing_master_fails(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            with self.assertRaises(FileNotFoundError):
                generator.generate_icons(root / "empty", root / "Assets.xcassets")


if __name__ == "__main__":
    unittest.main()
