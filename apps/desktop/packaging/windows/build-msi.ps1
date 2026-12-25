# 把 mygo build 的 Windows 产物打成 MSI。只在 Windows 上可用，需要 .NET SDK。
# 用法：build-msi.ps1 -BuildDir build/windows-amd64 -Out luvia-0.7.1-amd64.msi
param(
  [Parameter(Mandatory)][string]$BuildDir,
  [Parameter(Mandatory)][string]$Out
)
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $true

# 固定 5.0.2：MS-RL 许可，无需接受附加协议；升级前先看 WiX 的发布与许可说明。
$wixVersion = '5.0.2'
$app = Split-Path (Split-Path $PSScriptRoot)
$version = (Get-Content "$app/mygo.json" -Raw | ConvertFrom-Json).version -replace '[-+].*$', ''

$work = Join-Path ([IO.Path]::GetTempPath()) "luvia-msi-$([guid]::NewGuid())"
$stage = Join-Path $work 'stage'
New-Item -ItemType Directory $stage | Out-Null
try {
  # 只收 .mygo-files 列出的运行时文件，不带同目录下的更新存档。
  $names = @(Get-Content "$BuildDir/.mygo-files" -Encoding utf8 | ForEach-Object Trim | Where-Object { $_ })
  if ($names -notcontains '.mygo-files') { $names += '.mygo-files' }
  foreach ($name in $names) {
    $target = Join-Path $stage $name
    New-Item -ItemType Directory -Force (Split-Path $target) | Out-Null
    Copy-Item -LiteralPath (Join-Path $BuildDir $name) $target -Recurse -Force
  }
  if (-not (Test-Path "$stage/Luvia.exe")) { throw "没有 Luvia.exe: $BuildDir" }

  # 「设置 → 应用」里的图标：把母版缩到 256 像素，套上 ICO 头。
  Add-Type -AssemblyName System.Drawing
  $source = [Drawing.Image]::FromFile("$app/resources/icon.png")
  $bitmap = [Drawing.Bitmap]::new($source, 256, 256)
  $png = [IO.MemoryStream]::new()
  $bitmap.Save($png, [Drawing.Imaging.ImageFormat]::Png)
  $bitmap.Dispose(); $source.Dispose()
  $icon = Join-Path $work 'luvia.ico'
  $header = [byte[]](0, 0, 1, 0, 1, 0, 0, 0, 0, 0, 1, 0, 32, 0) +
    [BitConverter]::GetBytes([uint32]$png.Length) + [BitConverter]::GetBytes([uint32]22)
  [IO.File]::WriteAllBytes($icon, [byte[]]($header + $png.ToArray()))

  dotnet tool install wix --version $wixVersion --tool-path "$work/tools"
  $wix = "$work/tools/wix.exe"
  & $wix extension add -g "WixToolset.Util.wixext/$wixVersion"
  & $wix build "$PSScriptRoot/luvia.wxs" -arch x64 -ext WixToolset.Util.wixext `
    -d "Version=$version" -d "SourceDir=$stage" -d "IconFile=$icon" `
    -intermediatefolder "$work/obj" -pdbtype none -o $Out
  Get-Item $Out
} finally {
  Remove-Item $work -Recurse -Force -ErrorAction SilentlyContinue
}
