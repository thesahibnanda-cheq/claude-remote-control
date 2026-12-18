#!/bin/bash
set -euo pipefail

readonly VERSION_PATTERN='^v[0-9]+\.[0-9]+\.[0-9]+$'

released_here="$(git tag --points-at HEAD | grep -E "$VERSION_PATTERN" | sed 's/^v//' | sort -t. -k1,1n -k2,2n -k3,3n | tail -1 || true)"
if [[ -n "$released_here" ]]; then
	printf 'v%s\n' "$released_here"
	exit 0
fi

latest="$(git tag --list 'v*' | grep -E "$VERSION_PATTERN" | sed 's/^v//' | sort -t. -k1,1n -k2,2n -k3,3n | tail -1 || true)"
if [[ -z "$latest" ]]; then
	printf 'v0.1.0\n'
	exit 0
fi

IFS=. read -r major minor patch <<<"$latest"
printf 'v%s.%s.%s\n' "$major" "$minor" "$((patch + 1))"
