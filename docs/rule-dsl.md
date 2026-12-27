# 源规则格式（Rule DSL）

本文件是 `apps/luvia-rules/` 与 `apps/desktop` 解析层之间的正式契约：规则用 JSON 描述一个上游站点的 HTTP 交互，desktop 的解释引擎按固定步骤词表执行，把它们映射成播放器需要的六个操作。规则是纯数据，不含脚本、不依赖宿主语言；引擎只实现词表内的行为，不为单个上游开后门。

## 分层

| 位置 | 职责 |
| --- | --- |
| `apps/luvia-rules/<source-id>/` | 一个上游一个目录：`rule.json`、`fixtures/`、`README.md`。目录名即源 ID |
| `apps/desktop/internal/source` | 契约：`Source` 接口、`Ref`、领域类型、错误分类，不依赖 HTTP / JSON |
| `apps/desktop/internal/source/rule` | 规则解码、默认值、结构校验 |
| `apps/desktop/internal/source/engine` | 解释器：请求、签名、翻页、字段映射、线路兑换 |
| `apps/desktop/internal/source/loader` | 扫描规则目录、隔离坏规则、收集诊断、热重载 |

依赖方向单向下行，`luvia-rules` 不引用 desktop 的任何 Go 类型，因此可以随时拆成独立仓库。

## 六个操作与能力声明

| 操作 | 方法 | 块的键 |
| --- | --- | --- |
| 首页推荐 | `Home(ctx)` | `home` |
| 列表与搜索 | `List(ctx, ListQuery{Keyword, Kind, Page})` | `list` |
| 当日更新 | `Updates(ctx, Day{Weekday, Kind})` | `updates` |
| 详情 | `Detail(ctx, Ref)` | `detail` |
| 选集 | `Episodes(ctx, Ref)` | `episodes` |
| 解析播放地址 | `Resolve(ctx, Episode, lineID)` | `resolve` |
| 评论与弹幕 | `Comments(ctx, Episode, limit)` | `comments` |
| 分段弹幕清单 | `Manifest(ctx, Episode)` | `manifest`、`segments` |

块存在即代表支持，缺少该块时调用返回 `unsupported` 分类的错误。没有隐式的兜底逻辑，例如 `list` 不会自动复用 `home` 的规则。

同一个上游的多个播放源、多条线路属于运行时数据（响应里的线路数组），不拆成多条规则；一个上游只对应一个目录。

## 文件布局

```
apps/luvia-rules/
  <source-id>/
    rule.json      # 规则本体，id 必须与目录名一致
    fixtures/      # 各操作的响应样例，供离线验证
    README.md      # 来源、授权、覆盖范围、已知限制
```

规则目录在运行时的解析顺序：环境变量 `LUVIA_RULES_DIR` → 用户数据目录下的 `rules/`（存在规则时）→ 应用包内 `Resources/luvia-rules/`（`mygo.json` 的 `resources` 在打包时从 `apps/luvia-rules` 复制）。desktop 源码不出现任何上游名称；开发态用环境变量指向 `apps/luvia-rules`。

## rule.json 结构

```json
{
  "schemaVersion": 1,
  "id": "example",
  "name": "示例源",
  "default": true,
  "baseURL": "https://example.test",
  "fallbackBaseURLs": ["https://backup.example.test"],
  "http": {"timeoutMs": 30000, "retries": 2, "concurrency": 4, "maxPages": 20, "minIntervalMs": 0,
           "retryWhen": [{"status": 503, "contains": "project_auth_unavailable"},
                          {"status": 200, "empty": true}],
           "headers": [{"name": "Accept", "value": "application/json"}]},
  "sign": {"secret": "...", "message": "{method}\n{path}\n{timestamp}\n{nonce}",
           "encoding": "hex", "timestampUnit": "ms", "nonceBytes": 16,
           "sortQuery": false, "clockHeader": "",
           "headers": [{"name": "x-signature", "value": "{signature}"}]},
  "session": {"request": {"method": "POST", "path": "/v1/users/anonymous",
                        "body": {"anonymous_id": {"fn": "anonId"}}},
              "cookie": "ai_movie_session", "ttl": "expires_at"},
  "home": {"steps": [], "output": {}},
  "list": {"kindValues": {"movie": "1"}, "searchIntent": "search", "steps": [], "output": {}},
  "updates": {"kindValues": {"series": "series"}, "days": "weekday", "steps": [], "output": {}},
  "detail": {"steps": [], "output": {}},
  "episodes": {"steps": [], "output": {}},
  "resolve": {"steps": [], "lines": {}}
}
```

顶层键只有这些（`session` 见下文「上游会话」一节）；`schemaVersion` 必填且当前为 `1`，未知键导致整条规则被拒绝（严格解码）。`id` 必须等于目录名。`baseURL` 必须是 http/https、带主机、无 query 与 fragment。

