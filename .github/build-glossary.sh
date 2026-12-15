#!/usr/bin/env bash
# Run from the project root. Build in a fresh copy when providing an output directory.
set -euo pipefail
out=${1:-docs}
if [[ "$out" != docs ]]; then
  mkdir -p "$out"
  cp -R docs/. "$out/"
fi
target="$out/ru/slovar"
go test ./cmd/ruglossary
go run ./cmd/ruglossary "$target"
GOOS=js GOARCH=wasm go build -trimpath -ldflags='-s -w' -o "$target/englessias.wasm" ./cmd/ruglossary
gzip -n -9 -c "$target/englessias.wasm" > "$target/englessias.wasm.gz"
goroot=$(go env GOROOT)
install -m 644 "$goroot/lib/wasm/wasm_exec.js" "$target/wasm_exec.js"
license="$goroot/LICENSE"
if [[ ! -f "$license" ]]; then license="$goroot/../LICENSE"; fi
install -m 644 "$license" "$target/go-license.txt"
