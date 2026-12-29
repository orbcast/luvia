# 共享字体

跨应用复用的界面字体母版放在这里，避免各端各自维护不同版本。

| 文件 | 字体家族 | 授权 |
| --- | --- | --- |
| `red-hat-display.ttf` | Red Hat Display Variable | SIL OFL 1.1（见 `OFL.txt`） |
| `red-hat-text.ttf` | Red Hat Text Variable | SIL OFL 1.1（见 `OFL.txt`） |
| `OFL.txt` | SIL Open Font License 1.1 | — |

中文由各平台回落到系统字体（macOS / iOS 为 PingFang SC，Windows 为 Microsoft YaHei）。

## 同步与消费

- **`apps/desktop`**：Go 的 `//go:embed` 不能跨出模块目录引用上级路径，因此 `apps/desktop/internal/design/fonts/` 保留了一份内嵌副本，与本目录字节一致；更新字体时先改本目录母版，再同步覆盖桌面端内嵌副本。
- **`apps/ios`**：Phase 2 接入 `LuviaDesign` 时直接由工程配置或同步脚本引用本目录母版，不另存独立源文件。
