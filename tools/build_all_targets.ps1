param(
  [string]$Go = 'go',
  [string]$OutDir = ''
)
# 构建 TangBot 所有目标：Windows / macOS Intel / macOS ARM / Linux 服务器
$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
if (-not $OutDir) { $OutDir = Join-Path $root 'dist' }
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

$env:GOFLAGS = '-mod=mod'
$env:CGO_ENABLED = '0'

function Build([string]$goos, [string]$goarch, [string]$name, [string]$ldflags) {
  $env:GOOS = $goos
  $env:GOARCH = $goarch
  $target = Join-Path $OutDir $name
  Write-Host ">> $goos/$goarch -> $name"
  & $Go build -trimpath -ldflags $ldflags -o $target $root
  if ($LASTEXITCODE -ne 0) { throw "build failed: $goos/$goarch" }
}

Build 'windows' 'amd64' 'TangBot.exe' '-s -w -H=windowsgui'
Build 'darwin' 'amd64' 'TangBot-mac-amd64' '-s -w'
Build 'darwin' 'arm64' 'TangBot-mac-arm64' '-s -w'
Build 'linux' 'amd64' 'tangbot-linux-amd64' '-s -w'

Write-Host 'done ->' $OutDir
Get-ChildItem $OutDir | Select-Object Name, Length | Format-Table -AutoSize