`http`、`sign`、`fallbackBaseURLs` 与 `session` 可选。`fallbackBaseURLs` 声明备用根地址，主地址遇网络错误、超时或 5xx 耗尽重试后按序切换。`http` 缺省值：超时 30 秒、重试 2 次、并发上限 4、翻页上限 20；`minIntervalMs` 可选，限制同一源两次请求的最小间隔以防风控。`timeoutMs` 是单次尝试的上限；重试在传输错误、429 限流与 5xx 时按退避 200 ms × 2ⁿ 进行。

`retryWhen` 让规则自己点名哪些“看起来成功”或“上游自称临时不可用”的响应值得重试，花的是同一份重试预算、走同一套退避：`status` 是该响应的 HTTP 状态（省略表示任何状态），`contains` 按原文子串匹配响应体，`empty` 要求响应体除空白外为空。每项至少要写 `contains` 或 `empty`，否则会重试每一个响应、连好的也重试，加载规则时直接报错。常见用法是 `{"status": 503, "contains": "project_auth_unavailable"}`——上游鉴权服务短暂不可用时它既回 503 带这个标记，也可能回一个空页；`{"status": 200, "empty": true}` 同时兜住后者。重试耗尽后按其状态归类：5xx 与 `retryWhen` 命中都算 `network`。

`sign` 存在时，除显式写 `"sign": false` 的步骤外，所有请求都带签名头：`{method}`、`{path}`（含 query）、`{timestamp}`、`{nonce}` 四个变量供 `message` 模板使用，`{signature}` 供头模板使用。`encoding` 支持 `"hex"`（默认）或 `"base64"`；`sortQuery` 为 `true` 时对 query 按键字典序重排后再参与签名；`clockHeader` 可指定响应头名（如 `servertimestamp`）以校准本地与服务端时钟偏移（TTL 5 分钟）。`timestampUnit` 取 `ms` 或 `s`；`nonceBytes` 是随机字节数，十六进制编码后使用。`sign.secret` 支持 `${env:NAME}`，取值在发请求前从环境变量替换；变量缺失时不发送请求，直接按 `unauthorized` 失败（Detail 里带缺失的变量名），不拿占位符去签名。

`request` 还可声明可选的 `decrypt`（`{"mode": "aes-128-ecb" | "aes-128-cbc", "key": "...", "iv": "..."}`），用于在 `response` 解码前对 Base64 密文响应体执行 AES 解密并去除 PKCS7 填充（明文 `{` / `[` 开头时自动透传），`key` 与 `iv` 同样支持 `${env:NAME}`。

## 上游会话（`session`）

有的上游除了签名还要一份身份：不是人类账号，而是它自己发给每个访客的匿名会话，没有这份 cookie 时部分接口回 401。`session` 块描述怎么去领：

```json
"session": {
  "request": {"method": "POST", "path": "/v1/users/anonymous",
              "body": {"anonymous_id": {"fn": "anonId"}}},
  "cookie": "ai_movie_session",
  "ttl": "expires_at"
}
```

- `request` 与步骤、线路兑换用同一套字段，照常受 `sign` 与 `http.headers` 影响。
- `cookie` 必填，是要保留下来的 cookie 名。上游先发过期 set-cookie 再发新的时（一次清掉几条 Path/Domain 变体），只有最后一个非空值算数。
- `ttl` 可选，是这个响应里表示过期时刻的字段名。取值是 RFC 3339 时间戳，支持点号分隔的嵌套路径（`session.expires_at`）；省略或不填时按 cookie 的 `Max-Age`/`Expires` 推算，都没有就当作“本次运行内有效”，不写盘。
- 领到的会话存在用户数据目录的 `sessions.json`（权限 0600），按源 ID 分键，下次启动直接复用，过期前不重复申领。只有真正拿到 cookie 才会写盘，申领失败不留空条目。

带会话的请求不需要在规则里写任何东西：声明了 `session` 后，所有发往 `baseURL` 的请求自动带这份 cookie；某个请求不该带时写 `"cookie": false`，线路兑换同样受这个开关控制。发往 `baseURL` 以外主机（例如弹幕文件服务器）的请求不带会话。上游回 401 且规则声明了 `session` 时，引擎丢掉缓存、重新申领一次、把这次请求重试一遍，仍失败才按 `unauthorized` 报错；没带 cookie 的请求不回环，避免把限流打成死循环。

`{fn: "anonId"}` 是新增的零参函数：首次求值生成 `web_<uuid4>`，同一个引擎实例内保持不变，并发调用拿到同一个值，所以重领会话时上游看到的还是同一个 `anonymous_id`。决定与代价见 [ADR 0020](adr/0020-upstream-session-for-playback.md)。

