#!/usr/bin/env bash
# Downloads the pinned third-party browser code into static/.
# Run it with: go generate ./assets
set -euo pipefail

htmx_version=2.0.4
htmx_sha256=e209dda5c8235479f3166defc7750e1dbcd5a5c1808b7792fc2e6733768fb447

novnc_version=1.6.0
# Checksum of the uncompressed tar: GitHub can recompress its archives.
novnc_tar_sha256=66c40fd986387c84db7040c9504e7e8ffc905ec572df96f8bad353fab27eb94d

cd "$(dirname "$0")/static"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

curl -fsSL --retry 3 -o "$tmp/htmx.js" "https://unpkg.com/htmx.org@$htmx_version/dist/htmx.min.js"
echo "$htmx_sha256  $tmp/htmx.js" | shasum -a 256 -c -

curl -fsSL --retry 3 "https://github.com/novnc/noVNC/archive/refs/tags/v$novnc_version.tar.gz" | gunzip > "$tmp/novnc.tar"
echo "$novnc_tar_sha256  $tmp/novnc.tar" | shasum -a 256 -c -
tar -xf "$tmp/novnc.tar" -C "$tmp"

rm -rf htmx-* novnc-*
mv "$tmp/htmx.js" "htmx-$htmx_version.min.js"
mkdir -p "novnc-$novnc_version/docs"
mv "$tmp/noVNC-$novnc_version"/{core,vendor,LICENSE.txt} "novnc-$novnc_version/"
mv "$tmp/noVNC-$novnc_version/docs/LICENSE.MPL-2.0" "novnc-$novnc_version/docs/"
