# Luvia iOS

基于 Swift 6、SwiftUI 与 AVFoundation 的 Luvia 原生 iOS 应用，首期同步适配 iPhone 与 iPad（最低系统版本 iOS 18+），面向个人免费 Apple ID 自签名侧载分发。

## 状态

已完成 **Phase 0–4** 实现并通过 GitHub Actions `macos-26` 构建与离线单测，当前处于 **Phase 5（离线收尾与待真机验收）**。

- `LuviaCore`：源规则契约、Rule DSL v1 解码/校验/引擎/加载器（含 `${env:NAME}` 声明扫描）、剧集标题解析与分期归类（含 `EpisodeShelf` / `EpisodePresentation`）、本地观看进度与已看记录（支持已看标记读写，兼容桌面端 JSON v1）、站外 B 站弹幕匹配（protobuf 分段解码、zlib/raw deflate 解压与三段优先级加载），以及离线单元测试与 `apps/luvia-rules` 夹具测试。
- `LuviaMedia`：OKLCH 主色提取、低清模糊背景生成、内存/磁盘 LRU 图片缓存、并发请求合并与降采样解码（含离线单元测试）。
- `LuviaCacheProxy`：基于 `Network.framework` `NWListener` 绑定 `127.0.0.1:0` 的回环 HTTP/1.1 视频缓存代理，含随机会话令牌校验、SSRF 私网/回环拦截与重定向降级/跨源敏感头剥离、HTTP/1.1 Keep-Alive 并行连接与 `StreamingHTTPRelay` 流式边下边播（非清单分片边收边发同时攒副本、并发单飞合并）、HLS 清单/分片/密钥重写与 `playbackHeaders` 透传、HTTP `Range` 分片读取、按字节预算（默认 512 MiB，未观看预热占四分之一份额先淘汰）LRU 落盘、下一集 HLS 前 3 片预热与挂起后重连恢复，含离线与回环集成测试。
- `LuviaPlayer`：`AVPlayer` + `AVURLAsset` 封装（后台音频会话、AirPlay、画中画、锁屏控制、两段式 `PlayerBufferingPolicy` 缓冲策略、加载前续播跳转、跳转代号保护 `aimTime`、`accessLog()` 下行速率采样回退与可选 `CISharpenLuminance` 锐化）、字节特征线路嗅探（已接入播放前 `Range` 探测接线）与自动回退、2 分钟解析缓存、兼容桌面端 `player.json` 的配置与按片面板记忆、独立插值弹幕时钟（含倍速切换 500ms 稳定期与 0.25 差速上限）与车道排版引擎，含离线单元测试。
- `LuviaDesign`：映射根目录 [DESIGN.md](../../DESIGN.md) 的深浅语义 Token、三组弹簧参数、Red Hat 字体注册、`CircularRoundedRect`、`DropShape` / `BreathingDrop`、`Ghost` 占位与共用组件（含单元测试）。
- `Luvia` App Target：`Assets.xcassets`（33 个 Tabler template 图标与 `AppIcon`）、`Localizable.xcstrings`（`en` 源语言，默认回落 `zh-Hans`）、`PrivacyInfo.xcprivacy` Required Reason API 声明（`UserDefaults` `CA92.1`、`FileTimestamp` `C617.1`）、播放页与浮层 VoiceOver 标签及选中语义、Keychain 访问密钥存储、iPhone/iPad 自适应壳层、五页浏览壳层、完整 `Title page` 详情页与全屏 `PlayerView`（横屏右侧贴边 / 竖屏底部升起 `Episode pane`、独立弹幕浮层与视频设置浮层、触控手势、退出/切集写回续播与已看状态），并在设置页提供视频缓存容量显示与清理。

尚未完成或实机验证：`LuviaUITests` 模拟器冒烟测试与深浅主题截图上传、`WindowedManifest` 按窗口弹幕拉取；以及真机侧载、深浅主题目视对比度、内置规则与 Keychain 实机读写、真实 HLS 播放与切线、PiP / AirPlay（注：走回环代理时的局域网投屏与 `AVPlayerItemVideoOutput` + Metal 超分仍待后续单独评估）、锁屏控制、触控手势竞争、倍速弹幕同步、后台挂起恢复、长时间播放内存/发热、VoiceOver 朗读与 Dynamic Type 极端字号验收。

