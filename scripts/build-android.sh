#!/usr/bin/env bash
# 打安卓安装包。要有 Go、JDK 17 以上、Gradle 8.14，和 ANDROID_HOME、ANDROID_NDK_HOME。
# KKBOTS_ABIS 可以加上模拟器用的 x86_64。
set -euo pipefail
cd "$(dirname "$0")/.."
targets=android/arm64
case "${KKBOTS_ABIS:-}" in *x86_64*) targets=android/arm64,android/amd64 ;; esac
bin=$(mktemp -d)
trap 'rm -rf "$bin"' EXIT
go build -o "$bin/" golang.org/x/mobile/cmd/gomobile golang.org/x/mobile/cmd/gobind
mkdir -p mobile/android/app/libs build/out
PATH="$bin:$PATH" gomobile bind -target="$targets" -androidapi 26 -javapkg com.kirin233x.kkbots -ldflags="-s -w" -trimpath -o mobile/android/app/libs/link.aar ./mobile/link
rm -f mobile/android/app/libs/link-sources.jar
(cd mobile/android && gradle --console=plain -q "${@:-assembleRelease}")
find mobile/android/app/build/outputs/apk -name '*-release.apk' -exec cp {} build/out/kkbots-android.apk \; 2>/dev/null || true
ls -la build/out/*.apk 2>/dev/null || true
