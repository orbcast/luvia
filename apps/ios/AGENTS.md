# iOS Agent 编码指南

本文件仅适用于 `apps/ios/`，与根目录 [AGENTS.md](../../AGENTS.md) 一起读取。这里的 Swift / SwiftUI 规则不适用于 `apps/desktop/` 或其他端。

## 技术栈与原生约束

- 使用 **Swift 6**（启用严格并发检查）、**SwiftUI**、**AVFoundation** 与本地 Swift Package **`LuviaKit`**。最低系统版本 **iOS 18.0**，首期同步适配 iPhone 与 iPad。
- **禁止**引入 Go / `gomobile` 混编、WebView、前端构建链（Node/Vite/JS/TS/CSS/HTML）或无关跨端框架。
- **工程定义唯一源**：以 `project.yml`（XcodeGen）为唯一工程定义，不提交也不手改 `.xcodeproj` / `.pbxproj`。
- **免费 Apple ID 自签边界**：默认 Bundle ID 为 `app.luvia.ios`。不声明 iCloud/CloudKit、Push、Associated Domains、App Groups 或自定义 `keychain-access-groups`。Keychain 只用默认访问组（`kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly`）。保留 `UIBackgroundModes: audio` 与 `UIFileSharingEnabled`。

## 目录归属与依赖方向

- `LuviaKit/Sources/LuviaCore/`：纯业务逻辑与契约（`Source` 协议与错误分类、Rule DSL v1 解码/校验/解释器/加载器、`episodes` 解析与分期、`library` 与 `watchlog` JSON v1 兼容存储、后续弹幕匹配）。**不导入 UIKit / SwiftUI / AVFoundation**，可在 macOS 上直接 `swift test`。
- 后续阶段模块边界：`LuviaMedia`（图片缓存与 OKLCH 取色）、`LuviaCacheProxy`（`NWListener` 回环代理）、`LuviaPlayer`（`AVPlayer` 与弹幕时钟）、`LuviaDesign`（`DESIGN.md` Token、字体与基础几何）。`LuviaCore` 不反向依赖上层模块。
- `Luvia/`：SwiftUI App Target，只负责生命周期、依赖组装、导航与界面呈现；业务状态与网络/存储副作用封装在 `@Observable` 状态模型或 `actor` 中，不在 `body` 计算期间触发 I/O 或外部副作用。
- 上游名称、密钥、端点只存 `apps/luvia-rules/` 或 Keychain / 环境变量，不写进 `apps/ios/` 源码。Rule DSL 契约以 [docs/rule-dsl.md](../../docs/rule-dsl.md) 与桌面端 `source/` 实现为准。

## 并发与生命周期

- 严格遵守 Swift 6 Sendable 隔离：共享可变状态优先用 `actor` 或不可变值类型；仅在纯内部由锁保护的窄类型上使用 `@unchecked Sendable` 并注明保护对象。
- 界面状态使用 `@MainActor` 与 `@Observable`；异步任务配合结构化并发与取消令牌丢弃过期结果。
- JSON 存储（`library.json`、`watchlog.json`、`sessions.json`）保持原子写入（临时文件 + 替换）与桌面端 v1 schema 字段兼容。

## 界面、多语言与图标

- iPhone 采用底部 4 个主 Tab（发现、资源库、追剧、搜索）+ 顶部齿轮入口打开设置；iPad 采用 `TabView(.sidebarAdaptable)`，按可用宽度与 `horizontalSizeClass` 同步适配。
- 配色、圆角、动效与排版以根目录 [DESIGN.md](../../DESIGN.md) 为准；Phase 2 起集中定义在 `LuviaDesign`，不在页面里散写十六进制色值。字体引用 [assets/fonts/](../../assets/fonts/README.md)，界面图标从 `assets/ui-icons/tabler/` 通过脚本生成，不手改生成物。
- 用户可见文案从 Phase 2 起统一走 `Localizable.xcstrings`（`en` 源语言，默认回落 `zh-Hans`），品牌名 `Luvia` 不翻译。

## 测试与验证

- 核心逻辑改动优先遵循“先写失败测试 → 最小实现 → 重构”。`LuviaCoreTests` 直接读取 `apps/luvia-rules/*/fixtures/` 做离线契约验收，不访问真实上游。
- 本机无 Swift / Xcode 工具链时，编辑后须执行根目录 `make rules` 检查规则一致性，并如实说明未在本地编译或跑 `swift test`；实际 Swift 6 编译、单测覆盖率、双端模拟器构建与未签名 `.ipa` 打包统一在 GitHub Actions `.github/workflows/ios.yml`（`macos-26`）验证。
- 覆盖率目标：新增或显著修改的业务模块 ≥ 80%，Rule DSL 与 `episodes` 核心逻辑 ≥ 90%。