`request` 对象（步骤里的与线路兑换里的都算）可以声明 `response`，说明这次响应的形态：缺省与 `"json"` 都按 JSON 解析 body；`"routerData"` 用于服务端渲染的页面——页面把同一份数据塞在脚本的 `_ROUTER_DATA = {...}` 赋值里下发，引擎按这个字面量定位，要求其后（允许空白）确实是 `=` 再跟 `{`，否则跳过——页面别处提到这个名字、或者只是读一下全局，都不能被当成载荷；从那个 `{` 起逐字节配平（跳过字符串字面量与转义，标题里的花括号不会提前结束对象），配平出的对象还要通过 JSON 校验才采用，否则继续找下一次出现。这样同一个源既能读 JSON 接口，也能读分类页，六个操作不必因为响应形态不同拆成两个源；决定与代价见 [ADR 0014](adr/0014-html-pages-as-rule-sources.md)。取值有 `""`、`"json"`、`"routerData"`、`"raw"`、`"extract"` 五种，写错时加载规则即报 `unsupported response`。

`"raw"` 表示 body 原样当文本交给后续步骤与选择器，引擎不尝试解析：源把播放配置塞在普通脚本变量里、又不是 `_ROUTER_DATA` 这种可定位的赋值时，用 `raw` 拿到整页，再用 `regex` 函数从文本里捕获需要的片段。

`"extract"` 直接用一条正则从响应里取出载荷，再按 JSON 解析取出的片段；它必须与 `extract` 字段成对出现：

```json
{"op": "request", "as": "res", "path": "/detail/{id}",
 "response": "extract", "extract": "player_aaaa\\s*=\\s*(\\{.*\\})"}
```

`extract` 是 Go 正则，必须至少含一个捕获组，引擎取第 1 组；找不到匹配或取出的片段不是 JSON，按 `invalid_response` 失败。只在 `response` 为 `extract` 时允许写 `extract`，写在别的响应形态上加载规则即报错。

## 步骤（steps）

每个块有一个 `steps` 数组，按顺序执行，`as` 把该步的响应文档绑定成命名变量；`request` 与 `paginate` 两种操作。

`request`：

```json
{"op": "request", "as": "res", "method": "GET", "path": "/v1/catalog/{id}",
 "query": [{"key": "limit", "value": "24"},
           {"key": "intent", "value": "search", "omitWhen": {"template": "{keyword}"}}],
 "headers": [{"name": "x-locale", "value": "{kind}"}],
 "body": {"ticket": {"template": "{ticket}"}},
 "sign": false}
```

`path` 必填且以 `/` 开头；`method` 缺省 GET；body 按键排序后输出 JSON 并自动带 `Content-Type: application/json`。

query 的 `value` 是模板，常量也要写成普通文本（`"24"`、`"latest_catalog"`），只有模板里解析不出的洞或空值才会丢掉这个参数，所以上游把空关键字当作“不过滤”时，那个参数照样会发出去。需要“这次不发”的参数用 `omitWhen` 声明：它求值为真时跳过该参数；同名参数写两条、用相反的 `omitWhen`，就能在同一次调用里二选一。

`paginate`：在同一步内翻页，并把每页 `items` 合并成一个数组变量。

```json
{"op": "paginate", "as": "pages", "mode": "offset", "size": 200, "maxPages": 20,
 "path": "/v1/catalog/{id}/episodes",
 "query": [{"key": "limit", "value": "{size}"}, {"key": "offset", "value": "{offset}"}],
 "items": "episodes[*]", "hasMore": "episode_pagination.has_more"}
```

`mode` 为 `page` 或 `offset`。两种模式下都会提供 `{page}` 与 `{offset}`：`page` 模式 `page = start + i`、`offset = i × size`；`offset` 模式反之。`items` 必填，选择器以「单页响应」为根；`hasMore` 可选，解析为 false 即停止；`items` 为空或达到 `maxPages` 也停止。

步骤还可以带 `when`：它是一个值（选择器、函数、模板或字面量），求值为真才执行这一步，缺省则总执行。它是“一次调用里二选一”的手段——有搜索词走搜索接口、没有搜索词走分类页。求值为假、或求值本身失败时，这一步不绑定任何变量，后续步骤与输出看到的是变量缺失而不是空值：模板里的洞解析不出会让整个模板失败，`from` 则继续试下一个候选。

变量作用域：块内所有已绑定的 `as` 名字可被后续步骤与输出引用；`paginate` 绑定的是合并后的数组。同一块内不允许重复绑定同一个名字，例外是带 `when` 的步骤：它是二选一里的一个分支，可以和另一个分支共用一个 `as`，因为同一次调用里只会有一个真的执行。

## 当日更新（updates）

`updates` 把某一天的更新单映射成卡片，播放器据它画首页的周表；缺这个块时周表只用本地追剧记录。

