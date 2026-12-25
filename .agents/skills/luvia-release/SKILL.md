---
name: luvia-release
description: Execute and verify a Luvia desktop release end-to-end (version bump, CHANGELOG, release PR to main, tag, parallel CI build monitoring, and macOS queue backfill). Use when the user asks to release Luvia, cut a new vX.Y.Z version, publish desktop builds, or backfill a partially published GitHub Release.
argument-hint: "Target SemVer version (e.g. 0.6.2) or existing release tag/run to backfill"
---

# Luvia Release

Release workflow for `orbcast/luvia` desktop (`apps/desktop`). Follow every guard below without bypassing hooks, branch protection, or published tags.

## Release Contract

A complete release tag `vX.Y.Z` on `origin/main` triggers `.github/workflows/release.yml`, which runs:

1. `gate` on `ubuntu-latest` (tag ancestry on `origin/main`, tag matches `mygo.json` and `CHANGELOG.md`, credentials are set, `make check`, `make check-gen`).
2. Parallel `build` matrix across `darwin/arm64` (`macos-26`), `windows/amd64`, `linux/amd64`, and `linux/arm64`.
3. `publish` on `ubuntu-latest` (idempotent: uploads missing assets and refreshes `SHA256SUMS.txt`, always uploading `update-*.json` manifests last).

Expected GitHub Release asset set (**16 files total** when `updates.deltas` is `0`):

- 4 manifests: `update-{darwin-arm64,linux-amd64,linux-arm64,windows-amd64}.json`
- 4 updater archives: `luvia-X.Y.Z-{darwin-arm64,linux-amd64,linux-arm64,windows-amd64}.tar.gz` (each verified in CI to contain `access.seed`)
- 1 macOS installer: `luvia-X.Y.Z-arm64.dmg` (Apple silicon only; no `luvia-macos-*.zip`)
- 1 Windows installer: `luvia-X.Y.Z-amd64.msi` (installed and removed in CI)
- 2 Linux packages: `luvia_X.Y.Z_{amd64,arm64}.deb` (installed and removed in CI)
- 3 clean portable archives: `luvia-linux-{amd64,arm64}.zip`, `luvia-windows-amd64.zip` (packed strictly from `.mygo-files`, typically ~9–11 MB each; no nested packages or update files)
- 1 checksum file: `SHA256SUMS.txt` (covers the `.dmg`, `.msi`, `.deb` and `.zip` files)

Do not re-enable `updates.deltas` or re-introduce macOS `.zip` artifacts unless the user explicitly asks to change the release layout (keep `docs/adr/0022-signed-auto-updates.md` in sync if changed).

## Guardrails

- Never push directly to `main`, never use `--admin`, never use `--no-verify`, never force-push, and never move or delete an already-published `v*` tag.
- Keep `access.seed` placed into `apps/desktop/resources/access.seed` **before** `go tool mygo build` (cleaned via `trap 'rm -f resources/access.seed' EXIT`), so `.mygo-files`, macOS signatures, and `.tar.gz` updater archives all stay consistent.
- Leave local `main` aligned with `origin/main` and return local checkout to `dev` after releasing.
- Distinguish runner queue cancellation (`conclusion: "cancelled"`, `runnerName: null`, `steps: []`) from real build failures (`gh run view <run_id> --job <job_id> --log-failed`) before retrying.

## Procedure

### 1. Pre-flight check

```bash
git status -s
git branch --show-current
git fetch --tags origin
git tag -l --sort=-v:refname | head -n 5
gh auth status
```

Confirm:
- Working tree is clean (or only contains changes meant for this release) and current branch is `dev`.
- Target version `X.Y.Z` is strictly newer than the latest tag.
- `gh` is authenticated with access to `orbcast/luvia`.

### 2. Bump version and changelog on `dev`

1. Update `"version"` in `apps/desktop/mygo.json` to `X.Y.Z`.
2. Add a `## X.Y.Z` section at the top of `CHANGELOG.md` written for installed users (what changed for them; `mygo build` fails if this section is missing).
3. Stage explicitly and commit on `dev` (let `.githooks/pre-commit` run `make -s check`):

```bash
git add apps/desktop/mygo.json CHANGELOG.md
git commit -m "chore(desktop): 升到 X.Y.Z 并补更新日志"
git push origin dev
```

### 3. Open and merge release PR into `main`

`main` is protected and requires a PR. Match the repo's `release/vX.Y.Z` convention:

```bash
git checkout main
git pull --ff-only origin main
git merge --no-ff dev -m "Merge branch 'dev' into main for vX.Y.Z"
git checkout -B release/vX.Y.Z HEAD
git branch -f main origin/main
git push -u origin release/vX.Y.Z
gh pr create --base main --head release/vX.Y.Z \
  --title "release: vX.Y.Z" \
  --body "将 dev 合入 main 并发布 vX.Y.Z。"
```

Inspect PR checks (`gh pr checks <pr>`). `docs and repository rules` and the `linux / *` jobs run fast on `ubuntu-latest` and must pass (`linux / check` runs what the release gate runs). Note that the `macos / *` jobs run on `macos-26` and may queue long or get cancelled with `runnerName: null`; if it is not a required check and the Linux checks pass, you may merge without `--admin`:

```bash
gh pr merge <pr> --merge
```

### 4. Tag `vX.Y.Z` on `origin/main` and push

```bash
git fetch --tags origin main
git branch -f main origin/main
git checkout dev
git tag -a vX.Y.Z origin/main -m "vX.Y.Z"
git push origin vX.Y.Z
```

Find the triggered Release run ID:

```bash
gh run list --workflow=release.yml --limit 3 --json databaseId,headBranch,status,conclusion,url
```

### 5. Monitor parallel builds and handle macOS queue timeouts

Watch the run with retry resilience against transient `unexpected EOF` errors from `gh run watch`:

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

Inspect per-job outcomes:

```bash
gh run view "$RUN_ID" --json status,conclusion,jobs \
  --jq '{status,conclusion,jobs:[.jobs[]|{name,status,conclusion,runnerName,startedAt,completedAt}]}'
```

- If `gate` or any `build` job is `cancelled` with `runnerName: null` / empty `steps`, run `gh run rerun "$RUN_ID" --failed` to backfill only the missing job(s) and `publish` (never re-tag or wipe already-published platform assets).
- If a job actually ran steps and failed, inspect `gh run view "$RUN_ID" --job <job_id> --log-failed`, fix on `dev`, and do not ship a broken build.

### 6. Verify final Release assets

```bash
gh release view vX.Y.Z --json url,assets \
  --jq '{url,count:(.assets|length),assets:[.assets[]|{name,size}]}'
```

Confirm:
- Total asset count is `16` (for all 4 platforms with `deltas: 0`).
- No `.delta` files and no `luvia-macos-*.zip` files are present.
- The three `.zip` files are ~9–11 MB (not 28–38 MB).
- `SHA256SUMS.txt`, all 4 `update-*.json`, all 4 `.tar.gz`, the `.dmg`, the `.msi`, and both `.deb` files are present.
- Report exact commit short hashes, PR number/URL, Release run URL, Release page URL, asset count, and any platform still pending or backfilled.
