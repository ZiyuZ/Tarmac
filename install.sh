#!/usr/bin/env sh
set -eu

REPO="ZiyuZ/Tarmac"
INSTALL_DIR="${TARMAC_INSTALL_DIR:-$HOME/.local/bin}"
DEST="${INSTALL_DIR}/tarmac"

# Enable ANSI styling only when stdout is a TTY and NO_COLOR is unset.
if [ -t 1 ] && [ -z "${NO_COLOR:-}" ] && [ "${TERM:-}" != "dumb" ]; then
  C_RESET="$(printf '\033[0m')"
  C_BOLD="$(printf '\033[1m')"
  C_DIM="$(printf '\033[2m')"
  C_CYAN="$(printf '\033[1;36m')"
  C_GREEN="$(printf '\033[1;32m')"
  C_YELLOW="$(printf '\033[1;33m')"
  C_RED="$(printf '\033[1;31m')"
  IS_TTY=1
else
  C_RESET="" C_BOLD="" C_DIM="" C_CYAN="" C_GREEN="" C_YELLOW="" C_RED=""
  IS_TTY=0
fi

step() { printf "  %s→%s %s\n" "$C_CYAN" "$C_RESET" "$1"; }
ok()   { printf "  %s✓%s %s\n" "$C_GREEN" "$C_RESET" "$1"; }
warn() { printf "  %s!%s %s\n" "$C_YELLOW" "$C_RESET" "$1" >&2; }
fail() { printf "  %s✗%s %s\n" "$C_RED" "$C_RESET" "$1" >&2; exit 1; }

printf "\n%sTarmac Installer%s %s(%s)%s\n" "$C_BOLD" "$C_RESET" "$C_DIM" "$REPO" "$C_RESET"

is_release() {
  case "$1" in *[!v0-9.]*) return 1 ;; esac
  printf '%s\n' "$1" | LC_ALL=C grep -Eq '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$'
}

INSTALLED_VER=""
if [ -f "$DEST" ]; then
  INSTALLED_VER="$("$DEST" version 2>/dev/null)" || fail "Cannot identify the existing installation at $DEST."
  INSTALLED_VER="${INSTALLED_VER#tarmac }"
  is_release "$INSTALLED_VER" || fail "Refusing to replace a development or unknown build at $DEST."
fi

command -v curl >/dev/null 2>&1 || fail "curl is required to install tarmac."

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"

case "$OS" in
  linux) ;;
  *) fail "Unsupported OS: ${OS} (use install.ps1 on Windows)." ;;
esac

case "$ARCH" in
  x86_64|amd64)  ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) fail "Unsupported architecture: ${ARCH}." ;;
esac

# Resolve latest release tag: try redirect first (no API rate limit), then GitHub API fallback.
LATEST_TAG="${TARMAC_VERSION:-}"
case "$LATEST_TAG" in [0-9]*) LATEST_TAG="v$LATEST_TAG" ;; esac
if [ -z "$LATEST_TAG" ]; then
  step "Resolving latest release..."
  EFFECTIVE_URL="$(curl -fsSL -o /dev/null -w '%{url_effective}' "https://github.com/${REPO}/releases/latest" 2>/dev/null || true)"
  EFFECTIVE_URL="${EFFECTIVE_URL%%[?#]*}"
  EFFECTIVE_URL="${EFFECTIVE_URL%/}"
  case "$EFFECTIVE_URL" in
    */releases/tag/*)
      LATEST_TAG="${EFFECTIVE_URL##*/releases/tag/}"
      ;;
  esac

  if [ -z "$LATEST_TAG" ]; then
    API_JSON="$(curl -fsSL -H 'Accept: application/vnd.github+json' "https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null || true)"
    LATEST_TAG="$(printf '%s\n' "$API_JSON" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
  fi

  if [ -z "$LATEST_TAG" ] || [ "$LATEST_TAG" = "releases" ] || [ "$LATEST_TAG" = "latest" ]; then
    fail "Failed to resolve latest release tag for ${REPO}. You can specify TARMAC_VERSION=v0.1.0 explicitly."
  fi
fi

