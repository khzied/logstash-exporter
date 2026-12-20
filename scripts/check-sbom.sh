#!/usr/bin/env bash
# Fails unless a pushed image has an SBOM for each platform that lists both the
# Go modules of the binary and the packages of the base image.
# Usage: check-sbom.sh <image reference>
set -euo pipefail
sbom=$(docker buildx imagetools inspect "$1" --format '{{ json .SBOM }}')
for platform in linux/amd64 linux/arm64; do
  for package in github.com/prometheus/client_golang ca-certificates; do
    jq -e --arg os "$platform" --arg name "$package" \
      'any(.[$os].SPDX.packages[]?; .name == $name)' <<<"$sbom" >/dev/null ||
      { echo "FAILED: no $package in the SBOM for $platform"; exit 1; }
  done
  echo "ok: $platform, $(jq --arg os "$platform" '.[$os].SPDX.packages | length' <<<"$sbom") packages"
done
