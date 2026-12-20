#!/usr/bin/env bash
# Copies a released image to Docker Hub as is: same digest, both platforms, SBOM
# and provenance included. Needs docker login on both registries.
# Usage: dockerhub.sh <version, without v> [latest]
set -euo pipefail
version=${1:-} latest=${2:-}
source=${SOURCE:-ghcr.io/khzied/logstash-exporter}
target=${TARGET:-docker.io/khzied/logstash-exporter}
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || { echo "usage: $0 <released version, e.g. 1.0.1> [latest]" >&2; exit 2; }

digest() { docker buildx imagetools inspect "$1" --format '{{ json .Manifest }}' | jq -er .digest; }
tags=(-t "$target:$version")
if [ "$latest" = latest ]; then tags+=(-t "$target:latest"); fi

want=$(digest "$source:$version")
docker buildx imagetools create "${tags[@]}" "$source@$want"
got=$(digest "$target:$version")
[ "$want" = "$got" ] || { echo "FAILED: $target:$version is $got, expected $want" >&2; exit 1; }
echo "ok: $target:$version is $got"
