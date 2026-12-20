#!/usr/bin/env bash
# Creates the GitHub release of an existing tag whose image is published, or
# updates it: changelog, image details, contributors, pull requests, SBOM files.
# Usage: github-release.sh <version, without v>
# DRY_RUN=1 prints the notes instead. Needs gh, jq and docker buildx.
set -euo pipefail
version=$1 tag=v$1
repo=${GITHUB_REPOSITORY:-khzied/logstash-exporter}
image=${IMAGE:-ghcr.io/$repo}
here=$(dirname "$0")
tmp=$(mktemp -d)
trap 'rm -r "$tmp"' EXIT

git rev-parse -q --verify "refs/tags/$tag" >/dev/null || { echo "no tag $tag" >&2; exit 1; }
previous=$(git describe --tags --abbrev=0 --match 'v*' "$tag^" 2>/dev/null || true)
changelog=$("$here/changelog.sh" "$version")
digest=$(docker buildx imagetools inspect "$image:$version" --format '{{ json .Manifest }}' | jq -er .digest)

# Images published without an SBOM get no SBOM files.
sbom=$(docker buildx imagetools inspect "$image:$version" --format '{{ json .SBOM }}')
files=()
for arch in amd64 arm64; do
  file=$tmp/logstash-exporter_${version}_linux_$arch.spdx.json
  if jq -e --arg p "linux/$arch" '.[$p].SPDX // empty' <<<"$sbom" >"$file"; then files+=("$file"); fi
done

# Commit authors by GitHub login, or by name if the email is not linked to one.
if [ -n "$previous" ]; then
  commits=$(gh api --paginate "repos/$repo/compare/$previous...$tag" --jq '.commits[]')
else
  commits=$(gh api --paginate "repos/$repo/commits?sha=$tag" --jq '.[]')
fi
contributors=$(jq -rs 'map(if .author.login then "@" + .author.login else .commit.author.name end)
  | group_by(.) | sort_by(-length)[] | "- \(.[0]) (\(length) commit\(if length > 1 then "s" else "" end))"' <<<"$commits")

# Pull requests, new contributors and the link to the full diff.
generated=$(gh api "repos/$repo/releases/generate-notes" -f tag_name="$tag" \
  ${previous:+-f previous_tag_name="$previous"} --jq .body)

{
  echo "$changelog"
  cat <<MD

## Image

\`\`\`
docker pull $image:$version
\`\`\`

| | |
|---|---|
| Digest | \`$digest\` |
| Platforms | linux/amd64, linux/arm64 |
| Commit | $(git rev-parse "$tag^{commit}") |
| SBOM | $([ ${#files[@]} -gt 0 ] && echo "SPDX, in the image and attached below" || echo "none") |

Compatible Logstash versions are listed in the [README](https://github.com/$repo/blob/$tag/README.md#compatible-logstash-versions).

## Contributors

$contributors

$generated
MD
} >"$tmp/notes.md"

if [ -n "${DRY_RUN:-}" ]; then
  cat "$tmp/notes.md"
  echo "--- files:"; for f in ${files[@]+"${files[@]}"}; do basename "$f"; done
  exit
fi

if gh release view "$tag" -R "$repo" >/dev/null 2>&1; then
  gh release edit "$tag" -R "$repo" --title "$tag" --notes-file "$tmp/notes.md"
else
  pre=(); [[ $version == *-* ]] && pre=(--prerelease)
  gh release create "$tag" -R "$repo" --verify-tag --title "$tag" --notes-file "$tmp/notes.md" ${pre[@]+"${pre[@]}"}
fi
if [ ${#files[@]} -gt 0 ]; then gh release upload "$tag" -R "$repo" --clobber "${files[@]}"; fi
