# 0022 自动更新走 MyGo 的签名更新链路

状态：已采纳
日期：2026-12-01

## 背景

应用分发出去之后，用户手里那一版怎么拿到新版本，之前没有答案：`release.yml` 按 `v*` 标签出四个平台的 zip，谁想要新的就重新下载、解压、覆盖。对一个装完即用的播放器来说，这条路每发一次版就要用户手动走一遍。

可选的实现方式有三类：自己写检查与下载（读 GitHub API、比版本、下载、替换自己在磁盘上的文件）；给应用套一层安装器或包管理器；用 MyGo 自带的签名更新链路。项目已锁定的 mygo v0.10.0 里有完整的后者：`mygo keygen` 出密钥对，`mygo build` 用私钥给每个平台签出存档与 `update-<target>.json` 清单，应用侧 `mygo.Updater` 验签、下载、替换自己。

约束有三条。一是 `apps/desktop/AGENTS.md` 禁止 WebView 与前端构建链，界面只用 Go 与 `mygo/ui`；`plugins/updater` 的窗口是网页，`plugins/updater/native` 是 Go 原生绘制。二是发布仓库 `orbcast/luvia` 是公开的，清单必须靠签名而不是靠来源可信。三是应用要在用户能把文件写进去的位置安装（macOS 的 `/Applications` 或 `~/Applications`，Windows 的 `%LOCALAPPDATA%\Programs`，Linux 的用户目录），包管理器装到 `/opt` 的那些由包管理器负责。

## 决定

用 MyGo 的签名更新链路，应用侧只用 `plugins/updater/native`。

- 只认签名：应用里编译进 `updates.publicKey`，清单与存档必须是私钥签名的，来源是 GitHub 还是自建服务器都不影响信任判断。私钥只存在于 `MYGO_UPDATER_PRIVATE_KEY`（发布 secrets 与密码管理器），不进仓库。
- 更新源走 GitHub release，`updates.github` 指 `orbcast/luvia`，`tagPrefix` 保持默认的 `v`，与应用现有的 `v*` 标签约定一致。仓库里只发这一个应用，不需要独立前缀来把它和别的 release 区分开。
- 原生窗口而不是网页窗口：同一个窗口、同样的语言与发布说明，但不引入 WebView 依赖，符合应用的 UI 技术栈约束，也让 Linux 不必装 WebKitGTK、Windows 10 不必装 WebView2。
- 检查保持在后台每日一次（插件默认），启动约 10 秒后进行，这样上次运行之后发的新版在下次打开时就能看到。用户可以「稍后提醒」「跳过此版本」；设置页给一个自动检查开关，应用菜单给一个「检查更新…」入口，对应 Sparkle 的用户心智。
- 发布说明以 `.github/release-notes/vX.Y.Z.md` 双语文件为唯一事实源（GitHub Release 正文直接使用它），根目录 `CHANGELOG.md` 对应 `## <version>` 小节由 `scripts/release/notes.py --sync-changelog` 从中文段同步生成以兼容 `mygo build`；`update-*.json` 更新清单仅在门禁与全部平台构建成功后才由 `publish-metadata` 上传，避免缺包半成品生效。
- 关闭增量包（`updates.deltas: 0`）：发布页每个平台固定保留 `update-<target>.json` 与全量 `.tar.gz`，避免随历史版本叠加多个 `.delta` 文件；单包约 9–10 MB，全量更新可接受。后续如确需省流量可调回 `1` 或 `3`。

## 后果

`release.yml` 的产物形态要变：以前是把 `build/<平台>/` 整个 zip 起来给人下载，现在以 `mygo build` 用私钥签出的 `luvia-<version>-<platform>.tar.gz` 加 `update-<platform>.json` 为准，构建步骤必须拿到 `MYGO_UPDATER_PRIVATE_KEY`。没有私钥时 `mygo build` 照常出应用但跳过更新文件，Linux 的存档除外——这意味着发布流程漏配私钥时不会报错，只会静默地发一个没人能更新到的版本，所以发布检查里要显式确认清单已经产出。

私钥丢失等于所有已安装的应用再也收不到更新，只能让用户手动换新版；私钥泄露等于任何人都能往用户机器上推代码。这两条是这套方案最重的代价，只能用保管和轮换来换，没有撤销机制。

开发版不受影响：`make dev` 启动的构建 `Enabled()` 为 false，不后台检查，用户主动点检查会说明原因。包管理器安装的版本同样如此。

未签名、未公证的 macOS 包照旧每次首次打开都要用户右键；更新链路靠的是自己的 ed25519 签名，不解决 Gatekeeper，两件事分开推进。

重新评估的触发条件：需要按渠道分发（稳定版与测试版并存）时改走 `mygo.Updater.SetSource` 加自建更新服务；需要私有仓库或私有下载时同样；如果上游把仓库改成需要登录才能下 release，`updates.github` 这条路就不够用了。
