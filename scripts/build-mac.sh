#!/bin/sh
# 打出 macOS 应用：build/out/kkbots.app
# 在 Mac 上用系统工具链编；在别的系统上交叉编译（不需要 cgo）。
#   scripts/build-mac.sh [arm64|amd64]
set -e
cd "$(dirname "$0")/.."
arch=${1:-$(go env GOHOSTARCH)}
app=build/out/kkbots.app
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
