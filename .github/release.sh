#!/bin/bash
# Creates in dist/release an archive for each system, with the command loch and the
# licenses that must accompany it. The workflow executes it when a tag is pushed, but it
# also works on any computer with Go.
set -euo pipefail
cd "$(dirname "$0")/.."

# The names do not contain the version, so that the address of the latest release is
# always the same: .../releases/latest/download/loch-macos-arm64.tar.gz
systems="
macos-arm64    darwin   arm64
macos-amd64    darwin   amd64
linux-arm64    linux    arm64
linux-amd64    linux    amd64
windows-arm64  windows  arm64
windows-amd64  windows  amd64
"

rm -rf dist/release
mkdir -p dist/release
echo "$systems" | while read -r name system processor; do
  [ -n "$name" ] || continue
  directory="dist/release/loch-$name"
  mkdir -p "$directory/licenses"
  cp LICENSE "$directory"
  cp licenses/go.txt "$directory/licenses"
  # Without cgo, the executable for Linux needs no library of the system: it works with
  # any distribution. With -trimpath, it does not contain the paths of this computer.
  CGO_ENABLED=0 GOOS=$system GOARCH=$processor go build -trimpath -o "$directory/" ./cmd/loch
  if [ "$system" = windows ]; then
    (cd dist/release && zip -qr "loch-$name.zip" "loch-$name")
  else
    tar -czf "$directory.tar.gz" -C dist/release "loch-$name"
  fi
  echo "loch-$name"
done
