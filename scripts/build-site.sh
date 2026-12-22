#!/bin/sh
# Builds the website into the directory given (default bin/site). Run it from
# the repo root.
#
#   sh scripts/build-site.sh [dir]
set -eu

out=${1:-bin/site}
sh scripts/build-wasm.sh "$out"
go run ./site/gen -out "$out" -goroot "$(go env GOROOT)"
