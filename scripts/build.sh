#!/usr/bin/env bash
# build.sh cross-compiles the CLI for every desktop platform. The desktop
# app is packaged with `make package`, which runs MyGo's own toolchain.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$root"
mkdir -p bin

version="$(sed -n 's/.*"version": *"\([^"]*\)".*/\1/p' cmd/syskit-gui/mygo.json 2>/dev/null || true)"
version="${version:-dev}"
ldflags="-s -w -X main.version=${version}"

for target in "windows amd64 .exe" "windows arm64 .exe" \
	"linux amd64 " "linux arm64 " "darwin amd64 " "darwin arm64 "; do
	read -r goos goarch suffix <<<"$target"
	out="bin/syskit-${goos}-${goarch}${suffix}"
	CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" go build -ldflags "$ldflags" -o "$out" ./cmd/syskit
	echo "built $out"
done
