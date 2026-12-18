#!/bin/bash
set -euo pipefail

readonly ARCHIVE_NAME="claude-remote-control-darwin-arm64.tar.gz"
readonly CHECKSUMS_NAME="SHA256SUMS"

output="${1:?usage: scripts/release.sh <output-folder> [version]}"
version="${2:-dev}"
if [[ "$version" != dev && ! "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
	echo "version must look like v1.2.3, got $version" >&2
	exit 2
fi
root="$(cd "$(dirname "$0")/.." && pwd)"
mkdir -p "$output"
output="$(cd "$output" && pwd)"
staging="$(mktemp -d "${TMPDIR:-/tmp}/claude-remote-control-release.XXXXXX")"
trap 'rm -rf -- "$staging"' EXIT

cd "$root"
GOOS=darwin GOARCH=arm64 go build -trimpath -ldflags "-X main.version=$version" -o "$staging/claude-remote-control" .
GOOS=darwin GOARCH=arm64 go build -trimpath -o "$staging/ai_hooks" ./cmd/ai_hooks
COPYFILE_DISABLE=1 tar --no-mac-metadata --no-xattrs -czf "$output/$ARCHIVE_NAME" -C "$staging" claude-remote-control ai_hooks
cd "$output"
shasum -a 256 "$ARCHIVE_NAME" >"$CHECKSUMS_NAME"
cat "$CHECKSUMS_NAME"
