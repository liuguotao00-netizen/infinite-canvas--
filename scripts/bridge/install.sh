#!/usr/bin/env sh
# 没烦恼创作 mfn-bridge (mfn) macOS / Linux 一键安装脚本
# 强制校验 SHA256SUMS，安装 mfn-bridge 并创建短命令软链 mfn。
set -eu

VERSION="${MFN_BRIDGE_VERSION:-2.1.0}"
BASE_URL="${MFN_BRIDGE_BASE_URL:-https://releases.meifannao.cn/mfn-bridge/v${VERSION}}"
INSTALL_DIR="${MFN_BRIDGE_INSTALL_DIR:-$HOME/.local/bin}"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"
case "$OS" in
  darwin|linux) ;;
  *) echo "不支持的操作系统: $OS" >&2; exit 1 ;;
esac
case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  arm64|aarch64) ARCH="arm64" ;;
  *) echo "不支持的 CPU 架构: $ARCH" >&2; exit 1 ;;
esac

ARCHIVE="mfn-bridge_${VERSION}_${OS}_${ARCH}.tar.gz"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "正在下载 ${ARCHIVE} ..."
curl -fsSL "${BASE_URL}/${ARCHIVE}" -o "${TMP_DIR}/${ARCHIVE}"
curl -fsSL "${BASE_URL}/SHA256SUMS" -o "${TMP_DIR}/SHA256SUMS"

EXPECTED="$(awk -v file="$ARCHIVE" '{ gsub(/^\*/, "", $2); if ($2 == file) { print tolower($1); exit } }' "${TMP_DIR}/SHA256SUMS")"
if [ -z "$EXPECTED" ]; then
  echo "SHA256SUMS 中未找到 ${ARCHIVE}，已终止安装。" >&2
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "${TMP_DIR}/${ARCHIVE}" | awk '{ print tolower($1) }')"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL="$(shasum -a 256 "${TMP_DIR}/${ARCHIVE}" | awk '{ print tolower($1) }')"
else
  echo "系统缺少 sha256sum / shasum，无法校验下载产物完整性。" >&2
  exit 1
fi

if [ "$ACTUAL" != "$EXPECTED" ]; then
  echo "SHA256 校验失败: actual=${ACTUAL}, expected=${EXPECTED}" >&2
  exit 1
fi

tar -xzf "${TMP_DIR}/${ARCHIVE}" -C "${TMP_DIR}"
if [ ! -f "${TMP_DIR}/mfn-bridge" ]; then
  echo "压缩包内未找到 mfn-bridge 可执行文件。" >&2
  exit 1
fi

mkdir -p "$INSTALL_DIR"
install -m 0755 "${TMP_DIR}/mfn-bridge" "${INSTALL_DIR}/mfn-bridge"
ln -sf "${INSTALL_DIR}/mfn-bridge" "${INSTALL_DIR}/mfn"

echo "安装完成: ${INSTALL_DIR}/mfn-bridge（短命令别名: ${INSTALL_DIR}/mfn）"
case ":${PATH}:" in
  *":${INSTALL_DIR}:"*) ;;
  *) echo "请将以下路径加入你的 shell PATH: export PATH=\"${INSTALL_DIR}:\$PATH\"" ;;
esac
echo "下一步请运行: mfn login --server https://你的没烦恼站点域名"
