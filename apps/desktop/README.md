# Desktop

Luvia 的 Go / MyGo 桌面应用。包含发现、资源库、追剧、搜索、设置、详情与播放七个页面。

## 界面与交互

主窗口首次以 1440 × 900 打开，最小 400 × 400。macOS 保留系统红黄绿按钮（`TitleBarHidden`）；Windows 与 Linux 隐藏系统按钮，由 `internal/titlebar` 为主窗口和播放窗口绘制同一套最小化、最大化、关闭。播放页有自己的窗口（`playerwindow.go`），长宽比跟随画面（`playershape.go`），详情页留在主窗口，见 [ADR 0025](../../docs/adr/0025-player-in-its-own-window.md)。[AppShell / 应用Tabbar](../../docs/terminology.md) 是窗口顶部居中的五个词，选中项下有水滴，内容滚动后得到玻璃底。每次启动默认发现，点击、系统菜单和 `⌘1`～`⌘5` 同步切换；`⌘,` 进入设置，`⌘F` 进入搜索并聚焦。

发现页从首页横幅最多的分区取最多五部影片轮播，每 6 秒一张，指针停在剧照上、窗口隐藏或不在最前时暂停；下面是继续观看与一周更新。继续观看只读本地库，没有记录时不显示，不填演示数据。各页的外观、断点与动效见 [DESIGN.md](../../DESIGN.md)。

系统菜单包含 Luvia、编辑、显示、窗口；标准行为交由 MyGo role 处理，显示菜单提供导航、外观、语言及全屏。外观支持跟随系统、浅色、深色；语言支持跟随系统、简体中文、English。语言与窗口位置由 MyGo 持久化，主题保存在 `mygo.App.Path(mygo.PathUserData)` 下的 `theme.json`。首次启动与偏好文件缺失、损坏时打开深色（`internal/preferences/preferences.go` 的 `defaultTheme`），选择仍由设置页与菜单写回；写入失败只影响下次启动，本次切换仍生效并记录日志。

窗口关闭后可通过 Dock 再次激活，或通过菜单导航重建窗口。应用身份仍为 `com.example.luvia`，未改变数据目录。

## 代码与资源

`main.go` 组装窗口、生命周期和平台 API，`pages.go` 组装页面，`playerwindow.go` 管理播放窗口。其余实现在 `internal/`：

| 位置 | 职责 |
| --- | --- |
| `home`、`catalog`、`following`、`search`、`settings`、`detail`、`player` | 七个页面，各自持有状态与视图 |
| `appshell`、`titlebar`、`appwindow`、`preferences` | 导航、窗口按钮与菜单；窗口关闭与重新激活；主题等偏好 |
| `design` | 颜色、尺寸、字体与动效 Token |
| `shape`、`controls`、`page`、`poster`、`picker` | 轮廓与玻璃；水滴切换、菜单与按钮；页面框架与等待、失败状态；封面墙；选集 |
| `room`、`shelf` | 页面底色与滚动状态；本地库的信号视图 |
| `library`、`watchlog`、`media` | 进度与追剧、已看记录、图片下载与缓存 |
| `episodes`、`titles` | 选集名称解析；卡片信息的措辞 |
| `source`、`danmaku`、`videocache` | 源规则、站外弹幕、视频缓存代理 |

页面只依赖注入的数据源、本地库与图片加载器，不互相导入。图片在后台下载并解码，以 `sha256(url)` 命名做内存与磁盘缓存（单张上限 12 MB、并发 4、磁盘 128 MiB、解码位图 128 MiB）。播放地址经 `videocache` 的回环代理改写后交给系统视频组件，边下边播、前向预取，画面走稳后预热下一集；传输与跳转的做法见 [ADR 0026](../../docs/adr/0026-playback-transfer-and-seeking.md)，macOS 上解码画面的回收见 [ADR 0027](../../docs/adr/0027-reclaim-decoded-frames.md)。

中英文文案位于 `locales/en.json`、`locales/zh-Hans.json`，执行 `go tool mygo generate` 更新 `locales/catalog_gen.go`。自定义菜单在语言变化后重建，标准 role 标签由框架翻译。

Tabler 图标母版及来源清单位于 [assets/ui-icons/tabler](../../assets/ui-icons/tabler/README.md)。在本目录执行 `go generate ./...` 从母版生成 `internal/icons/icons_gen.go`，`internal/icons` 负责按名称解析并缓存；只修改母版，不手改生成物。图标随应用嵌入，不依赖运行时网络，`currentColor` 跟随语义前景色。

## 应用图标与启播动画

应用图标母版在仓库根目录 `assets/icons/`，`make icons` 生成 `resources/icon.png`（Windows/Linux/开发版图标源，发版时通过 `resourcesExclude` 避免重复打入产物）并同步 macOS 的 `AppIcon.icon/Assets/mark.svg`。启播动画由 `internal/playintro` 负责：在进入播放页开始播放时，在窗口上覆盖一层深色背景并用 `ui.LivePose` 与 `ui.LiveOpacity` 播放内嵌 `mark.webp` 的缩放淡入动画，放完再回到界面；它不随应用启动播放。动画内嵌、不依赖运行时文件或网络；解码失败时直接跳过，不阻塞播放动作。

动画母版与生成脚本见 [assets/brand/playintro/README.md](../../assets/brand/playintro/README.md)，改图标或动画后运行 `make brand` 重新生成，不手改生成物。`internal/playintro` 的自检在 `go test ./...` 中解码内嵌球体，防止空资源；无窗口环境可用 `xvfb-run` 起虚拟屏后台验证启播动画，不干扰真实桌面。

