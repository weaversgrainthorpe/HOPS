#!/usr/bin/env bash
# Minifies the packaged Dashboard Icons with svgo, keeping only copies that draw
# the same: every icon is rendered at 64 px before and after (librsvg) and
# compared pixel by pixel (backend/tools/iconminify); an icon that differs
# beyond a tiny tolerance, fails to render, or isn't smaller keeps its
# original. The chosen icons are packed again (gzip, frontend/scripts/pack-gzip.mjs).
#
#   scripts/minify-dashboard-icons.sh
#
# Needs: Node (svgo is fetched by npx at the pinned version), Go, rsvg-convert.
# hops.svg is left alone (scripts/build-icons.sh writes and checks it).
# Any failure stops the script before an icon is replaced.
#
# After adding, removing or renaming Dashboard Icons, also re-run
# frontend/scripts/generate-dashboard-icon-categories.mjs with a fresh metadata.json from
# homarr-labs/dashboard-icons (its header says how), so the "Dashboard Icons category" list
# matches the icons shipped (a vitest test names any icon it lists that is no longer shipped).
set -euo pipefail

SVGO_VERSION=4.0.0
REPO_DIR="$(cd "$(dirname "$0")/.." && pwd)"
source "$REPO_DIR/scripts/lib/node.sh" || exit 1
icons="$REPO_DIR/backend/internal/assets/dashboard-icons"
command -v rsvg-convert >/dev/null || { echo "✗ rsvg-convert is needed (Debian/Ubuntu: apt install librsvg2-bin)" >&2; exit 1; }

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/orig" "$work/min" "$work/out"

# The icons as plain SVG (hops.svg excluded).
for f in "$icons"/*.svg.gz "$icons"/*.svg; do
  [[ -e $f ]] || continue
  name=$(basename "$f" .gz)
  [[ $name == hops.svg ]] && continue
  if [[ $f == *.gz ]]; then gzip -dc "$f" > "$work/orig/$name"; else cp "$f" "$work/orig/$name"; fi
done
echo "==> svgo $SVGO_VERSION on $(ls "$work/orig" | wc -l) icons"
# preset-default keeps viewBox, title and desc in svgo 4. svgo stops at the first
# file it can't parse: that icon is set aside (it keeps its original, as
# iconminify does for any icon without a copy) and svgo runs again.
mkdir -p "$work/todo"
cp "$work/orig"/*.svg "$work/todo/"
for attempt in $(seq 1 50); do
  if npx --yes "svgo@$SVGO_VERSION" --multipass --quiet -f "$work/todo" -o "$work/min" 2> "$work/svgo.err"; then
    break
  fi
  bad=$(grep -oE "$work/todo/[^:]+\.svg" "$work/svgo.err" | head -1 || true)
  [[ -n $bad && -f $bad ]] || { cat "$work/svgo.err" >&2; echo "✗ svgo failed" >&2; exit 1; }
  echo "  svgo can't read $(basename "$bad") ($(grep -oE 'SvgoParserError: .*' "$work/svgo.err" | sed 's/.*: //' | head -1)); it keeps its original"
  rm -f "$bad" "$work/min/$(basename "$bad")"
  [[ $attempt == 50 ]] && { echo "✗ svgo can't read 50 icons: stopping" >&2; exit 1; }
done

echo "==> Rendering before and after, keeping the copies that draw the same"
(cd "$REPO_DIR/backend" && go run ./tools/iconminify -orig "$work/orig" -min "$work/min" -out "$work/out" -size 64)

echo "==> Packing and replacing"
node "$REPO_DIR/frontend/scripts/pack-gzip.mjs" "$work/out" --ext .svg --keep none
for f in "$work/out"/*; do
  name=$(basename "$f")
  plain=${name%.gz}
  rm -f "$icons/$plain" "$icons/$plain.gz"
  cp "$f" "$icons/$name"
done
# The icons changed: rebuild their light/dark index (which version suits a dark or a light background).
echo "==> Rebuilding the light/dark index"
node "$REPO_DIR/frontend/scripts/generate-icon-variants.mjs"
echo "Done. Commit the icons and frontend/src/lib/icons/icon-variants.ts."
