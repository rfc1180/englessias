#!/bin/sh
# Claude Code UserPromptSubmit wrapper for the local englessias binary.
# Runs fully offline; returns {} silently if englessias is not installed yet.
set -eu

find_englessias() {
  if [ -n "${ENGLESSIAS_BIN:-}" ] && [ -x "${ENGLESSIAS_BIN}" ]; then
    printf '%s\n' "${ENGLESSIAS_BIN}"
    return 0
  fi
  if command -v englessias >/dev/null 2>&1; then
    command -v englessias
    return 0
  fi
  for candidate in \
    "${HOME:-}/.local/bin/englessias" \
    "/opt/homebrew/bin/englessias" \
    "/usr/local/bin/englessias" \
    "${HOME:-}/go/bin/englessias"
  do
    if [ -x "$candidate" ]; then
      printf '%s\n' "$candidate"
      return 0
    fi
  done
  return 1
}

BIN="$(find_englessias || true)"
if [ -z "$BIN" ]; then
  printf '{}\n'
  exit 0
fi

exec "$BIN" hook --format wrapped
