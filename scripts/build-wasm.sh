#!/bin/sh
# Builds the browser version of minutelint, and the Go file that loads it,
# into the directory given (default bin).
#
#   sh scripts/build-wasm.sh [dir]
set -eu

out=${1:-bin}
mkdir -p "$out"
GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" -o "$out/minutelint.wasm" ./cmd/minutelint-wasm
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" "$out/"