```json
"updates": {
  "kindValues": {"series": "series", "anime": "anime"},
  "days": "weekday",
  "steps": [{"op": "request", "as": "res", "path": "/v1/watch-calendar",
             "query": [{"key": "weekday", "value": "{weekday}"},
                       {"key": "kind", "value": "all"}]}],
  "output": {"from": "res.days[*]", "cards": {"from": "res.days[by:weekday].groups.series.preview[*]",
    "fields": {"id": "id", "title": "title", "note": "latest_episode_label",
               "posterUrl": "poster_url", "kind": {"fn": "kind", "args": ["content_kind"]}}}}
}
```

- 内建变量 `weekday`（周一为 1，周一至周日 1–7）与 `kind`（经 `kindValues` 映射，未列出的分类不发送）。
- 卡片字段是列表卡片的全部字段再加 `note`，用来说明当天为什么在这里（如“更新至第 26 集”），由上游文案直出，不做翻译。
- `days` 指定这一次调用取哪一天：上游一次只答一天时，请求参数已经限定了日期，`days` 可以写成任意可解析的选择器（例如 `"weekday"`）而不影响结果；上游一次返回整周时，用 `days` 比较每一天的字段，也可以用 `[by:字段]` 在映射里按字段挑出那一天。
- 卡片选择器的 `from` 允许在中间出现 `[*]`：它逐级展开并合并成一层列表，`res.days[*].groups.series.preview[*]` 即“所有天的所有预览”。`[字段名]` 取调用方给的位置（例如 `res.days[weekday]`），`[by:字段]` 按字段值匹配数组中的一项（例如 `res.days[by:weekday]`）；两者都只能读播放器传进来的内建变量。
- 首页周表的每天一次请求，播放器会缓存当天结果；某一天失败只影响那一天。

## 选择器、模板与函数

选择器是受限的点路径：`a.b`、`res.cards[0].title`、`res.cards[*]`。`[n]` 取下标，`[*]` 展开成数组，根名是变量名（内建变量见下）。`[*]` 在最后一段时就是该数组本身；出现在中间时逐级展开并合并成一层，`res.days[*].groups.preview[*]` 是所有天合并后的预览列表。`[字段名]` 取调用方传入的位置（如 `res.days[weekday]`），`[by:字段]` 按字段值匹配数组中的一项（如 `res.days[by:weekday]`），两者都只读播放器传入的内建变量，其他情况加载规则时报错。字段名里带括号、斜杠这类不能写成标识符的字符时用引号包起来：`res.loaderData["player_(series_id)/(vid)/page"].episodeSocialInfo` 取的是键为 `player_(series_id)/(vid)/page` 的那一项。

模板是带花括号的插值串：`/v1/playback/resolve/{payload}`、`{method}\n{path}`。任一洞解析失败，整个模板失败。

值有四种形态：

| 形态 | 写法 | 用途 |
| --- | --- | --- |
| 选择器 | `"cards"` 或 `"res.cards[*]"` | 取字段 |
| 函数 | `{"fn": "coalesce", "args": ["label", "display_label", "id"]}` | 变换与兜底 |
| 模板 | `{"template": "{id}"}` | 拼接字符串 |
| 字面量 | `{"literal": "movie"}` | 与同名字段区分 |

注意裸字符串一律按选择器解析，因此需要插值时必须写 `{"template": "..."}`，不能写成 `"{page}"`。

可用函数（闭集）：

| 函数 | 参数 | 行为 |
| --- | --- | --- |
| `anonId` | 0 | 稳定的 `web_<uuid4>`，供 `session.request` 申领匿名会话；同一引擎实例内不变 |
| `coalesce` | ≥1 | 返回第一个可解析且非空的值 |
| `trimPrefix` / `trimSuffix` | 2 | 去前缀 / 后缀 |
| `trim` | 1 | 去空白 |
| `lower` / `upper` | 1 | 大小写 |
| `int` | 1 | 转整数，失败则不解析 |
| `kind` | 1 | 折叠成 `movie` / `series` / `anime` / `variety`，无法识别归 `series` |
| `urlKind` | 1 | 推断为 `mp4` 或 `hls`（含 `m3u8` 或 `.m3u8` 结尾视为 hls） |
| `list` | 1 | 包成数组 |
| `first` / `last` | 1 | 取数组首尾 |
| `empty` | 1 | 值缺失、空数组、空字符串为真，其余为假 |
| `not` | 1 | 布尔取反，参数取不到时不解析 |
| `regex` | 2–3 | 用第 2 个参数（正则文本）匹配第 1 个参数，返回第 3 个参数指定的捕获组（缺省 1）；不匹配、组号越界、该组未参与匹配都不解析 |
| `replace` | 3 | 把第 1 个参数里所有第 2 个参数替换成第 3 个参数 |
| `substr` | 2–3 | 按 `[start, end)`（缺省至末尾）截取字符串；越界时不解析 |
| `base64Decode` | 1 | 解 base64，兼容标准与 URL-safe 字母表、有无 `=` 补齐 |
| `base64Encode` | 1 | 编 base64（标准字母表） |
| `urlDecode` | 1 | 解百分号编码，`%` 后不是合法转义时不解析 |
| `urlEncode` | 1 | 百分号编码（query 风格，空格编成 `+`） |
| `aesDecrypt` | 3–4 | 对 Base64 密文执行 AES 解密（参数：`cipher, key, iv[, mode]`，`mode` 默认 `cbc`，支持 `cbc`/`ecb`，明文 `http(s)://` 透传） |

