#!/usr/bin/env bash
# 没烦恼创作 Mfn Bridge macOS DMG 稳定打包脚本
# 使用纯 hdiutil 避开 CI / 无头环境 Finder AppleScript (-1712) 超时问题；
# 支持配置商业 APPLE_SIGNING_IDENTITY 或本地 ad-hoc 降级签名。
set -euo pipefail

VERSION="${1:-2.1.0}"
ARCH_LABEL="${2:-aarch64}"
APP_PATH="${3:-}"
OUT_DIR="${4:-.local/tmp/bridge-build}"

if [ -z "$APP_PATH" ]; then
  if [ -d "mfn-bridge-desktop/src-tauri/target/release/bundle/macos/没烦恼 Bridge.app" ]; then
    APP_PATH="mfn-bridge-desktop/src-tauri/target/release/bundle/macos/没烦恼 Bridge.app"
  elif [ -d "mfn-bridge-desktop/src-tauri/target/release/bundle/macos/Mfn Bridge.app" ]; then
    APP_PATH="mfn-bridge-desktop/src-tauri/target/release/bundle/macos/Mfn Bridge.app"
  else
    APP_PATH="$(find mfn-bridge-desktop/src-tauri/target -maxdepth 6 -type d -name '*.app' 2>/dev/null | head -n 1 || true)"
  fi
fi

if [ -z "$APP_PATH" ] || [ ! -d "$APP_PATH" ]; then
  echo "未找到 macOS App Bundle: ${APP_PATH:-<empty>}" >&2
  exit 1
fi

APP_BASENAME="$(basename "$APP_PATH")"
DMG_NAME="Mfn-Bridge_${VERSION}_${ARCH_LABEL}.dmg"
STAGE_DIR="$(mktemp -d)"
trap 'rm -rf "$STAGE_DIR"' EXIT

# 未配置商业签名证书时执行 ad-hoc 签名（Apple Silicon 必需）。
if [ -z "${APPLE_SIGNING_IDENTITY:-}" ]; then
  echo "未配置 APPLE_SIGNING_IDENTITY，执行本地 ad-hoc 签名..."
  codesign --force --deep --sign - "$APP_PATH"
else
  echo "使用商业证书签名: ${APPLE_SIGNING_IDENTITY}"
  codesign --force --deep --options runtime --timestamp --sign "$APPLE_SIGNING_IDENTITY" "$APP_PATH"
fi

codesign --verify --deep --strict "$APP_PATH"

mkdir -p "$OUT_DIR"
cp -R "$APP_PATH" "${STAGE_DIR}/${APP_BASENAME}"
ln -s /Applications "${STAGE_DIR}/Applications"

OUT_DMG="${OUT_DIR}/${DMG_NAME}"
rm -f "$OUT_DMG"
hdiutil create -volname "Mfn Bridge" -srcfolder "$STAGE_DIR" -ov -format UDZO "$OUT_DMG"
shasum -a 256 "$OUT_DMG" > "${OUT_DMG}.sha256"

echo "DMG 已生成: ${OUT_DMG}"
cat "${OUT_DMG}.sha256"
