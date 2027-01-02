#!/usr/bin/env bash
# 只查 iPhone 代码的语法和类型，不编连接库，半分钟内出结果。要在 Mac 上跑，装好 Xcode。
set -euo pipefail
cd "$(dirname "$0")/.."
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
sdk=(-sdk "$(xcrun --sdk iphonesimulator --show-sdk-path)" -target "$(uname -m)-apple-ios17.0-simulator" -swift-version 5)
xcrun swiftc "${sdk[@]}" -emit-module -module-name Link -emit-module-path "$out/Link.swiftmodule" -parse-as-library mobile/ios/check/Link.swift
xcrun swiftc "${sdk[@]}" -typecheck -parse-as-library -module-name kkbots -D DEBUG -I "$out" $(find mobile/ios/kkbots -name '*.swift')
echo 类型检查通过