`regex`、`replace`、`base64*`、`url*` 是纯文本变换，参数取不到就不解析；它们让规则能读 `raw` 拿到的页面、解开上游放进 query 的编码参数，不需要为每个站点写一个专用函数。正则文本本身是常量，写成裸字符串会被当成选择器解析，因此要包成 `{"literal": "..."}`：`{"fn": "regex", "args": ["html", {"literal": "src=\"([^\"]+)\""}]}`。

`kind` 的识别词：movie / film / documentary / doc → `movie`；anime / animation / donghua / cartoon → `anime`；variety / sports / reality / show → `variety`；series / tv / drama / short_drama / shortdrama → `series`。上游的细分标签保留在 `Tags` 里。

## 输出映射

`output` 用 `from` 指向一个变量（`list` 页也用它，通常是 `"res"`），再声明各字段的取值：

```json
"output": {
  "from": "res.cards[*]",
  "fields": {"id": "id", "title": "title", "kind": {"fn": "kind", "args": ["content_kind"]},
             "year": "year", "area": "area", "tags": "genres",
             "posterUrl": "poster_url", "backdropUrl": "backdrop_url", "remarks": "remarks"}
}
```

可用的字段名（其余视为规则错误）：

| 位置 | 允许的字段 |
| --- | --- |
| 卡片 / 列表项 | `id`、`title`、`kind`、`year`、`area`、`tags`、`remarks`、`overview`、`posterUrl`、`backdropUrl` |
| 详情 | 卡片字段 + `overview`、`actors`、`directors`、`episodeCount` |
| 选集 | `id`、`number`、`title`、`payload` |
| 评论 | `at`、`text`、`author`、`color`、`mode`、`episode` |
| 首页分区 | `id`、`title`、`subtitle`（分区必须另有 `cards`） |

`cards` 描述分区内卡片的来源与字段。`page` 与 `hasMore` 仅用于列表：`{"from": "res.cards[*]", "page": "res.pagination.page", "hasMore": "res.pagination.has_more", "cards": {...}}`；列表页不允许写 `fields`。

`output.from` 可以写多个候选，用 `|` 隔开，例如 `"res.search.items[*]|res.category.items[*]"`：引擎按顺序取第一个能解析出结果的候选，全部失败才报 `"..." is missing from the response`（`invalid_response`）。它是给带 `when` 的二选一用的——两个分支绑同一个 `as`，`from` 列出各自响应里数组的位置，哪条真的跑了就读哪条。校验阶段每个候选都要单独站得住：能解析成选择器、根名在作用域里，候选之间不许出现空串，这样一个分支里的笔误不会被另一个分支盖住。同一套候选写法也适用于 `cards.from` 与 `resolve.lines.from`，它们各自从自己的根对象往下解析。

首页输出是分区的数组：

```json
"output": {"from": "res.sections[*]",
  "fields": {"id": "id", "title": "title", "subtitle": "subtitle"},
  "cards": {"from": "cards[*]", "fields": {"id": "id", "title": "title"}}}
```

详情与选集必须提供 `title`，并且不允许 `cards`、`page`、`hasMore`。选集缺少 `id` 的项被跳过，`payload` 是不透明字符串，用于把解析所需 token 带到 `resolve`。

映射走过的每一项除了自己的字段，还能读到两个名字：`item` 是这一项本身，`index` 是它在列表里的位置（从 1 开始）。列表项是纯字符串时（详情页只给一串 vid 就是这样）这是唯一能读的东西，`{"id": "item", "number": "index"}` 让选集拿到 id 与集号；对象项的行为不变，字段查找先于这两个名字，只有字段不存在时才落到 `item` / `index`。

首页、列表、详情缺 `id` 的卡片会被跳过。

## 评论与弹幕

`comments` 块取当前这一集的评论，`text` 必填，其余可省。`from` 的根对象里能读到 `id`（剧集所属的剧）与 `payload`（选集给的 token），所以既可以按集请求，也可以只按剧请求。

