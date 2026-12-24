# Tabler 界面图标

本目录保存桌面应用实际使用的 Tabler SVG 母版，以及 Iconify 技能脚本生成的 `manifest.json`。图标由 **Paweł Kuna** 创作，使用 **MIT** 许可，来源为 [tabler-icons](https://github.com/tabler/tabler-icons)。每个图标的完整标识、原始 URL、作者、许可和 SHA-256 均记录在清单中。

描边图标表示普通操作，带 `-filled` 的实心图标只用于播放、暂停和已追剧标记。SVG 保留下载原始字节与 `currentColor`，不手动修改、格式化或按主题复制。

从仓库根目录执行 `make icons-check` 离线校验来源与哈希；执行 `python3 -B scripts/generate-desktop-icons.py` 生成桌面 `internal/icons/icons_gen.go`，执行 `make check-gen` 确认生成物同步。获取或更换母版必须使用 [use-iconify-skill](../../../.agents/skills/use-iconify-skill/SKILL.md) 的脚本；品牌图标走独立的 [assets/icons](../../icons/README.md) 流程。
