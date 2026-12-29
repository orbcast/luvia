#!/usr/bin/env python3
"""Generate iOS Assets.xcassets (Tabler template icons and AppIcon) from shared masters."""
from __future__ import annotations

import json
from pathlib import Path
import re
import shutil
import subprocess
import sys

ICON_ROOT = "assets/ui-icons/tabler"
APP_ICON_MASTER = "assets/icons/app-icon-dark-fullbleed.webp"
OUTPUT_ASSETS = "apps/ios/Luvia/Resources/Assets.xcassets"

ICONS = (
    "alert-circle",
    "arrows-maximize",
    "arrows-minimize",
    "arrows-sort",
    "bookmark",
    "bookmark-filled",
    "check",
    "chevron-down",
    "chevron-left",
    "chevron-right",
    "copy",
    "flame",
    "info-circle",
    "layout-grid",
    "list",
    "minus",
    "picture-in-picture",
    "picture-in-picture-off",
    "pin",
    "player-pause-filled",
    "player-play-filled",
    "player-skip-back",
    "player-skip-forward",
    "player-track-next",
    "refresh",
    "rewind-backward-10",
    "rewind-forward-10",
    "search",
    "settings",
    "square",
    "volume",
    "volume-off",
    "x",
)

VIEWBOX_RE = re.compile(r'viewBox="0 0 (\d+(?:\.\d+)?) (\d+(?:\.\d+)?)"')


def normalize_template_svg(raw_svg: str) -> str:
    """Convert `width/height="1em"` and `currentColor` for Xcode actool template SVGs."""
    match = VIEWBOX_RE.search(raw_svg)
    if not match:
        raise ValueError("SVG is missing a 0-origin viewBox")
    width, height = match.group(1), match.group(2)
    svg = raw_svg.replace('width="1em"', f'width="{width}"', 1)
    svg = svg.replace('height="1em"', f'height="{height}"', 1)
    svg = svg.replace("currentColor", "#000000")
    if not svg.endswith("\n"):
        svg += "\n"
    return svg


def catalog_contents() -> str:
    return json.dumps({"info": {"author": "xcode", "version": 1}}, indent=2) + "\n"


def icon_imageset_contents(filename: str) -> str:
    data = {
        "images": [
            {
                "filename": filename,
                "idiom": "universal",
            }
        ],
        "info": {
            "author": "xcode",
            "version": 1,
        },
        "properties": {
            "preserves-vector-representation": True,
            "template-rendering-intent": "template",
        },
    }
    return json.dumps(data, indent=2) + "\n"


def app_icon_contents() -> str:
    data = {
        "images": [
            {
                "filename": "AppIcon.png",
                "idiom": "universal",
                "platform": "ios",
                "size": "1024x1024",
            }
        ],
        "info": {
            "author": "xcode",
            "version": 1,
        },
    }
    return json.dumps(data, indent=2) + "\n"


def generate_icons(source_dir: Path, assets_dir: Path) -> None:
    icons_dir = assets_dir / "Icons"
    icons_dir.mkdir(parents=True, exist_ok=True)
    (assets_dir / "Contents.json").write_text(catalog_contents(), encoding="utf-8")
    (icons_dir / "Contents.json").write_text(
        json.dumps(
            {"info": {"author": "xcode", "version": 1}, "properties": {"provides-namespace": True}},
            indent=2,
        )
        + "\n",
        encoding="utf-8",
    )
    for name in ICONS:
        src = source_dir / f"tabler--{name}.svg"
        raw = src.read_text(encoding="utf-8")
        normalized = normalize_template_svg(raw)
        imageset = icons_dir / f"{name}.imageset"
        imageset.mkdir(parents=True, exist_ok=True)
        filename = f"{name}.svg"
        (imageset / filename).write_text(normalized, encoding="utf-8")
        (imageset / "Contents.json").write_text(icon_imageset_contents(filename), encoding="utf-8")


def generate_app_icon(master_webp: Path, assets_dir: Path) -> None:
    if not master_webp.is_file():
        raise FileNotFoundError(f"missing app icon master: {master_webp}")
    appicon_dir = assets_dir / "AppIcon.appiconset"
    appicon_dir.mkdir(parents=True, exist_ok=True)
    out_png = appicon_dir / "AppIcon.png"
    try:
        from PIL import Image  # type: ignore

        with Image.open(master_webp) as img:
            rgb = img.convert("RGB")
            if rgb.size != (1024, 1024):
                rgb = rgb.resize((1024, 1024), Image.Resampling.LANCZOS)
            rgb.save(out_png, format="PNG", optimize=True)
    except ImportError:
        dwebp = shutil.which("dwebp")
        if not dwebp:
            raise RuntimeError("requires Pillow or dwebp to convert app icon master")
        subprocess.run([dwebp, "-quiet", str(master_webp), "-o", str(out_png)], check=True)
    (appicon_dir / "Contents.json").write_text(app_icon_contents(), encoding="utf-8")


def main() -> int:
    root = Path(__file__).resolve().parent.parent
    assets_dir = root / OUTPUT_ASSETS
    generate_icons(root / ICON_ROOT, assets_dir)
    generate_app_icon(root / APP_ICON_MASTER, assets_dir)
    print(f"generated {len(ICONS)} template icons and AppIcon in {OUTPUT_ASSETS}")
    return 0


if __name__ == "__main__":
    sys.exit(main())