```json
"comments": {
  "steps": [{"op": "request", "as": "res", "path": "/player/{id}/{payload}", "response": "routerData"}],
  "output": {"from": "res.loaderData[\"player_(series_id)/(vid)/page\"].episodeSocialInfo.reviews.reviews[*]",
             "fields": {"text": "content", "author": "user_name"}}
}
```

`at` 是这一条出现的时间点（秒，从片头算起，可以带小数），不填就是 `0`。这两件事在播放器里表现不同：只要有任意一条带了 `at`，就按各自的时间点飘过画面；全部没带 `at` 时（上游只给剧评、没有时间轴弹幕的站点就是这样），播放器把它们均匀铺在整集时长上，并同时列出在侧栏的评论页签里。缺 `at` 不是错误，但填一个上游根本没有的时间点会让弹幕挤在一起或整集不出现，所以宁可留空。

`color` 是 `0xRRGGBB`，`episode` 填了的话只保留属于该集 token 的条目，用来在按剧请求时过滤掉别的集。

`comments` 块不是弹幕层的唯一来源。播放页会先按剧名与集数去站外弹幕源找（见 [ADR 0015](adr/0015-danmaku-from-outside-the-rule.md)），找到就用站外的，站外说没有这一集、这一集为空或连不上时才回落到本块的条目；两边都没有时，评论页签会说明是哪一边没给。因此规则不填 `comments` 也不会让弹幕层变空，填了则是站外匹配失败时的兜底。上游自己就带时间轴弹幕时，`comments` 块也是它的入口（见下一节）。

## 分段弹幕与 `list`

有的上游把一集的弹幕切成若干时间窗口，每窗口一个文件，先给一份描述文件（下称清单）再逐窗口下载。这种结构用 `comments` 一次请求表达不了，所以有两个额外的块：

```json
"manifest": {
  "steps": [{"op": "request", "as": "source",
              "path": "/v1/upstream/episodes/{payload}/source"}],
  "output": {"from": "source",
             "fields": {"source": {"fn": "coalesce",
                                 "args": ["manifestUrl", "manifest_url"]}}}
},
"segments": {
  "steps": [{"op": "request", "as": "document", "path": "{source}"}],
  "output": {"from": "document.items[*]",
             "fields": {"at": {"fn": "int", "args": ["0"]},
                        "text": "4", "color": "2"}},
  "list": {"from": "document.segments[*]", "url": "url", "count": "count", "maxSegments": 40}
}
```

- `manifest` 按集向源取清单地址，`output` 允许一个字段 `source`，必填。地址是绝对 http(s) 时直接就位；相对地址按 `baseURL` 解析。
- `segments` 的 `steps` 在**每个窗口**各跑一次，`path` 里用 `{source}` 引用清单地址；请求 `sign: false` 才对，因为地址通常不在源自己的域名下。
- `segments.output` 与 `comments.output` 同一套字段（`at`、`text`、`author`、`color`、`mode`、`episode`），`text` 必填。**窗口里的一项往往是数组而不是对象**（`[时间, 模式, 颜色, 字号, 文本]` 这种紧凑写法），选择器可以直接写数字下标：`"text": "4"` 取第五个元素，`"at": {"fn": "int", "args": ["0"]}` 取第一个。
- `segments.list` 把清单里那组窗口展开成多次请求：`from` 选择器相对本步的应答取数组，`url` 是每一项的地址（相对清单地址解析），`count` 是这一窗口的条数（引擎据此跳过空窗口或在累够上限后收手），可选的 `fromMs` 与 `toMs` 声明窗口起止毫秒数（供播放页按播放头懒加载窗口并完整保留每一段弹幕），`maxSegments` 封顶。**`from` 里的根变量就是本步的 `as`**。
- 引擎不信任 `content-encoding` 声明：body 以 gzip 或 deflate 魔数开头就先解压，否则按明文 JSON 读。上游把文件命名成 `.json.gz` 却发明文是常见做法，不能当错误对待。
- `at` 在这个块里只有按**秒**计才有意义；上游以毫秒计时刻时，用 `int` 取到毫秒数再交给按秒推进的播放器会把弹幕全推到片尾，所以这类上游需要在清单里换算（见 `apps/luvia-rules/kanju` 的说明）。

播放页的取值顺序因此是四段：分段弹幕 → `manifest` 指向的源 → 站外按标题匹配 → `comments` 块的条目。前两段是同一个上游自己的时间轴弹幕，命中就用它；后两段依次兜底。


## 线路与播放地址

`resolve` 块除 `steps` 外还有 `lines`：

