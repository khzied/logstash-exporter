#!/usr/bin/env bash
# Prints the CHANGELOG.md section of a version; fails if there is none.
# Usage: changelog.sh <version, without v>
set -euo pipefail
section=$(awk -v head="## [$1]" 'index($0, "## [") == 1 {on = index($0, head) == 1; next} on' \
  "$(dirname "$0")/../CHANGELOG.md")
[ -n "${section//[[:space:]]/}" ] || { echo "CHANGELOG.md has no section for $1" >&2; exit 1; }
echo "$section"