## 目录结构

| 路径 | 职责 |
| --- | --- |
| `project.yml` | XcodeGen 工程定义（唯一工程源，不提交或手改 `.xcodeproj`） |
| `LuviaKit/` | 本地 Swift Package（Swift 6.0，iOS 18+ / macOS 15+），含 `LuviaCore`、`LuviaMedia`、`LuviaDesign`、`LuviaCacheProxy`、`LuviaPlayer` 及对应测试 |
| `Luvia/` | iOS App Target（`app.luvia.ios`），含 `App/`、`Shared/`、`Features/` 与 `Resources/` |
| `AGENTS.md` | 本应用的 Swift/SwiftUI 专属约束（继承仓库根目录 `AGENTS.md`） |

## 环境与验证

本应用需要 Xcode（iOS 18+ SDK）、Swift 6 工具链与 XcodeGen。仓库开发机若为 Linux/Windows，统一通过 GitHub Actions 工作流 `.github/workflows/ios.yml`（`macos-26`）完成测试、覆盖率汇总与无签名模拟器构建；手动触发或推送 `ios-v*` tag 时，`unsigned-ipa` 并行独立运行以减少二次排队。

从共享母版重新生成 iOS `Assets.xcassets`：

```sh
python3 -B scripts/generate-ios-icons.py
```

在 macOS 上运行核心单测与覆盖率：

```sh
cd apps/ios/LuviaKit && swift test --enable-code-coverage
```

在 macOS 上生成 Xcode 工程并做无签名模拟器构建：

```sh
cd apps/ios && xcodegen generate
xcodebuild -project Luvia.xcodeproj -scheme Luvia \
  -destination 'generic/platform=iOS Simulator' \
  CODE_SIGNING_ALLOWED=NO build
```

## 个人免费 Apple ID 与规则说明

- **Bundle ID**：工程默认标识为 `app.luvia.ios`；SideStore / AltStore / Sideloadly 重签时会自动追加团队后缀，无需提前在 Apple Developer 后台注册。桌面端 `apps/desktop/mygo.json` 保持不动。
- **Entitlements 约束**：不声明 iCloud/CloudKit、Push Notifications、Associated Domains、App Groups 或自定义 `keychain-access-groups`。Keychain 仅使用默认访问组（`kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly`）。保留 `UIBackgroundModes: audio`（后台音频与画中画）及 `UIFileSharingEnabled`（在「文件」App 管理 `Documents/rules/`）。
- **规则优先级**：`LUVIA_RULES_DIR` 环境变量 → `Documents/rules/`（非空时）→ `Application Support/Luvia/rules/`（非空时）→ App Bundle 内置 `luvia-rules/`。
- **未签名 `.ipa` 与 SideStore 源**：在 GitHub Actions 手动触发 `.github/workflows/ios.yml`（默认同时开启 `package_ipa` 与 `publish_release`）或推送 `ios-v*` tag 时，会以 `CODE_SIGNING_ALLOWED=NO` 归档产出 `Luvia-unsigned.ipa`，并更新预发布版 `ios-latest`（标记为 prerelease，不覆盖桌面端 `Latest`）及订阅源 `https://github.com/orbcast/luvia/releases/download/ios-latest/source.json`。在 SideStore / AltStore 添加该源即可一键安装与更新，并配合 SideStore 本地回环 VPN 与快捷指令定时刷新实现免连电脑自动续签。
- **已知限制**：免费账号签名有效期为 7 天，单台设备同时最多安装 3 个自签应用；Linux/Windows 开发环境无 Swift / Xcode 工具链，实际编译、单测与覆盖率结果以 GitHub Actions `macos-26` 为准。

## 导航与字体约定

- **iPhone 导航**：底部 4 个主 Tab（发现、资源库、追剧、搜索），设置页通过顶部齿轮入口打开。
- **iPad 导航**：使用 `TabView(.sidebarAdaptable)` 适配顶部悬浮标签栏与侧栏。
- **共享字体**：工程直接引用根目录 [assets/fonts/](../../assets/fonts/README.md) 中的 `red-hat-display.ttf` 与 `red-hat-text.ttf`（`UIAppFonts` + `CTFontManagerRegisterFontsForURL`），不另存独立副本。