```json
"resolve": {
  "steps": [{"op": "request", "as": "res", "path": "/v1/playback/resolve/{payload}"}],
  "lines": {
    "from": "res.line_options[*]",
    "fields": {"id": {"fn": "coalesce", "args": ["playback_source_id", "id"]},
               "label": {"fn": "coalesce", "args": ["label", "display_label", "provider_name"]},
               "urlKind": "url_kind", "url": "url", "ticket": "resolve_ticket",
               "default": "selected"},
    "exchange": {"ticket": "ticket",
                 "request": {"method": "POST", "path": "/v1/playback/resolve-line",
                             "query": [{"key": "view", "value": "compact"}],
                             "body": {"ticket": {"template": "{ticket}"}}},
                 "url": "line.url", "urlKind": "line.url_kind"},
    "expiresIn": "res.expires_in",
    "maxAttempts": 12,
    "preferUrlKind": "mp4"
  }
}
```

- `fields` 允许 `id`、`label`、`urlKind`、`url`、`ticket`、`default`，必须提供 `id` 与 `url`；重复 `id` 只保留首个。
- `url` 是绝对 http(s) 地址时直接返回；否则按 `ticket` 做二次兑换。`ticket` 优先取字段值，其次解析 `resolve://<ticket>` 形式。没有 `exchange` 或拿不到 ticket 时该线路不可用。
- 尝试顺序：指定线路 ID → 声明 `default` 的线路 → 声明顺序，最多 `maxAttempts` 条。`preferUrlKind` 非空时优先返回该类型的线路，若都没有则回退首个可用线路。
- `expiresIn` 以秒为单位输出到 `Playback.ExpiresIn`，由调用方决定何时重新解析；引擎不缓存直链，也不自动续期。

### 播放请求头（playbackHeaders）

引擎把 `http.headers` 里与浏览器访问媒体地址相关的头（`User-Agent`、`Referer`、`Origin`、`Accept-Language`）连同 `Playback.Headers` 一起返回，播放器探测线路、缓存代理拉取分片时都用这组头，所以带防盗链的直链不需要额外声明。API 专用头（`Accept: application/json`、各类 `x-*` 客户端版本头）不外泄给媒体地址。

`Playback.Headers` 还带会话 Cookie，但只在直链与 `baseURL` 同域时带上：CDN 分片域通常不认目录站的会话，把 Cookie 送过去只是泄露。

线路需要与规则默认头不同的值时，在 `lines.playbackHeaders` 里声明，它按线路渲染并覆盖同名默认头：

```json
"lines": {
  "from": "res.line_options[*]",
  "fields": {"id": "id", "label": "label", "url": "url"},
  "playbackHeaders": [
    {"name": "Referer", "value": "{item.referer}"},
    {"name": "User-Agent", "value": "{item.ua}"},
    {"name": "X-Line-Index", "value": "{index}"}
  ]
}
```

模板可以读该线路的字段（根变量 `item`）、它在 `from` 结果里的位置 `index`（从 1 开始）以及 `ticket`。渲染失败或取到空值时该头不发送，不会把字面模板发给上游。`User-Agent` 最终仍为空时补一个主流浏览器 UA。

播放器把这组头交给本地缓存代理，重写后的子清单、分片与 `#EXT-X-KEY` 的 `URI` 都继承同一组头；某个引用如果已经由源自己声明过头（例如源直接给出分片地址），保留源给的那份。重定向跟随会保留这组头，但 Cookie 只跟随同域跳转。

全部线路都失败时返回 `no_playable_line`，诊断里带每条线路的失败原因。

## 解析接口（parse）

有些上游从不给出可播地址，只给一个网页、一个带签名的内嵌播放器或一段密文。`lines.parse` 声明一个第三方解析接口，把这些地址换成直链：

```json
"lines": {
  "from": "res.line_options[*]",
  "fields": {"id": "id", "url": "url"},
  "parse": {
    "when": {"fn": "not", "args": [{"fn": "empty", "args": ["target"]}]},
    "steps": [{"op": "request", "as": "parsed", "path": "/jx",
               "query": [{"key": "url", "value": "{target}"}]}],
    "address": "parsed.url",
    "urlKind": "hls"
  }
}
```

- 线路地址先按 `exchange` 兑换，得到的结果绑定为 `target`，再交给 `parse.steps`。接口地址可以落在 `baseURL` 之外，写绝对地址即可，此时不参与签名。
- `address` 是取直链的选择器，根变量是步骤绑定的变量名，可以逐层取到 `parsed.data.url` 这种嵌套结构。取不到、或取到的不是绝对 http(s) 地址，该线路按失败处理，引擎继续走下一条线路。
- 省略 `when` 时引擎按地址自身判断：地址带 `.m3u8`、`.mp4`、`.m3u` 等媒体后缀就跳过解析，其余一律送出去。写了 `when` 就以条件为准，它同样能读到 `target`，但读不到 `parse.steps` 绑定的变量（条件先于步骤执行）。
- `urlKind` 声明接口返回的类型，省略时按地址推断，推断不出按 `mp4` 处理。
- 接口请求与规则里其他请求共用签名、会话、超时、重试与错误分类；接口返回 4xx/5xx 时该线路失败，诊断里带 `parse` 步骤的错误。
- 接口返回的播放器头（Referer、User-Agent）不会自动变成播放请求头：需要这类头的源仍要直链，或在 `playbackHeaders` 里显式声明。

