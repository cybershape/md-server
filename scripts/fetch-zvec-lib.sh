#!/usr/bin/env bash
set -euo pipefail

VERSION="${1:-v0.8.0}"
OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"

case "$ARCH" in
  x86_64|amd64) ARCH="x64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "Unsupported arch: $ARCH" >&2; exit 1 ;;
esac

case "$OS" in
  linux)
    LIBC=""
    if [ -e "/lib/ld-musl-$(uname -m).so.1" ] || ( [ -f /etc/os-release ] && grep -qi alpine /etc/os-release ); then
      LIBC="-musl"
    fi
    ASSET="zvec-libs-linux${LIBC}-${ARCH}.tar.gz"
    ;;
  darwin)
    ASSET="zvec-libs-darwin-${ARCH}.tar.gz"
    ;;
  *)
    echo "Unsupported OS: $OS" >&2
    exit 1
    ;;
esac

URL="https://github.com/zvec-ai/zvec-go/releases/download/${VERSION}/${ASSET}"
mkdir -p ./lib
echo "Downloading ${URL} ..."
curl -fL "${URL}" | tar -xz -C ./lib
echo "Extracted zvec native library into ./lib:"
find ./lib -maxdepth 3 -name 'libzvec_c_api.*'
