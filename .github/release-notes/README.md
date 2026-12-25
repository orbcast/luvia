# 发布说明（Release Notes）

每个桌面端版本一个文件，命名为 `v<major>.<minor>.<patch>.md`，例如 `v0.7.5.md`；版本号以 `apps/desktop/mygo.json` 的 `version` 为准。

`release.yml` 发布 GitHub Release 时直接把对应文件作为 Release 正文；`mygo build` 读取的根目录 `CHANGELOG.md` 小节由 `scripts/release/notes.py --sync-changelog` 从该文件的中文段同步生成，避免两处手工维护导致分叉。因此这份文件**只有一个读者：用户**。

## 什么时候写

**发版当天一次成稿，不在开发过程中逐条追加。**

开发期把信息留在 commit 标题与正文里，发版前运行：

```sh
python3 -B scripts/release/collect_commits.py
```

一次取全上一已发布 tag 到 `HEAD` 的提交与涉及区域，在对话里列出覆盖对账表（每条对应到第几条说明，或判为内部改动不写），然后一次性写完双语说明。

## 结构

```md
# Luvia 0.7.5
<!-- release-status: unreleased -->

## English

### Improvements

- Switching lines now stops old downloads immediately for faster startup.

### Fixes

- Fixed missing window buttons on Windows and Linux.

## 中文

### 改进

- 切换播放线路时立即停止旧线路下载，换线与起播更快。

### 修复

- 修复 Windows 与 Linux 主窗口按钮缺失的问题。

**Full Changelog**: https://github.com/orbcast/luvia/compare/v0.7.4...v0.7.5
```

英文在上、中文在下，两段条数与小节顺序一一对应。允许的小节为 `New` / `Improvements` / `Fixes` / `Upgrade notes`，对应 `新增` / `改进` / `修复` / `升级注意`；没有破坏性变更或需要用户动手的迁移时不写 `Upgrade notes` / `升级注意`。

## 怎么写

一条只讲用户看得见的一处变化，按用户看到的区域合并同类，不写实现细节、文件名、仓库路径、PR/issue 编号或内部工程术语（重构、单测、守卫、类型检查、回归测试等）。

上限为每段最多 6 条，单条中文不超过 90 字、英文不超过 240 字符。超了就合并同类，不要写成开发流水账。

文末 `**Full Changelog**` 必须指向上一已发布 tag 到本版，作为全部改动的对比入口。

## 发布状态标记

标题下一行是一条 HTML 注释，在 Release 页面上不显示：

- `<!-- release-status: unreleased -->`：开发中或待发布，只有这个状态能打 tag 发布。
- `<!-- release-status: released YYYY-MM-DD -->`：已发布，不能再写条目或重复发布。
- 没有标记的旧文件按已发布处理。

标记由脚本维护，不要手改。

## 门禁与工具

| 命令 | 作用 |
| --- | --- |
| `python3 -B scripts/release/notes.py --status` | 查看当前版本是 `unreleased` 还是 `released` |
| `python3 -B scripts/release/notes.py --check` | 定稿门禁：状态、双语结构、条数、长度、内部术语、占位文字与对比链接 |
| `python3 -B scripts/release/notes.py --sync-changelog` | 将中文段同步写入根目录 `CHANGELOG.md`（兼容 `mygo build`） |
| `python3 -B scripts/release/notes.py --check-changelog` | 校验 `CHANGELOG.md` 对应小节与中文段一致 |
| `python3 -B scripts/release/notes.py --mark-released` | 发版完成后将状态标记为已发布（默认今天） |
| `python3 -B scripts/release/collect_commits.py` | 收集上一版到 HEAD 的提交与涉及区域，起草素材用 |
| `python3 -B scripts/release/preflight.py` | 打 tag 前预检，在合并好的 `main` 上运行 |
| `python3 -B scripts/release/version.py --start-next [patch\|minor\|major\|x.y.z]` | 开下一个版本：更新 `mygo.json` 并新建双语骨架 |
| `python3 -B scripts/release/version.py --retarget x.y.z` | 开发中途改这一版的版本号，保留已有条目与对比链接终点 |
