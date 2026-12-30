<p align="center">
  <img src="assets/icons/mark.webp" width="112" alt="Luvia">
</p>

<h1 align="center">Luvia</h1>

<p align="center">
  <strong>原生多端视频播放器</strong> · 画面是主角，选择是水滴，内容不装盒
</p>

<p align="center">
  <a href="LICENSE"><img src="https://img.shields.io/badge/License-MITNC--1.0-red.svg" alt="License: MITNC-1.0"></a>
  <img src="https://img.shields.io/badge/Go-1.27%2B-00ADD8?logo=go&logoColor=white" alt="Go 1.27+">
  <img src="https://img.shields.io/badge/Desktop-MyGo%20Native-2F7DE0" alt="MyGo Native">
  <img src="https://img.shields.io/badge/iOS-Swift%206%20%2F%20SwiftUI-F05138?logo=swift&logoColor=white" alt="Swift 6 / SwiftUI">
  <a href="https://linux.do"><img src="https://img.shields.io/badge/LINUX%20DO-Community-blue" alt="LINUX DO"></a>
</p>

<p align="center">
  <a href="#项目概览">项目概览</a> ·
  <a href="#设计理念">设计理念</a> ·
  <a href="#快速开始">快速开始</a> ·
  <a href="#目录结构">目录结构</a> ·
  <a href="#打包与发布">打包与发布</a> ·
  <a href="#许可">许可</a>
</p>

> [!CAUTION]
> 本项目是源码完全公开、非盈利的学习与交流项目——不提供任何付费功能，也不接受打赏或商业授权（协议为源码可用的 [MITNC-1.0](LICENSE)）。<br>
> 仅供学习，请支持正版资源！！！

<p align="center">
  <img src="assets/brand/readme/hero-concept.webp" width="100%" alt="Luvia 桌面端发现页概念图">
  <br>
  <sub>概念视觉图：按实际开发的桌面端「发现页」布局与 Token 还原，画面为原创无版权占位摄影</sub>
</p>

Luvia 是一个视频播放器项目，按独立应用和共享能力组织代码，允许各应用选择适合自身需求的语言与框架。共同治理原则见根目录 [AGENTS.md](AGENTS.md)，技术专属约束由各应用维护；正式架构、功能、契约与指南文档统一由 [docs/README.md](docs/README.md) 导航，供 Agent 与人类共同参考。

## 项目概览