## 内建变量

| 块 | 变量 |
| --- | --- |
| `home` | 无 |
| `list` | `page`、`keyword`、`kind`（经 `kindValues` 映射后的上游取值） |
| `detail` | `id` |
| `episodes` | `id` |
| `resolve` | `id`、`payload`、`media`、`lineId` |
| `resolve.lines.playbackHeaders` | `id`、`payload`、`media`、`lineId`，以及 `item`（该线路的字段）、`index`（线路在 `from` 结果里的位置，从 1 开始）、`ticket` |
| `resolve.lines.parse` | `id`、`payload`、`media`、`lineId`，以及 `target`（该线路兑换后的地址） |
| `comments` | `id`、`payload` |
| `manifest` | `id`、`payload` |
| `segments` | `id`、`payload`，以及 `manifest` 绑定的 `source` |
| `paginate` 步骤 | 额外 `page`、`offset`、`size` |

引用未声明的变量是规则错误，加载时即被拒绝，不会拖到运行时。

`list.kindValues` 把播放器的分类折叠成该站点的取值，例如 `{"movie": "1", "series": "2"}`；未列出的分类不发送 `kind`。

`list.searchIntent` 声明该站点匹配关键词时要求的 `intent` 之类的取值：填了它，带关键词的列表请求把同名查询参数换成这个值，不带关键词的列表请求则完全不发该参数；不填则查询原样发送。一个上游只有一个列表模式时不需要它。

`${env:NAME}` 会在请求头、密钥与常量位置替换成环境变量，缺失时保留原文。

## 执行与错误

每个源最多 4 个并发请求（可配置），请求受块级超时与 `ctx` 约束，取消优先于重试。响应超过 8 MiB 视为无效响应。

声明 `session` 的源在第一个出站请求前先申领会话（除非 `sessions.json` 里有未过期的）；申领失败按 `unauthorized` 报错，Detail 写 `session claim refused` 并附上游状态与响应片段，供规则作者排查，不作为界面文案。请求过程中遇到 401 时丢弃缓存、重领一次、重试一次，额度用完就报错。

声明 `"response": "routerData"` 的请求，若整页都找不到能配平成合法 JSON 的 `_ROUTER_DATA` 对象，按 `invalid_response` 失败，诊断写 "response carries no router data"；对象抽出来了但内容不是规则以为的结构，错误会出现在后续选择器上（`from` 的候选全空、字段取不到），不在抽取这一步拦下。`when` 为假而跳过的步骤不会产生请求，也就没有错误可报。

`"response": "extract"` 的正则没有匹配时按 `invalid_response` 失败，诊断写 `response did not match "<pattern>"`；取出的片段不是 JSON 时诊断写 "response is not JSON"。

错误带分类码、源 ID、出错的块与步骤，上游文案只进诊断字段，界面按分类码取本地化文案：

| 分类 | 含义 |
| --- | --- |
| `network` | 传输失败或 5xx |
| `timeout` | 超过单次或整体时限 |
| `canceled` | 调用方取消 |
| `unauthorized` | 401 / 403，通常是密钥或签名过期，也可能是上游拒绝发放匿名会话 |
| `missing_credential` | 规则点名的密钥在本机没有值，请求根本没有发出；补救在本地，界面提示去设置里填写密钥 |
| `not_found` | 404，或请求的线路不存在 |
| `rate_limited` | 429 |
| `invalid_response` | 状态码异常、非 JSON、响应过大 |
| `invalid_rule` | 规则本身不合法（加载阶段与运行期均可能出现） |
| `no_playable_line` | 所有线路都拿不到可播放地址 |
| `unsupported` | 该源缺少对应的块 |

引擎不做缓存、不做跨源聚合：首页合并、去重、降级与元数据缓存都在调用方。

## 新增一个源

1. 建 `apps/luvia-rules/<source-id>/`，目录名即 `id`。
2. 用浏览器开发者工具记录五个操作的请求与响应，确认签名、header、分页与线路形态。
3. 按本文档写 `rule.json`，响应样例存进 `fixtures/`。
4. 写 `README.md`：来源站点、覆盖范围、授权、已知限制（例如只覆盖免费线路）。
5. `make rules-verify` 应给出该源全部操作通过的结果；坏规则会被 loader 跳过并在诊断里说明原因，不阻塞其他源。

规则行为必须有可重复验证：`fixtures/` 要覆盖正常、空结果与缺字段等边界，不以真实网络是否在线作为唯一证据。真实网络的冒烟测试只作为手动检查。
