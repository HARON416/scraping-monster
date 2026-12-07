#!/usr/bin/env bash
set -euo pipefail

# Build from a checkout of the exact upstream revision used by Mapscout.
source_dir=${1:?Pass the path to a google-maps-scraper v1.21.0 checkout}
revision=$(git -C "$source_dir" rev-parse HEAD)
if [[ "$revision" != 3176636ab1177d2532f2435a52d3455228d7f2a8 ]]; then
  printf 'Expected upstream revision 3176636ab1177d2532f2435a52d3455228d7f2a8, got %s\n' "$revision" >&2
  exit 1
fi
project_dir=$(cd "$(dirname "$0")/.." && pwd)
build_dir=$(mktemp -d "${TMPDIR:-/tmp}/mapscout-scraper-build.XXXXXXXX")
trap 'rm -rf "$build_dir"' EXIT
git -C "$source_dir" archive "$revision" | tar -x -C "$build_dir"
# Patch the pinned scraper and its pinned queue dependency in an isolated copy.
patch -d "$build_dir" -p1 < "$project_dir/patches/upstream/streaming.patch"
scrapemate_dir=$(cd "$build_dir" && go list -m -f '{{.Dir}}' github.com/gosom/scrapemate)
if [[ -z "$scrapemate_dir" ]]; then
  (cd "$build_dir" && go mod download github.com/gosom/scrapemate)
  scrapemate_dir=$(cd "$build_dir" && go list -m -f '{{.Dir}}' github.com/gosom/scrapemate)
fi
cp -R "$scrapemate_dir" "$build_dir/.scrapemate"
chmod -R u+w "$build_dir/.scrapemate"
patch -d "$build_dir/.scrapemate" -p1 < "$project_dir/patches/upstream/scrapemate-streaming.patch"
patch -d "$build_dir/.scrapemate" -p1 < "$project_dir/patches/upstream/scrapemate-urls.patch"
(cd "$build_dir" && go mod edit -replace github.com/gosom/scrapemate=./.scrapemate)
mkdir -p "$project_dir/bin"
cd "$build_dir"
go build -buildvcs=false -o "$project_dir/bin/mapscout-patched-scraper" .
printf 'Built %s\n' "$project_dir/bin/mapscout-patched-scraper"
