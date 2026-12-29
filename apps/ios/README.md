# Luvia iOS

基于 Swift 6、SwiftUI 与 AVFoundation 的 Luvia 原生 iOS 应用，首期同步适配 iPhone 与 iPad（最低系统版本 iOS 18+），面向个人免费 Apple ID 自签名侧载分发。

## 状态

当前处于 **Phase 1（骨架与 `LuviaCore` 核心引擎）**。`LuviaKit` 中的 `LuviaCore` 已实现源规则契约、Rule DSL v1 解码/校验/引擎/加载器、剧集标题解析与分期归类、本地观看进度与已看记录，以及对应离线单元测试与 `apps/luvia-rules` 夹具测试。设计系统、浏览页、详情页、播放页与缓存代理将在后续阶段逐层补齐。

## 目录结构

| 路径 | 职责 |
| --- | --- |
| `project.yml` | XcodeGen 工程定义（唯一工程源，不提交或手改 `.xcodeproj`） |
| `LuviaKit/` | 本地 Swift Package（Swift 6.0，iOS 18+ / macOS 15+），当前含 `LuviaCore` 与 `LuviaCoreTests` |
| `Luvia/` | iOS App Target 壳层（`app.luvia.ios`），Phase 2 起接入 `LuviaDesign` 与各业务页面 |
| `AGENTS.md` | 本应用的 Swift/SwiftUI 专属约束（继承仓库根目录 `AGENTS.md`） |

## 环境与验证

本应用需要 Xcode（iOS 18+ SDK）、Swift 6 工具链与 XcodeGen。仓库开发机若为 Linux/Windows，统一通过 GitHub Actions 工作流 `.github/workflows/ios.yml`（托管 `macos-26` runner）完成编译、测试与打包。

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
- **Entitlements 约束**：不声明 iCloud/CloudKit、Push Notifications、Associated Domains、App Groups 或自定义 `keychain-access-groups`。保留 `UIBackgroundModes: audio`（后台音频与画中画）及 `UIFileSharingEnabled`（在「文件」App 管理 `Documents/rules/`）。
- **规则优先级**：`LUVIA_RULES_DIR` 环境变量 → `Application Support/Luvia/rules/` 或 `Documents/rules/`（存在有效规则目录时）→ App Bundle 内置 `luvia-rules/`（若打包附带）。
- **未签名 `.ipa`**：在 GitHub Actions 手动触发 `.github/workflows/ios.yml`（或推送 `ios-v*` tag）时以 `CODE_SIGNING_ALLOWED=NO` 归档产出 `Luvia-unsigned.ipa` artifact。
- **已知限制**：免费账号签名有效期为 7 天，单台设备同时最多安装 3 个自签应用；当前未在 Linux 环境本地编译或运行 iOS 模拟器，首次编译与测试结果以 GitHub Actions `macos-26` 为准。

## 导航与字体约定

- **iPhone 导航**：底部 4 个主 Tab（发现、资源库、追剧、搜索），设置页通过顶部齿轮入口打开。
- **iPad 导航**：使用 `TabView(.sidebarAdaptable)` 适配顶部悬浮标签栏与侧栏。
- **共享字体**：Red Hat Display / Red Hat Text 母版统一存放于根目录 [assets/fonts/](../../assets/fonts/README.md)，Phase 2 接入 `LuviaDesign` 时直接引用该母版，不重复维护独立副本。
