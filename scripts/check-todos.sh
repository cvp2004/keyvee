#!/usr/bin/env bash
# Fails if a Go comment has a TODO, FIXME or XXX that isn't written as
# "// TODO(<stage>): <action>" (docs/CODE_STANDARDS.md §2.4).
set -euo pipefail
cd "$(dirname "$0")/.."

stages='egg|stage-[1-5]|stretch'
bad=$(grep -rnE --include='*.go' '//.*\b(TODO|FIXME|XXX)\b' . |
	grep -vE "// TODO\(($stages)\): [^ ]" || true)

if [ -n "$bad" ]; then
	echo "TODOs must be '// TODO(<stage>): <action>', stage one of: ${stages//|/, }" >&2
	echo "$bad" >&2
	exit 1
fi
