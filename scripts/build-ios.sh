#!/usr/bin/env bash
# 打 iPhone 应用要用的连接库，然后用 Xcode 打开工程装到手机上。要在 Mac 上跑，装好 Xcode 16 以上和 Go。
#   scripts/build-ios.sh          打库并打开 Xcode
#   scripts/build-ios.sh push 团队编号   同上，带上锁屏推送的权限（要付费的开发者账号）
#   scripts/build-ios.sh lib      只打库
#   scripts/build-ios.sh ipa      打没签名的安装包，给会自己签名的人用
set -euo pipefail
cd "$(dirname "$0")/.."
if [ "${1:-}" = push ]; then
  [[ "${2:-}" =~ ^[A-Z0-9]{10}$ ]] || { echo "用法: scripts/build-ios.sh push 团队编号（10 位，在 developer.apple.com 的 Membership 里）"; exit 1; }
  printf 'DEVELOPMENT_TEAM = %s\nKKBOTS_ENTITLEMENTS = Push.entitlements\n' "$2" > mobile/ios/Local.xcconfig
fi
bin=$(mktemp -d)
trap 'rm -rf "$bin"' EXIT
go build -o "$bin/" golang.org/x/mobile/cmd/gomobile golang.org/x/mobile/cmd/gobind
rm -rf mobile/ios/Link.xcframework
PATH="$bin:$PATH" gomobile bind -target=ios,iossimulator -iosversion 17.0 -ldflags="-s -w" -trimpath -o mobile/ios/Link.xcframework ./mobile/link
case "${1:-}" in
lib) ;;
ipa)
  xcodebuild -quiet -project mobile/ios/kkbots.xcodeproj -scheme kkbots -configuration Release -sdk iphoneos -derivedDataPath build/ios CODE_SIGNING_ALLOWED=NO build
  rm -rf build/out/Payload && mkdir -p build/out/Payload
  cp -R build/ios/Build/Products/Release-iphoneos/kkbots.app build/out/Payload/
  (cd build/out && rm -f kkbots-ios-unsigned.ipa && zip -qry kkbots-ios-unsigned.ipa Payload && rm -rf Payload)
  ls -la build/out/kkbots-ios-unsigned.ipa
  ;;
*) open mobile/ios/kkbots.xcodeproj ;;
esac
