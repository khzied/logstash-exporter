#!/bin/sh
# Collects the licences that must ship with the binary: ours, Go's, and the
# licence and notice files of every module compiled in. Modules can bundle other
# people's code with its own licence, so the folder of each compiled package is
# searched, up to the module root. Fails if a module has no licence.
# Usage: licenses.sh <output directory>
set -eu
out=$1
mkdir -p "$out/go"
cp LICENSE "$out/LICENSE"
cp "$(go env GOROOT)/LICENSE" "$out/go/LICENSE"

packages=$(go list -deps -f '{{$dir := .Dir}}{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}} {{$dir}}{{end}}{{end}}' . | sort -u)
echo "$packages" | while read -r module root dir; do
  [ -n "$module" ] || continue
  while :; do
    to=$out/$module${dir#"$root"}
    mkdir -p "$to"
    find "$dir" -maxdepth 1 -type f \( -iname 'LICENSE*' -o -iname 'COPYING*' -o -iname 'NOTICE*' \) -exec cp -f {} "$to/" \;
    [ "$dir" != "$root" ] || break
    dir=$(dirname "$dir")
  done
  [ -n "$(find "$out/$module" -maxdepth 1 -type f ! -iname 'NOTICE*')" ] || { echo "no licence found for $module" >&2; exit 1; }
done
find "$out" -type d -empty -delete
