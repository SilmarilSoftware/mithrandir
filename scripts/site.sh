#!/usr/bin/env bash
# Builds the homepage into OUT for GitHub Pages: site/ with {{version}},
# {{url}} and {{date}} filled in, the README's media from docs/media in
# media/, and the app's icons and fonts. The fonts come from web/'s packages,
# so run `make web-deps` first (make site does).
#
# usage: scripts/site.sh OUT VERSION URL
set -euo pipefail

out=$1 version=$2 url=$3
fonts=web/node_modules/@fontsource-variable
date=$(date -u +%F)

rm -rf "$out"
mkdir -p "$out/media" "$out/fonts"
cp site/* "$out/"
cp docs/media/* "$out/media/"
cp web/static/brand/favicon.svg web/static/brand/favicon.ico web/static/brand/apple-touch-icon.png "$out/"
cp "$fonts/inter/files/inter-latin-wght-normal.woff2" "$out/fonts/inter.woff2"
cp "$fonts/inter-tight/files/inter-tight-latin-wght-normal.woff2" "$out/fonts/inter-tight.woff2"
# Both fonts are under the SIL Open Font License, which travels with them.
cp "$fonts/inter/LICENSE" "$out/fonts/LICENSE-inter.txt"
cp "$fonts/inter-tight/LICENSE" "$out/fonts/LICENSE-inter-tight.txt"

for f in index.html sitemap.xml; do
  sed -e "s|{{version}}|$version|g" -e "s|{{url}}|$url|g" -e "s|{{date}}|$date|g" \
    "$out/$f" > "$out/$f.tmp"
  mv "$out/$f.tmp" "$out/$f"
done

if grep -l '{{' "$out/index.html" "$out/sitemap.xml"; then
  echo "a placeholder is left unfilled in the files above" >&2
  exit 1
fi
