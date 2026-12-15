#!/usr/bin/env bash
# Installs minutelint for action.yml: downloads the release binary for this
# runner, checks it against checksums.txt and puts it on PATH. With
# MINUTELINT_VERSION=source it builds from the action's checkout instead.
set -euo pipefail

repo=kundan121/minutelint
bin_dir="$RUNNER_TEMP/minutelint-bin"
mkdir -p "$bin_dir"

case "${RUNNER_OS:-}" in
  Linux) os=linux ;;
  macOS) os=darwin ;;
  Windows) os=windows ;;
  *) echo "minutelint: unsupported runner OS ${RUNNER_OS:-unknown}" >&2; exit 1 ;;
esac
case "${RUNNER_ARCH:-}" in
  X64) arch=amd64 ;;
  ARM64) arch=arm64 ;;
  *) echo "minutelint: unsupported runner arch ${RUNNER_ARCH:-unknown}" >&2; exit 1 ;;
esac
exe=minutelint
if [ "$os" = windows ]; then exe=minutelint.exe; fi

version="${MINUTELINT_VERSION:-}"

if [ "$version" = source ]; then
  (cd "$ACTION_PATH" && go build -trimpath -ldflags "-X main.version=source" -o "$bin_dir/$exe" ./cmd/minutelint)
else
  if [ -z "$version" ]; then
    if [[ "${ACTION_REF:-}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+ ]]; then
      version="$ACTION_REF"
    else
      version=$(gh release view --repo "$repo" --json tagName --jq .tagName)
    fi
  fi
  number="${version#v}"
  ext=tar.gz
  if [ "$os" = windows ]; then ext=zip; fi
  archive="minutelint_${number}_${os}_${arch}.${ext}"
  tmp=$(mktemp -d)
  gh release download "$version" --repo "$repo" --dir "$tmp" --pattern "$archive" --pattern checksums.txt
  (
    cd "$tmp"
    grep " ${archive}\$" checksums.txt > want.txt
    if command -v sha256sum > /dev/null; then
      sha256sum -c want.txt
    else
      shasum -a 256 -c want.txt
    fi
    if [ "$ext" = zip ]; then
      unzip -q "$archive" "$exe"
    else
      tar -xzf "$archive" "$exe"
    fi
  )
  mv "$tmp/$exe" "$bin_dir/$exe"
fi

echo "$bin_dir" >> "$GITHUB_PATH"
"$bin_dir/$exe" -version
