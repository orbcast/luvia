# Luvia iOS

基于 Swift 6、SwiftUI 与 AVFoundation 的 Luvia 原生 iOS 应用，首期同步适配 iPhone 与 iPad（最低系统版本 iOS 18+），面向个人免费 Apple ID 自签名侧载分发。

## 状态

当前处于 **Phase 3（详情页与本地状态闭环）**。

- `LuviaCore`：源规则契约、Rule DSL v1 解码/校验/引擎/加载器（含 `${env:NAME}` 声明扫描）、剧集标题解析与分期归类（含 `EpisodeShelf` / `EpisodePresentation`）、本地观看进度与已看记录（支持已看标记读写，兼容桌面端 JSON v1），以及离线单元测试与 `apps/luvia-rules` 夹具测试。
- `LuviaMedia`：OKLCH 主色提取、低清模糊背景生成、内存/磁盘 LRU 图片缓存、并发请求合并与降采样解码（含离线单元测试）。
- `LuviaDesign`：映射根目录 [DESIGN.md](../../DESIGN.md) 的深浅语义 Token、三组弹簧参数、Red Hat 字体注册、`CircularRoundedRect`、`DropShape` / `BreathingDrop`、`Ghost` 占位与共用组件（含单元测试）。
- `Luvia` App Target：`Assets.xcassets`（33 个 Tabler template 图标与 `AppIcon`）、`Localizable.xcstrings`（`en` 源语言，默认回落 `zh-Hans`）、Keychain 访问密钥存储、iPhone（4 主 Tab + 顶部齿轮打开设置）与 iPad（`TabView(.sidebarAdaptable)`）壳层、五页浏览壳层，以及完整 `Title page` 详情页（剧照底色、`Ghost` 占位与 14pt 到齐淡入、`Episode matrix` / `Edition grid`、追剧与已看标记闭环、概览/角色/制作人员切换及 Phase 4 播放入口预留）。

回环视频缓存代理（`LuviaCacheProxy`）与播放器/弹幕引擎（`LuviaPlayer`）将在 Phase 4 接入。

## 目录结构

| 路径 | 职责 |
| --- | --- |
| `project.yml` | XcodeGen 工程定义（唯一工程源，不提交或手改 `.xcodeproj`） |
| `LuviaKit/` | 本地 Swift Package（Swift 6.0，iOS 18+ / macOS 15+），含 `LuviaCore`、`LuviaMedia`、`LuviaDesign` 及对应测试 |
| `Luvia/` | iOS App Target（`app.luvia.ios`），含 `App/`、`Shared/`、`Features/` 与 `Resources/` |
| `AGENTS.md` | 本应用的 Swift/SwiftUI 专属约束（继承仓库根目录 `AGENTS.md`） |

## 环境与验证

本应用需要 Xcode（iOS 18+ SDK）、Swift 6 工具链与 XcodeGen。仓库开发机若为 Linux/Windows，统一通过 GitHub Actions 工作流 `.github/workflows/ios.yml`（单个 `macos-26` job）完成测试、覆盖率汇总与无签名模拟器构建。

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
- **未签名 `.ipa`**：在 GitHub Actions 手动触发 `.github/workflows/ios.yml`（或推送 `ios-v*` tag）时以 `CODE_SIGNING_ALLOWED=NO` 归档产出 `Luvia-unsigned.ipa` artifact。
- **已知限制**：免费账号签名有效期为 7 天，单台设备同时最多安装 3 个自签应用；Linux 开发环境无 Swift / Xcode 工具链，实际编译、单测与覆盖率结果以 GitHub Actions `macos-26` 为准。

## 导航与字体约定

- **iPhone 导航**：底部 4 个主 Tab（发现、资源库、追剧、搜索），设置页通过顶部齿轮入口打开。
- **iPad 导航**：使用 `TabView(.sidebarAdaptable)` 适配顶部悬浮标签栏与侧栏。
- **共享字体**：工程直接引用根目录 [assets/fonts/](../../assets/fonts/README.md) 中的 `red-hat-display.ttf` 与 `red-hat-text.ttf`（`UIAppFonts` + `CTFontManagerRegisterFontsForURL`），不另存独立副本。
