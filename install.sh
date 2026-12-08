#!/usr/bin/env sh
set -eu

REPO="ZiyuZ/Tarmac"
INSTALL_DIR="${TARMAC_INSTALL_DIR:-$HOME/.local/bin}"
DEST="${INSTALL_DIR}/tarmac"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"

case "$OS" in
  linux) ;;
  *)
    echo "Unsupported OS: $OS (use install.ps1 on Windows)" >&2
    exit 1
    ;;
esac

case "$ARCH" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *)
    echo "Unsupported architecture: $ARCH" >&2
    exit 1
    ;;
esac

# Resolve latest release tag via redirect (avoids GitHub API rate limits).
LATEST_TAG="${TARMAC_VERSION:-}"
if [ -z "$LATEST_TAG" ]; then
  EFFECTIVE_URL="$(curl -fsSL -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest")"
  LATEST_TAG="${EFFECTIVE_URL##*/}"
  if [ -z "$LATEST_TAG" ] || [ "$LATEST_TAG" = "releases" ] || [ "$LATEST_TAG" = "latest" ]; then
    echo "Failed to resolve latest release tag for ${REPO}." >&2
    exit 1
  fi
fi

INSTALLED_VER=""
if [ -x "$DEST" ]; then
  INSTALLED_VER="$("$DEST" version 2>/dev/null | awk '{print $2}' || true)"
  if [ "$INSTALLED_VER" = "$LATEST_TAG" ]; then
    echo "tarmac ${LATEST_TAG} is already up to date (${DEST})."
    exit 0
  fi
fi

ASSET="tarmac-${OS}-${ARCH}"
URL="https://github.com/${REPO}/releases/download/${LATEST_TAG}/${ASSET}"

mkdir -p "$INSTALL_DIR"
TMP_FILE="$(mktemp)"
trap 'rm -f "$TMP_FILE"' EXIT

if [ -n "$INSTALLED_VER" ]; then
  echo "Upgrading tarmac ${INSTALLED_VER} -> ${LATEST_TAG} (${ASSET})..."
else
  echo "Installing tarmac ${LATEST_TAG} (${ASSET})..."
fi

curl -fsSL "$URL" -o "$TMP_FILE"
chmod +x "$TMP_FILE"
mv "$TMP_FILE" "$DEST"

echo "Installed tarmac ${LATEST_TAG} to ${DEST}"
case ":$PATH:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    echo "Note: add ${INSTALL_DIR} to your PATH:"
    echo "  export PATH=\"${INSTALL_DIR}:\$PATH\""
    ;;
esac
