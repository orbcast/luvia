#!/usr/bin/env bash
# 真实安装 deb，核对架构、依赖可满足与关键文件，再卸载。需要 sudo，只在 CI 上跑。
# 用法：check-deb.sh <deb 路径> <amd64|arm64>
set -euo pipefail

deb="$(realpath "$1")"
arch="$2"

got="$(dpkg-deb -f "$deb" Architecture)"
if [ "$got" != "$arch" ]; then
  echo "deb 架构是 $got，应为 $arch" >&2
  exit 1
fi

sudo apt-get update -qq
sudo apt-get install -y --no-install-recommends "$deb"
test -x /opt/luvia/luvia
test -d /opt/luvia/luvia-rules
test -f /usr/share/applications/luvia.desktop
case "$arch" in
  amd64) want="x86-64" ;;
  arm64) want="aarch64" ;;
  *) echo "未知架构 $arch" >&2; exit 1 ;;
esac
info="$(file -b /opt/luvia/luvia)"
case "$info" in
  *"$want"*) ;;
  *) echo "二进制不是 $want: $info" >&2; exit 1 ;;
esac
sudo apt-get remove -y luvia
echo "deb 安装与卸载通过: $deb"
