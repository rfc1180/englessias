#!/bin/sh
# Minimal, auditable POSIX installer for englessias prebuilt releases.
# Verifies SHA-256 against release checksums.txt before installing.
set -eu

REPO="rfc1180/englessias"
INSTALL_DIR="${ENGLESSIAS_INSTALL_DIR:-$HOME/.local/bin}"

need_cmd() {
  if ! command -v "$1" >/dev/null 2>&1; then
    printf 'error: required command not found: %s\n' "$1" >&2
    exit 1
  fi
}

need_cmd curl
need_cmd tar

OS_RAW="$(uname -s)"
case "$OS_RAW" in
  Darwin) OS="darwin" ;;
  Linux)  OS="linux" ;;
  *)
    printf 'error: unsupported OS: %s (download manually from https://github.com/%s/releases)\n' "$OS_RAW" "$REPO" >&2
    exit 1
    ;;
esac

ARCH_RAW="$(uname -m)"
case "$ARCH_RAW" in
  arm64|aarch64) ARCH="arm64" ;;
  x86_64|amd64)  ARCH="amd64" ;;
  *)
    printf 'error: unsupported architecture: %s\n' "$ARCH_RAW" >&2
    exit 1
    ;;
esac

if [ -n "${ENGLESSIAS_VERSION:-}" ]; then
  TAG="$ENGLESSIAS_VERSION"
  case "$TAG" in
    v*) ;;
    *)  TAG="v$TAG" ;;
  esac
else
  TAG="$(curl --proto '=https' --tlsv1.2 -fsSL "https://api.github.com/repos/${REPO}/releases/latest" \
    | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' \
    | head -n 1)"
  if [ -z "$TAG" ]; then
    printf 'error: failed to resolve latest release tag from GitHub API\n' >&2
    exit 1
  fi
fi

VERSION="${TAG#v}"
ARCHIVE="englessias_${VERSION}_${OS}_${ARCH}.tar.gz"
BASE_URL="https://github.com/${REPO}/releases/download/${TAG}"

WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT INT TERM

printf 'Downloading englessias %s (%s/%s)...\n' "$TAG" "$OS" "$ARCH"
curl --proto '=https' --tlsv1.2 -fsSL "${BASE_URL}/${ARCHIVE}" -o "${WORK_DIR}/${ARCHIVE}"
curl --proto '=https' --tlsv1.2 -fsSL "${BASE_URL}/checksums.txt" -o "${WORK_DIR}/checksums.txt"

EXPECTED="$(awk -v f="$ARCHIVE" '$2 == f || $2 == ("*" f) { print $1; exit }' "${WORK_DIR}/checksums.txt")"
if [ -z "$EXPECTED" ]; then
  printf 'error: checksum for %s not found in checksums.txt\n' "$ARCHIVE" >&2
  exit 1
fi

if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL="$(sha256sum "${WORK_DIR}/${ARCHIVE}" | awk '{ print $1 }')"
elif command -v shasum >/dev/null 2>&1; then
  ACTUAL="$(shasum -a 256 "${WORK_DIR}/${ARCHIVE}" | awk '{ print $1 }')"
else
  printf 'error: neither sha256sum nor shasum found to verify archive\n' >&2
  exit 1
fi

if [ "$ACTUAL" != "$EXPECTED" ]; then
  printf 'error: SHA-256 mismatch for %s\n  expected: %s\n  actual:   %s\n' "$ARCHIVE" "$EXPECTED" "$ACTUAL" >&2
  exit 1
fi

mkdir -p "${WORK_DIR}/extract"
tar -xzf "${WORK_DIR}/${ARCHIVE}" -C "${WORK_DIR}/extract"
if [ ! -f "${WORK_DIR}/extract/englessias" ]; then
  printf 'error: englessias binary not found in archive %s\n' "$ARCHIVE" >&2
  exit 1
fi
mkdir -p "$INSTALL_DIR"
install -m 755 "${WORK_DIR}/extract/englessias" "${INSTALL_DIR}/englessias"

printf 'Installed %s -> %s/englessias\n' "$("${INSTALL_DIR}/englessias" --version)" "$INSTALL_DIR"
case ":${PATH:-}:" in
  *":${INSTALL_DIR}:"*) ;;
  *)
    printf '\nAdd %s to your PATH:\n  export PATH="%s:$PATH"\n' "$INSTALL_DIR" "$INSTALL_DIR"
    ;;
esac