is_release "$LATEST_TAG" || fail "Expected a release tag vX.Y.Z, got $LATEST_TAG."
if [ -n "$INSTALLED_VER" ]; then
  if [ "$INSTALLED_VER" = "$LATEST_TAG" ]; then
    ok "tarmac ${C_BOLD}${LATEST_TAG}${C_RESET} is already up to date ${C_DIM}(${DEST})${C_RESET}"
    printf "\n"
    exit 0
  fi
  OLDER="$(printf '%s\n' "$INSTALLED_VER" "$LATEST_TAG" | LC_ALL=C sort -V | head -n 1)"
  [ "$OLDER" = "$INSTALLED_VER" ] || fail "Refusing to downgrade tarmac from $INSTALLED_VER to $LATEST_TAG."
fi

ASSET="tarmac-${OS}-${ARCH}"
BASE_URL="https://github.com/${REPO}/releases/download/${LATEST_TAG}"
BIN_URL="${BASE_URL}/${ASSET}"
SUM_URL="${BASE_URL}/checksums.txt"

mkdir -p "$INSTALL_DIR"
TMP_BIN="$(mktemp "${INSTALL_DIR}/.tarmac-install.XXXXXX")"
TMP_SUM="$(mktemp "${INSTALL_DIR}/.tarmac-sums.XXXXXX")"
trap 'rm -f "$TMP_BIN" "$TMP_SUM"' EXIT

if [ -n "$INSTALLED_VER" ]; then
  step "Upgrading tarmac ${C_DIM}${INSTALLED_VER}${C_RESET} → ${C_BOLD}${LATEST_TAG}${C_RESET} ${C_DIM}(${ASSET})${C_RESET}"
else
  step "Downloading tarmac ${C_BOLD}${LATEST_TAG}${C_RESET} ${C_DIM}(${ASSET})${C_RESET}"
fi

if [ "$IS_TTY" -eq 1 ]; then
  curl -fL --progress-bar "$BIN_URL" -o "$TMP_BIN"
else
  curl -fsSL "$BIN_URL" -o "$TMP_BIN"
fi

# Verify SHA-256 checksum if checksums.txt and a sha256 tool are available.
if curl -fsSL "$SUM_URL" -o "$TMP_SUM" 2>/dev/null; then
  EXPECTED_SHA="$(awk -v f="$ASSET" '{gsub(/^\*/, "", $2); if ($2 == f) {print tolower($1); exit}}' "$TMP_SUM")"
  if [ -n "$EXPECTED_SHA" ]; then
    ACTUAL_SHA=""
    if command -v sha256sum >/dev/null 2>&1; then
      ACTUAL_SHA="$(sha256sum "$TMP_BIN" | awk '{print tolower($1)}')"
    elif command -v shasum >/dev/null 2>&1; then
      ACTUAL_SHA="$(shasum -a 256 "$TMP_BIN" | awk '{print tolower($1)}')"
    fi
    if [ -n "$ACTUAL_SHA" ]; then
      if [ "$ACTUAL_SHA" != "$EXPECTED_SHA" ]; then
        fail "SHA-256 mismatch for ${ASSET} (expected ${EXPECTED_SHA}, got ${ACTUAL_SHA})."
      fi
      ok "Verified SHA-256 ${C_DIM}($(printf '%s' "$ACTUAL_SHA" | cut -c1-12)...)${C_RESET}"
    else
      warn "Neither sha256sum nor shasum found; skipping checksum verification."
    fi
  fi
fi

chmod +x "$TMP_BIN"
mv "$TMP_BIN" "$DEST"

ok "Installed tarmac ${C_GREEN}${LATEST_TAG}${C_RESET} → ${C_DIM}${DEST}${C_RESET}"

case ":$PATH:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    printf "\n  %sAdd to your PATH:%s\n" "$C_YELLOW" "$C_RESET"
    printf "    export PATH=\"%s:\$PATH\"\n" "$INSTALL_DIR"
    ;;
esac

printf "\n  %sNext steps:%s\n" "$C_DIM" "$C_RESET"
printf "    tarmac server          %s# Start Controller & Web UI%s\n" "$C_DIM" "$C_RESET"
printf "    tarmac update          %s# Upgrade in place anytime%s\n\n" "$C_DIM" "$C_RESET"
