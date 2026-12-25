---
name: luvia-release
description: 发布 Luvia 桌面端新版本的完整流程（对齐 open-vetta 规则）：断点检查、收集素材并定稿双语发布说明、同步 CHANGELOG.md、dev 直接合并到 main、preflight 预检、打 tag 推送、监视构建并仅重试瞬时故障、验证线上更新源、标记已发布并推进下一个版本；也用于「开下一个版本」「改这一版的版本号」。只在用户明确要求发版或改版本号时使用。
argument-hint: "可选：patch | minor | major | X.Y.Z | next [spec] | retarget X.Y.Z | status"
---

# 发布 Luvia 桌面端

发版流程对齐 `openvetta/open-vetta` 的规则：**不建 `release/*` 分支、不开 release PR**，由脚本负责状态判断与门禁检查；你负责按顺序执行、在检查点停下、如实汇报。

双语发布说明规范见 `.github/release-notes/README.md`。`mygo build` 读取的根目录 `CHANGELOG.md` 对应小节由 `scripts/release/notes.py --sync-changelog` 从中文段同步生成，不要手工分叉维护。

## 什么时候用

- 「发版」「发布 vX.Y.Z」「合并到 main 打 tag」：完整流程（第 1–9 步）
- 「开下一个版本」「下个版本开 0.8.0」：只做第 9 步的 `--start-next`
- 「这一版改发 0.8.0」：只做「改这一版的版本号」
- `/luvia-release`：无人值守发版，只在阻塞条件（不在 `dev`、工作区归属不明、已发布版本未开新号、跳号未指定、合并冲突、已对外发布后失败、修复两轮或重试耗尽）时停下。

## 两条不能破的线

1. **推送 `main` 和 `v*` tag 是对外发布**，只有用户在当前对话里明确要求发版或推送时才执行。禁止强推、禁止 `--no-verify`、禁止移动或删除已对外发布的 `v*` tag。
2. **只重试已知瞬时故障**（macOS runner 排队/取消且 `runnerName: null`、网络超时 `ETIMEDOUT`/`ECONNRESET`/`502`/`503`），同一 job 最多重试 3 次。其他失败一律诊断汇报，不盲目重跑。

## 先判断现在在哪一步

流程可能被中断过，先查状态再决定从哪一步继续：

```bash
python3 -B scripts/release/notes.py --status
git fetch origin --tags
git ls-remote --tags origin "refs/tags/v<版本>"
gh run list --workflow=release.yml --limit 3
```

| 看到的 | 从哪一步继续 |
| --- | --- |
| 状态 `unreleased`，远端没有 tag | 第 1 步；说明还没定稿就是第 2 步 |
| 远端已有 tag，run 在跑或失败了 | 第 6 步 |
| run 成功，状态仍是 `unreleased` | 第 8 步 |
| 状态 `released`，`mygo.json` 还是这个版本 | 第 9 步 `--start-next` |

## 发版契约

`.github/workflows/release.yml` 在 `main` 上的 `vX.Y.Z` tag 触发后执行：

1. `gate`（`ubuntu-latest`）：校验 tag 位于 `origin/main`、与 `apps/desktop/mygo.json` 一致、`.github/release-notes/vX.Y.Z.md` 通过 `--check`、`CHANGELOG.md` 通过 `--check-changelog`、凭据齐全、`make check` 与 `make check-gen` 通过。
2. `build` 并行矩阵：`darwin/arm64`（`macos-26`）、`windows/amd64`、`linux/amd64`、`linux/arm64`。
3. `publish`（安装包与更新存档逐平台先传）：Release 正文直接取 `.github/release-notes/vX.Y.Z.md`，上传 `.dmg`/`.msi`/`.deb`/`.zip`、`SHA256SUMS.txt` 与 `.tar.gz`，**不上传 `update-*.json`**。
4. `publish-metadata`（无 `always()`）：**只有 4 个平台全部构建成功后**，才上传 4 份 `update-*.json` 清单，避免客户端读到缺包半成品。

完整 Release 共 **16 个附件**（`updates.deltas: 0`）：4 份 `update-*.json`、4 份 `.tar.gz`、`luvia-X.Y.Z-arm64.dmg`、`luvia-X.Y.Z-amd64.msi`、2 份 `luvia_X.Y.Z_{amd64,arm64}.deb`、3 份干净便携包 `luvia-{linux-amd64,linux-arm64,windows-amd64}.zip`、`SHA256SUMS.txt`。

## 发版步骤

### 1. 预检工作区（在 `dev` 上）

```bash
git branch --show-current   # 必须是 dev
git status -s
python3 -B scripts/release/notes.py --status
gh auth status
```

如果状态为 `released` 或缺少说明文件，先停下或先用 `--start-next` 开下一个版本。

### 2. 定稿双语发布说明并同步 `CHANGELOG.md`（在 `dev` 上）

必须在合并到 `main` 之前完成。

1. 收集发版素材：

```bash
python3 -B scripts/release/collect_commits.py
```

