# 真实安装并卸载 MSI，核对文件、快捷方式与清理结果。会改动当前用户的安装，只在 CI 上跑。
# 用法：check-msi.ps1 -Msi luvia-0.7.1-amd64.msi -BuildDir build/windows-amd64
param(
  [Parameter(Mandatory)][string]$Msi,
  [Parameter(Mandatory)][string]$BuildDir
)
$ErrorActionPreference = 'Stop'
$Msi = (Resolve-Path $Msi).Path
$log = Join-Path ([IO.Path]::GetTempPath()) 'luvia-msi.log'
$dir = Join-Path $env:LOCALAPPDATA 'Programs\Luvia'
$links = @([Environment]::GetFolderPath('Programs'), [Environment]::GetFolderPath('Desktop')) |
  ForEach-Object { Join-Path $_ 'Luvia.lnk' }

function Invoke-Msi([string]$action) {
  $p = Start-Process msiexec.exe -Wait -PassThru -ArgumentList $action, "`"$Msi`"", '/qn', '/norestart', '/l*v', "`"$log`""
  if ($p.ExitCode -ne 0) {
    Get-Content $log -Tail 80
    throw "msiexec $action 返回 $($p.ExitCode)"
  }
}

if (Test-Path $dir) { throw "已经装有 Luvia，不在这台机器上检查: $dir" }

Invoke-Msi '/i'
$names = Get-Content "$BuildDir/.mygo-files" -Encoding utf8 | ForEach-Object Trim | Where-Object { $_ }
foreach ($path in @($names | ForEach-Object { Join-Path $dir $_ }) + $links) {
  if (-not (Test-Path -LiteralPath $path)) { throw "安装后缺少 $path" }
}

# 模拟自动更新留下的、安装器不认识的文件：卸载后也不能残留。
New-Item -ItemType Directory "$dir\added-by-update" | Out-Null
Set-Content "$dir\added-by-update\file.txt" 'x'

Invoke-Msi '/x'
foreach ($path in @($dir) + $links) {
  if (Test-Path -LiteralPath $path) { throw "卸载后残留 $path" }
}
Write-Host "MSI 安装与卸载通过: $Msi"