| 目录 | 技术栈 | 当前状态与说明 |
| --- | --- | --- |
| [`apps/desktop`](apps/desktop/README.md) | Go + [MyGo](https://mygo.run) 原生 UI | 主力可运行应用：已实现发现、资源库、追剧、搜索、设置、详情与独立窗口播放七个页面，无网页、无 WebView |
| [`apps/ios`](apps/ios/README.md) | Swift 6 + SwiftUI + AVFoundation | 处于 Phase 5 离线收尾：适配 iPhone 与 iPad（iOS 18+），已完成 Phase 0–4 核心规则、缓存代理、播放器、弹幕、播放页及隐私清单/VoiceOver/播放前探测离线加固（待真机侧载、目视与实播验证） |
| [`apps/luvia-rules`](apps/luvia-rules/README.md) | 源规则与资源源 | 播放器使用的源规则与资源源，未来可能拆至独立仓库，本身不是可运行应用 |
| [`packages/`](packages/README.md) | 按需模块 | 仅在确有多个消费者时抽离共享代码，目前仅含说明 |
| [`assets/`](assets/README.md) | 共享素材母版 | 品牌图标、启播动画、README 概念图、Red Hat 字体与 Tabler UI 图标母版 |

```mermaid
flowchart LR
  Rules["apps/luvia-rules<br/>(源规则 / Rule DSL)"]
  Assets["assets/<br/>(品牌 · 字体 · Tabler 图标)"]
  Design["DESIGN.md<br/>(深浅语义 Token)"]

  Desktop["apps/desktop<br/>(Go + MyGo 原生桌面端)"]
  iOS["apps/ios<br/>(Swift 6 + SwiftUI)"]

  Rules --> Desktop
  Rules --> iOS
  Assets --> Desktop
  Assets --> iOS
  Design -.约束.-> Desktop
  Design -.约束.-> iOS
```

应用之间不互相导入内部实现，也不要求所有端共享 Go/MyGo 工具链。应用导航与新增应用约定见 [apps/README.md](apps/README.md)。

## 设计理念

<p align="center">
  <img src="assets/brand/readme/design-concept.webp" width="100%" alt="Luvia 发现页深浅双主题概念图">
  <br>
  <sub>发现页深浅双主题：深色取色自画面色相，浅色 40% 提亮留白（原创占位摄影）</sub>
</p>

<p align="center">
  <img src="assets/brand/readme/library-concept.webp" width="100%" alt="Luvia 资源库深浅双主题概念图">
  <br>
  <sub>资源库深浅双主题：六列无框 3:4 海报墙、分类胶囊与双行筛选栏（原创占位摄影）</sub>
</p>

| 原则 | 说明 |
| --- | --- |
| **画面是主角** | 页面底色取自当前画面在 OKLCH 中的色相与低彩度，控件退到需要时才出现 |
| **选择是水滴** | 选中态由一颗缓慢呼吸、带弹簧惯性的“水滴”在选项之间滑动表达，不用描边或下划线重复强调 |
| **内容不装盒** | 文字与封面直接落在底色上，靠位置、间距与字号分层，拒绝多余卡片底板与分隔线 |

完整深浅主题 Token、字体、断点、圆角与动效参数见 [DESIGN.md](DESIGN.md)。桌面端全部页面已接入，Token 位于 `apps/desktop/internal/design/`。

操作、导航与状态图标统一使用 Tabler SVG，通过可复用的 [use-iconify-skill](.agents/skills/use-iconify-skill/SKILL.md) 查询、分页、下载和离线校验。母版存放在 `assets/ui-icons/tabler/`，由 `scripts/generate-desktop-icons.py` 生成桌面嵌入资源；品牌应用图标走独立流程。

## 快速开始

> 以下环境、命令与 MyGo 开发说明默认针对当前桌面应用 `apps/desktop`；iOS 端构建与验证请见 [apps/ios/README.md](apps/ios/README.md)。

### 环境要求

- Go 1.27 或更高版本（`go version` 检查；低版本会由 `GOTOOLCHAIN=auto` 自动切换）。
- MyGo CLI 已在 `apps/desktop/go.mod` 中固定为 `go tool`，无需全局安装。
- 首次运行 `make doctor` 检查本机条件。

### 启动开发版

```bash
cp .env.example .env   # 按模板填写源规则密钥（如 KANJU_SECRET），.env 不入库
make doctor            # 检查本机环境
make dev               # 启动开发版，改 Go 代码后自动重建
```

`make dev` 会自动加载 `.env`，已 export 的同名变量优先。模板本身不含任何值，仓库规则会拦下填了值的 `.env.example`，真实密钥只留在本地 `.env`。

发布版通过 `seedpack` 将源规则访问密钥封装为随包资源 `resources/access.seed`（并兼容旧版 `kanju.seed`，理由与安全边界见 [ADR 0021](docs/adr/0021-bundled-access-key-seed.md)）；从开始菜单、Finder 或 Dock 启动的进程读不到 `.env` 和 shell 配置，因此应用也在「设置 → 访问密钥」里为规则声明的每个变量提供输入框，值存进用户数据目录的 `secrets.json`（权限 0600），启动与保存时仅按规则声明的变量白名单补进进程环境，已有的同名环境变量与用户填写值优先于内置种子。理由与代价见 [ADR 0019](docs/adr/0019-access-keys-in-the-app.md)。

### 常用命令

```bash
make dev          # 启动开发版，改 Go 代码后自动重建
make test         # 跑当前桌面应用的无窗口测试
make test-native  # MyGo 原生 UI 回归（先按 apps/desktop/README.md 启动隔离应用）
make build        # 打包当前平台到 apps/desktop/build/
make check        # 提交前检查：vet + test + 格式 + 仓库规则 + catalogs
make rules        # 只跑仓库规则检查（文档、命令、依赖方向、密钥、字面量）
make i18n         # 校验 catalogs 的占位符与复数形式（译文完整性由 make rules 拦）
make cover        # 语句覆盖率门槛，生成代码不计（CI 执行）
make race         # 竞态检测（CI 执行）
make check-gen    # 确认 catalogs 与图标生成代码同步（CI 执行）
make hooks        # 启用 pre-commit 与 commit-msg（每个克隆一次）
make icons-check  # 校验 assets/ui-icons 的 Tabler 图标（尚无图标时跳过）
make icons        # 改了图标母版后同步到应用
make doctor       # 检查环境
make skills       # 更新 .agents/skills
```

等价的直接命令在 `apps/desktop` 下执行：`go tool mygo dev`、`CGO_ENABLED=0 go test ./...`、`go tool mygo build`、`go tool mygo vet .`。

## 目录结构

<details>
<summary>展开完整目录树</summary>

```text
apps/                  独立应用，可使用不同语言和工程形式
  README.md            应用导航、新应用约定与依赖边界
  desktop/             MyGo 桌面应用（Go module，独立构建与发布）
    README.md          本端环境、命令与平台说明
    AGENTS.md          Go/MyGo 专属编码与测试约束
    main.go            入口、平台 API 与依赖组装
    internal/appshell/ 应用导航、窗口按钮与菜单
    internal/appwindow/ 主窗口关闭与重新激活
    internal/preferences/ 主题偏好读写
    tests/             独立的行为测试，通过公开接口验证实现
    locales/           多语言 catalogs（en 源语言 + zh-Hans）与生成的 Go 文案函数
    mygo.json          应用名、identifier、版本、图标、产物目录、catalogs 目录
    AppIcon.icon/      macOS 图标文档（macos.icon）：系统遮罩 + 矢量标志
    resources/icon.png 通用图标（Windows/Linux/开发版，黑色超椭圆）
    build/             打包产物（已忽略）
  ios/                 Swift 6 + SwiftUI 原生 iOS 应用（iPhone / iPad）
    README.md          本端状态、环境与验证命令
    AGENTS.md          Swift/SwiftUI 专属约束
  luvia-rules/         视频播放器的源规则与资源源，未来随时可能独立拆仓
    README.md          用途、维护边界与迁移预期
packages/              确有多个消费者的可复用模块，按语言选择工程形式
  README.md            模块归属、依赖边界与验证说明
assets/                跨端共享的正式品牌与界面素材母版，禁止临时工作产物
  README.md            素材归属、格式与生成说明
  icons/               品牌图标源文件（矢量 SVG + 无损 WebP）+ 说明
  brand/playintro/     启播动画母版
  brand/readme/        README 概念视觉素材
  fonts/               Red Hat 字体母版与 OFL 许可
  ui-icons/tabler/     界面图标 Tabler SVG 母版与来源清单
scripts/icons.sh       图标母版 → 当前桌面应用图标文件（make icons）
scripts/check-rules.py 仓库规则检查：临时产物、文档链接与索引、AGENTS 预算、文案与配色字面量
.githooks/pre-commit   提交前跑 make check（克隆后执行一次 make hooks 启用）
.github/workflows/     CI（ci.yml / ios.yml）与多平台签名发布（release.yml）
docs/                  Agent 与人类共同参考的正式专题文档
  README.md            文档归属、索引、查阅与维护约定
  adr/                 架构决策记录：为什么这样定、代价与重新评估条件
.agents/skills/        智能体技能（MyGo 维护与原生模块、通用 Iconify 脚本）
.env.example           本机环境变量模板（复制为 .env 后填源密钥，.env 不入库）
AGENTS.md              跨应用治理、解耦、设计同步、临时目录与风险分级测试
DESIGN.md              深浅主题语义 Token、配色与跨应用设计同步规范
CONTEXT.md             项目背景、已定决策与历史验证限制
LICENSE                项目许可协议（MITNC-1.0 / LicenseRef-MITNC-1.0）
Makefile               当前 MyGo 桌面应用的开发、测试、打包入口
```

</details>

以后增加其他应用时，在 `apps/` 下新建独立工程，维护本地 README 与 `AGENTS.md`；多个实际消费者共用的能力放入 `packages/<name>/`，具体规则见 [可复用模块说明](packages/README.md)。共享品牌素材统一放在 `assets/`，见 [共享素材说明](assets/README.md)。用户提供的参考图片不放入项目，Agent 任务文件和一次性脚手架使用 OS 临时目录，详见 [AGENTS.md](AGENTS.md)。

## 桌面框架与检查

主窗口提供发现、资源库、追剧、搜索、设置五个导航入口，点击、菜单和 `⌘1`～`⌘5` 同步选中状态，`⌘,` 进入设置；发现、资源库、追剧、搜索、设置、详情与播放七个页面均已实现。显示菜单可切换主题和语言并记住选择，系统菜单和窗口行为复用 MyGo。框架代码按 `internal/` 下的导航、窗口与偏好职责划分，`main.go` 只做组装，详见 [桌面说明](apps/desktop/README.md) 与 [ADR 0007](docs/adr/0007-desktop-shell.md)。

界面文案来自 `apps/desktop/locales/`（英文源语言加简体中文），品牌名 `Luvia` 除外。新增或修改文案时改 catalogs 后跑 `make i18n` 与 `go tool mygo generate`，流程见 [ADR 0005](docs/adr/0005-localized-messages.md)。`apps/desktop/tests/` 在独立目录验证导航、菜单、语言、布局、偏好和窗口重开，测试不启动原生窗口。

`make check` 是提交前唯一需要记住的入口：MyGo vet、Go vet、测试、gofmt、仓库规则（`scripts/check-rules.py` 的 16 项可判定检查）与 catalogs 校验。仓库规则不只查文档，还查文档代码块里的命令是否真实存在、apps 之间是否互相导入、有没有引入前端工程文件或 WebView 绑定、有没有私钥与本机路径、入口 `main.go` 是否超过 300 行。`.githooks/pre-commit` 调用 `make check`，`.githooks/commit-msg` 校验 `type(scope): 简述` 与 scope 白名单，首次克隆后执行一次 `make hooks` 同时启用两者。CI 覆盖 Linux 规则检查与交叉 vet、macOS `make check` / `make cover`（门槛 80%）/ `make race` / `make check-gen` 与真实打包。设计取向与检查边界见 [ADR 0006](docs/adr/0006-verification-gates.md)，决策清单见 [docs/adr/](docs/adr/README.md)。

`dev`、`main` 的推送与指向 `main` 的 PR 会触发 CI；本地日常验证以 `make check` 与 Git 钩子为准。

### 写自己的界面

1. 把可变状态放在明确的实例上（如 `appshell.Shell`），`View` 每帧只读状态、构建控件、处理本帧输入。
2. 需要持久身份（焦点、命令、滚动位置）时用 `.Key(key)`、`.Bind(&handle)`；元素本身会过期，不要存进状态或后台 goroutine。
3. 慢任务放后台 goroutine，结果通过 `mygo.Window.Update` 发布，并丢弃过期结果。
4. 长列表或表格用 `ui.List`、`ui.Table`、`ui.Grid`，不要手写大量 `Row`。

更多控件与约定见 [MyGo UI 文档](https://mygo.run/zh/docs/ui) 和 `go tool mygo skills get maintenance`。

## 应用配置与图标

<details>
<summary>展开 `apps/desktop/mygo.json` 配置说明与品牌图标规范</summary>

`apps/desktop/mygo.json`：

```json
{
  "name": "Luvia",
  "identifier": "com.example.luvia",
  "version": "0.6.0",
  "out": "build",
  "i18n": {
    "dir": "locales",
    "source": "en"
  },
  "icon": "resources/icon.png",
  "macos": {
    "icon": "AppIcon.icon"
  }
}
```

- `identifier` 决定应用数据目录与单实例身份，正式使用前改成自己的反向域名；改名会让旧数据目录失效。
- `i18n.dir` 指向 catalogs 目录，`source` 是源语言；改这两项会改变生成代码与语言回退行为。
- 源语言是 `en`，但面向中文用户：首次启动不跟随系统英文回退，而由入口显式落到 `zh-Hans` 并记住选择（`apps/desktop/internal/appshell/locale.go` 的 `DefaultLocale`、`internal/preferences/locale.go`）。菜单与设置页的语言项按各自语言书写（`English` / `简体中文`），因此读不懂当前界面也能找回中文。
- 原生界面应用不需要 `mygo.config.ts`，也不需要 Node 工具链。

品牌图标的源文件统一放在 `assets/icons/`，供以后所有端复用：

| 文件 | 说明 |
| --- | --- |
| `mark.svg` | 矢量标志（透明底）：蓝色圆球 + 镂空播放键，分辨率无关，是图标的唯一图形源 |
| `mark.webp` | 同一标志的 1024×1024 栅格版（无损 WebP，比 PNG 小约 40%） |
| `app-icon-dark.webp` | 黑色超椭圆（圆角方）底图 + 标志，默认应用图标，Windows/Linux/开发版用 |
| `app-icon-light.webp` | 白色超椭圆底图，备选配色 |
| `app-icon-dark-fullbleed.webp` | 黑色满版方图，备选配色，给需要系统遮罩的平台 |

标志在画布中约占 67%，四周留约 16% 内边距。改图标只改母版，再同步到应用：

```bash
make icons    # mark.svg -> AppIcon.icon/Assets/mark.svg；app-icon-dark.webp -> resources/icon.png
```

同步出来的文件要提交进仓库（这样没有 `dwebp` 的机器也能直接构建），但不要手改。转码用 `dwebp`（`brew install webp`），没有时回退到带 Pillow 的 `python3`。

| 用途 | 文件 | 说明 |
| --- | --- | --- |
| macOS | `AppIcon.icon/` | Icon Composer 文档：黑底 + 矢量标志，交给系统做遮罩与高光 |
| Windows、Linux、开发版 | `resources/icon.png` | 1024×1024 黑色超椭圆底图，`mygo build` 生成 Windows 执行文件图标、Linux 桌面图标 |

macOS 图标**只提供方图（满版）+ 矢量标志**，圆角遮罩、玻璃高光、投影全部由系统图标栈渲染——不要自己在图形里画圆角超椭圆或高光，否则会和系统遮罩叠成双层边。`mygo.json` 的 `macos.icon` 指向 `AppIcon.icon/`，`mygo build` 用 Xcode 的 `actool` 把它编译成 `Assets.car`（macOS 26 及以上）和 `AppIcon.icns`（更早系统的回退），需要 Xcode 26 或更高版本；没有 Xcode 的机器会跳过图标编译并回退到 PNG 渲染的 `.icns`。因为标志是 SVG，正式包的图标在任何尺寸下都不会糊。

图标不使用深浅色两套：`make dev` 的开发版走 MyGo 的另一条路径，只把 PNG 渲染成 `.icns`，拿不到 Icon Composer 文档，两套外观会变成开发版和正式包对不上。开发版用同一个 `resources/icon.png`（黑色超椭圆，这些平台没有系统遮罩，所以圆角烘在图上），靠应用名 “Luvia Dev” 区分；正式包才用系统遮罩。换图标时改 `assets/icons/` 的母版 → `make icons` → `make build`；用 Xcode 里的 Icon Composer 可以直接预览效果。

</details>

## 打包与发布

```bash
cd apps/desktop
go tool mygo build                    # 当前平台
go tool mygo build -platform darwin/arm64 -skip-dmg
```

产物在 `apps/desktop/build/<平台>/`。macOS 分发需要签名与公证（`mygo.json` 的 `macos.signingIdentity`），Windows 与 Linux 的打包细节见 [MyGo CLI 文档](https://mygo.run/zh/docs/cli)。

### 自动发布

每次发布同时产出签名更新文件（各平台的 `update-<platform>.json` 清单与存档），已装的应用靠它们自动更新；`update-*.json` 清单只在门禁与 4 个平台全部构建成功后才由 `publish-metadata` 上传，避免客户端读到缺包半成品。构建步骤需要仓库 secret `MYGO_UPDATER_PRIVATE_KEY`，缺了会直接失败而不是静默发出一个谁都更新不到的版本。理由与代价见 [ADR 0022](docs/adr/0022-signed-auto-updates.md)。

发版规范采用单版本双语发布说明（`.github/release-notes/vX.Y.Z.md`，见 [.github/release-notes/README.md](.github/release-notes/README.md)）：GitHub Release 正文直接使用该文件，`mygo build` 读取的根目录 [CHANGELOG.md](CHANGELOG.md) 对应小节由 `python3 -B scripts/release/notes.py --sync-changelog` 从其中文段同步生成。

不建 `release/*` 分支与发布 PR：在 `dev` 上定稿双语说明并同步更新日志、过 `make check` 后，直接 `--no-ff` 合入 `main`，运行 `python3 -B scripts/release/preflight.py` 预检通过后打 `v*` tag 并推送 `main` 与 tag，即触发 [release.yml](.github/workflows/release.yml)。完整流程见 `.agents/skills/luvia-release/SKILL.md`。

```bash
git tag v0.2.0 && git push origin v0.2.0
```

不用等 tag 也能拿到临时产物：本地 `make build` 会构建当前平台；CI 的 `macos / build` 与 `package / *` 只验证能打包，后者还会实际安装并卸载 deb 与 msi，都不留产物。

msi 按用户装到 `%LOCALAPPDATA%\Programs\Luvia`，不需要管理员权限，装好后照常自动更新；自动更新不改安装器的登记，「设置 → 应用」里显示的仍是当初安装的版本号。deb 装到 `/opt/luvia`，需要 GTK 4.14（Ubuntu 24.04 及以上），应用写不了这个目录，因此不会自动更新，升级要重新下载安装。打包脚本在 [apps/desktop/packaging/](apps/desktop/packaging/)。

macOS 产物未签名时首次打开会被 Gatekeeper 拦下，右键“打开”或在“系统设置 → 隐私与安全性”里放行；要免去这一步就得配好证书与公证。

## 约束

当前桌面应用只能用 Go 与 `github.com/egoist/mygo/ui` 编写界面，禁止 WebView、Web 前端及通过 `mygo.Bind` 生成 TypeScript 客户端驱动界面，详见 [桌面应用约束](apps/desktop/AGENTS.md)。其他应用遵循自身技术规范；共同目录、解耦、UI 简洁原则与风险分级验证要求见根目录 [AGENTS.md](AGENTS.md)。

## 许可

本项目自有代码、文档与配置采用 [MIT + NO CLAUDE License（MITNC-1.0）](LICENSE)（SPDX 标识：`LicenseRef-MITNC-1.0`），向除 Anthropic, PBC 及其关联方与受其控制的自动化系统外的任何个人或组织授予 MIT 风格的许可。由于限制特定主体，该协议属于 source-available（源码可用）协议，不符合 OSI 开源定义。

第三方依赖与外部素材保留各自原有协议，例如 `assets/ui-icons/tabler/` 下的 Tabler 图标由 Paweł Kuna 创作，适用 MIT（详见 [assets/ui-icons/tabler/README.md](assets/ui-icons/tabler/README.md)）；随桌面应用嵌入的 Red Hat Display 与 Red Hat Text 字体适用 [SIL OFL 1.1](apps/desktop/internal/design/fonts/OFL.txt)。

## 致谢

- 感谢 [LINUX DO](https://linux.do) 社区提供开放、友善的技术交流环境，欢迎各位佬友在社区交流与反馈。
- 感谢 [MyGo](https://mygo.run) 原生桌面框架。
- 界面设计与面板方案使用 [open-vetta](https://github.com/openvetta/open-vetta)（Vetta）打磨。
- 视频源上游与思路参考 [openhongguo](https://github.com/beilunyang/openhongguo)（红果短剧）与 [看剧（kanju1.com）](https://kanju1.com/)。