2. 按 `.github/release-notes/README.md` 一次成稿写 `.github/release-notes/v<版本>.md`（英文在上、中文在下，每段最多 6 条，中文 ≤90 字、英文 ≤240 字符，禁止内部术语/路径/PR 号，文末 `**Full Changelog**` 指向上一已发布 tag 到本版）。
3. 在对话里贴出覆盖对账表（`<短 hash> <标题> → 第 N 条｜内部改动，不写`）。
4. 过门禁并同步 `CHANGELOG.md`：

```bash
python3 -B scripts/release/notes.py --check
python3 -B scripts/release/notes.py --sync-changelog
python3 -B scripts/release/notes.py --check-changelog
```

5. 跑 `make check && make check-gen`（与 CI / `gate` 同一组检查）。通过后提交定稿：

```bash
git add .github/release-notes/v<版本>.md CHANGELOG.md
git commit -m "docs(release): 定稿 v<版本> 双语发布说明并同步更新日志"
```

### 3. 直接合并 `dev` 到 `main`（不建 `release/*` 分支与 PR）

```bash
git checkout main
git pull --ff-only origin main
git merge --no-ff dev -m "chore(release): 合并 dev 发布 v<版本>"
```

合并有冲突就停下汇报，不要自行强解。

### 4. 运行 `preflight.py` 预检

```bash
python3 -B scripts/release/preflight.py
```

它将校验：版本号处处一致、tag 与 Release 尚不存在、状态为 `unreleased`、版本严格递增且无跳号（除非 `--allow-irregular`）、当前在 `main` 上且 `dev` 已合并/内容一致/工作区干净、双语发布说明合规且 `Full Changelog` 指向正确、`CHANGELOG.md` 已同步。

预检失败时（合并提交尚未推送）可用 `git reset --hard origin/main` 回退 `main`，回到 `dev` 修复后再合并。预检通过后把摘要原样贴出。

### 5. 打 tag 并推送 `main` 与 tag

```bash
git tag -a v<版本> -m "v<版本>"
git push origin main
git push origin v<版本>
gh run list --workflow=release.yml --limit 3
```

### 6. 监视 `release.yml` 流水线

```bash
RUN_ID=<id>
for i in 1 2 3 4 5; do
  gh run watch "$RUN_ID" --exit-status --interval 20 && break
  st="$(gh run view "$RUN_ID" --json status,conclusion --jq '"\(.status)/\(.conclusion)"' 2>/dev/null || echo unknown/unknown)"
  echo "watch attempt $i ended: $st"
  case "$st" in completed/*) break ;; esac
  sleep 10
done
```

### 7. 仅重试已知瞬时故障

```bash
gh run view "$RUN_ID" --json status,conclusion,jobs \
  --jq '{status,conclusion,jobs:[.jobs[]|{name,status,conclusion,runnerName,startedAt,completedAt}]}'
```

- 仅当 `gate` 或 `build` 因 `cancelled` 且 `runnerName: null` / 空 `steps` 或明确网络超时失败时，等整轮 run 结束后执行 `gh run rerun "$RUN_ID" --failed`（最多 3 次）。补齐后 `publish-metadata` 才会运行并上传 `update-*.json`。
- 真实构建/测试失败则查看 `gh run view "$RUN_ID" --job <job_id> --log-failed`，在 `dev` 修复，不发出坏包。

### 8. 验证线上 Release 与更新源

```bash
gh release view v<版本> --json url,isDraft,isPrerelease,assets \
  --jq '{url,isDraft,isPrerelease,count:(.assets|length),assets:[.assets[]|{name,size}]}'
gh api repos/orbcast/luvia/releases/latest --jq .tag_name
B=https://github.com/orbcast/luvia/releases/latest/download
for f in update-darwin-arm64.json update-linux-amd64.json update-linux-arm64.json update-windows-amd64.json; do
  curl -fsSL --max-time 60 "$B/$f" | python3 -B -c 'import json,sys; d=json.load(sys.stdin); print(d["version"], d["url"])'
done
```

确认：非草稿、非预发布、共 16 个附件、无 `.delta` 与 `luvia-macos-*.zip`、三个 `.zip` 约 9–11 MB、4 份清单均为本版本号。

### 9. 收尾：标记已发布并开下一个版本（在 `dev` 上）

```bash
git checkout dev
git merge --ff-only origin/main 2>/dev/null || true
python3 -B scripts/release/notes.py --mark-released
git add .github/release-notes/v<版本>.md
git commit -m "docs(release): v<版本> 标记为已发布"

python3 -B scripts/release/version.py --start-next   # 或 minor / major / X.Y.Z
git add apps/desktop/mygo.json .github/release-notes/v<下一版本>.md
git commit -m "chore(release): 桌面端版本推进到 <下一版本>"
```

若本轮明确要求推送 `dev`，再 `git push origin dev`；同时保持本地 `main` 与 `origin/main` 对齐。

## 改这一版的版本号

开发中途要把未发布版本从 `X.Y.Z` 改为 `A.B.C`：

```bash
git branch --show-current   # 必须是 dev
python3 -B scripts/release/version.py --retarget A.B.C
git add -A .github/release-notes apps/desktop/mygo.json
git commit -m "chore(release): 这一版的版本号改为 A.B.C"
```
