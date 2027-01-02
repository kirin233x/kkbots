#!/bin/sh
# 本机默认构建到 build/out 并安装到 /Applications。指定 KKBOTS_OUT 时只打包。
# 在 Mac 上用系统工具链编；在别的系统上交叉编译（不需要 cgo）。
#   scripts/build-mac.sh [arm64|amd64]
# 不想盖掉原来那份时，用 KKBOTS_OUT 指定放到哪，比如 KKBOTS_OUT=build/out/新版/kkbots.app
set -e
cd "$(dirname "$0")/.."
arch=${1:-$(go env GOHOSTARCH)}
app=${KKBOTS_OUT:-build/out/kkbots.app}
rm -rf "$app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
if [ "$(uname)" = Darwin ]; then
  CGO_ENABLED=1 GOOS=darwin GOARCH="$arch" go build -tags production -trimpath -ldflags "-s -w" -o "$app/Contents/MacOS/kkbots" .
else
  CGO_ENABLED=0 GOOS=darwin GOARCH="$arch" go build -tags purego,production -trimpath -ldflags "-s -w" -o "$app/Contents/MacOS/kkbots" .
fi
# 语音助手要用 Apple 的编译器。没有就不带，应用里不出现话筒按钮。
if command -v swiftc >/dev/null; then
  cpu=$arch; [ "$arch" = amd64 ] && cpu=x86_64
  swiftc -O -target "$cpu-apple-macos12.0" -o "$app/Contents/MacOS/kkbots-listen" mac/listen.swift
else
  echo "没有 swiftc，这一份不带语音输入"
fi
cp build/Info.plist "$app/Contents/Info.plist"
cp build/appicon.icns "$app/Contents/Resources/appicon.icns"
if command -v codesign >/dev/null; then
  codesign --force --deep --sign - "$app"
fi
echo "打好了：$app"

# 只安装本机架构的默认构建，避免测试包或 CI 覆盖日常使用的版本。
if [ "$(uname)" = Darwin ] && [ "$arch" = "$(go env GOHOSTARCH)" ] &&
   [ -z "${KKBOTS_OUT:-}" ] && [ -z "${CI:-}" ]; then
  target=/Applications/kkbots.app
  stage=$(mktemp -d /Applications/.kkbots.XXXXXX)
  trap 'rm -rf "$stage/kkbots.app"; rmdir "$stage" 2>/dev/null || true' EXIT
  ditto "$app" "$stage/kkbots.app"
  codesign --verify --strict --deep "$stage/kkbots.app"
  if [ -e "$target" ]; then
    mv "$target" "$stage/previous"
  fi
  if ! mv "$stage/kkbots.app" "$target"; then
    if [ -d "$stage/previous" ]; then mv "$stage/previous" "$target"; fi
    exit 1
  fi
  rm -rf "$stage/previous"
  echo "已安装：$target"
fi
