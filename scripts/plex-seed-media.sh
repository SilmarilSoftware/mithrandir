#!/usr/bin/env bash
# Generates the placeholder clips for the Railway Plex test server
# (docs/specs/real-plex-test-env.md, "Seed library").
#
# Reads testdata/plex-seed/manifest.json and writes one two-second black clip
# per film and per episode under testdata/plex-seed/media/<section path>/,
# named so Plex matches each file to a real public-domain title. Plex matches
# by file name, so the clips hold no footage at all. The output is committed;
# run this again only after editing the manifest. It needs ffmpeg and jq.
#
# Usage: scripts/plex-seed-media.sh [--check]
#   --check  fail if a clip the manifest names is missing, or a clip under
#            media/ is not in the manifest; writes nothing.
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
seed="$root/testdata/plex-seed"
manifest="$seed/manifest.json"
media="$seed/media"
check=false
[ "${1:-}" = "--check" ] && check=true

# One path per line, relative to media/: <section dir>/<file>. A section's
# path is /media/<dir> on the server.
want=$(jq -r '
  .sections[] | (.path | ltrimstr("/media/")) as $dir |
  .items[] | (.file // empty, (.episodes // [])[].file) | "\($dir)/\(.)"
' "$manifest" | sort)

if $check; then
  have=$(cd "$media" && find . -type f -name '*.mp4' | sed 's|^\./||' | sort)
  if [ "$want" != "$have" ]; then
    echo "testdata/plex-seed/media does not match the manifest:" >&2
    diff <(echo "$want") <(echo "$have") >&2 || true
    exit 1
  fi
  echo "plex-seed: $(echo "$want" | wc -l) clips match the manifest"
  exit 0
fi

rm -rf "$media"
while IFS= read -r rel; do
  out="$media/$rel"
  mkdir -p "$(dirname "$out")"
  # 160x90 black at 1 fps with silent mono audio: a few kilobytes. bitexact
  # and the SEI filter drop the encoder's version strings, so the same ffmpeg
  # writes the same bytes and re-running the script makes no diff.
  ffmpeg -nostdin -loglevel error -y \
    -f lavfi -i color=c=black:s=160x90:r=1 \
    -f lavfi -i anullsrc=r=8000:cl=mono \
    -t 2 -map_metadata -1 -fflags +bitexact \
    -c:v libx264 -preset veryslow -tune stillimage -pix_fmt yuv420p \
    -flags:v +bitexact -bsf:v filter_units=remove_types=6 \
    -c:a aac -b:a 8k -flags:a +bitexact \
    -movflags +faststart "$out"
done <<<"$want"
echo "plex-seed: wrote $(echo "$want" | wc -l) clips to testdata/plex-seed/media"