## 源规则解析层

播放器不直接实现任何站点。`apps/luvia-rules/<source-id>/rule.json` 用声明式 JSON 描述上游，本应应用通过 `internal/source` 的五个操作（首页、列表、详情、选集、解析）读取，规则格式与字段见 [docs/rule-dsl.md](../../docs/rule-dsl.md)。

解析层分四个包：`internal/source` 定义契约、`Ref` 与错误分类，不依赖 HTTP；`internal/source/rule` 严格解码并校验规则；`internal/source/engine` 执行请求、签名、翻页、字段映射和线路兑换；`internal/source/loader` 扫描目录、跳过坏规则并收集诊断，支持热重载。引擎不缓存、不聚合，也不自动续期直链。

规则目录按 `LUVIA_RULES_DIR`、用户数据目录的 `rules/`、应用包内 `Resources/luvia-rules/` 的顺序解析；开发态指向仓库里的 `apps/luvia-rules`，`mygo.json` 的 `resources` 把该仓库目录原样复制进应用包，因此 `make dev` 与 `make build` 的产物都自带规则。规则来自运行时文件，不编译进二进制，因此拆仓后无需改代码。

`make rules-verify` 用规则自带的 `fixtures/` 离线跑通每个源，不访问真实上游；这条通路同时用一份 `maccms` 形状的假上游证明 DSL 不是为单一站点定制的。

## 原生 UI 测试

优先使用 MyGo 自带套件：无窗口状态与交互用 `ui.NewTester`，运行中应用的菜单、快捷键、语言、主题和截图用 `mygo-automation`。版本必须匹配本应用的 `go.mod`；在应用 module 内构建工具，不依赖全局已安装版本。先读取该版本的 `plugins/automation/cmd/mygo-automation/SKILL.md` 与 `docs/plugins/automation.md`，CLI 的 `skills` 也提供同版指南。

以下在本目录的同一终端执行。测试构建的 `automation_e2e.go` 通过临时目录隔离应用数据，`MYGO_LOCALE=en` 固定起始语言且阻止语言写回；普通构建不链接插件。二进制、socket、日志及状态都在 OS 临时目录：

```sh
run_dir=$(mktemp -d)
go build -tags e2e -o "$run_dir/Luvia" .
go build -o "$run_dir/mygo-automation" github.com/egoist/mygo/plugins/automation/cmd/mygo-automation
export LUVIA_E2E_CLI="$run_dir/mygo-automation"
export LUVIA_E2E_SOCKET="$run_dir/app.sock"
export LUVIA_E2E_DATA_DIR="$run_dir/data"
MYGO_AUTOMATION="$LUVIA_E2E_SOCKET" MYGO_LOCALE=en "$run_dir/Luvia" >"$run_dir/app.log" 2>&1 &
app_pid=$!
trap 'kill "$app_pid" 2>/dev/null || true; rm -rf "$run_dir"' EXIT
```

每轮从上述新启动的英文测试应用开始，再执行 `make -C ../.. test-native`，以验证进程启动时默认发现。它运行独立目录中的 `tests/native_test.go`，验证默认发现、五个导航按钮、菜单和快捷键切换、设置入口、中英文菜单重建，以及三种主题实际写入偏好；通过 `current=page` 断言唯一选中项和空业务内容。CLI 会话自动关闭，退出测试终端时上述 trap 清理应用和目录。该测试需要已启动的图形会话，不加入无窗口的 `make check` 或默认 CI。

交互式排查可先执行 `"$LUVIA_E2E_CLI" open --socket "$LUVIA_E2E_SOCKET" --session luvia-debug`，再使用同一 session 的 `snapshot -i`、`press key=2 --settle`、`menu View Appearance Dark --settle`；只有渲染无法从语义树判断时使用 `screenshot` 写入临时目录。结束后执行同一 session 的 `close`。窗口关闭、Dock 与系统弹窗等套件不覆盖的行为才使用外部 GUI 工具；菜单命令验证回调，不能证明菜单展开的外观。

## 开发与验证

从仓库根目录运行 `make dev` 启动：它会把 `LUVIA_RULES_DIR` 指向仓库内的 `apps/luvia-rules` 并打印实际目录，因此开发版开箱即可读到 kanju 源；用 `LUVIA_RULES_DIR=... make dev` 可以换成别的规则目录。`make check` 执行静态检查、无窗口行为测试、图标生成器及覆盖率脚本测试及仓库规则，`make cover` 检查手写 Go 覆盖率，`make race` 检查竞态，`make icons-check` 校验图标来源与 SVG。`make check-gen` 在干净检出上确认 catalogs 和图标生成物同步；提交前执行 `make hooks` 安装钩子。

`make build` 打包当前平台并把 `apps/luvia-rules` 内置为应用包资源，产物在 `build/`；打包后的应用不依赖环境变量即可读到源规则，用户数据目录的 `rules/` 或 `LUVIA_RULES_DIR` 仍可覆盖。规则里以 `${env:NAME}` 求值的密钥由「设置 → 访问密钥」提供，存进用户数据目录的 `secrets.json`，启动时补进进程环境（已有的同名变量优先），因此从开始菜单或 Finder 双击启动也能用，见 [ADR 0019](../../docs/adr/0019-access-keys-in-the-app.md)。无窗口测试不证明 GPU 材质、系统菜单或其他平台渲染正确，涉及这些边界的变化需做对应原生验证。技术规则见 [AGENTS.md](AGENTS.md)，设计取舍见 [ADR 0007](../../docs/adr/0007-desktop-shell.md)。
