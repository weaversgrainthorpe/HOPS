# Sourced by the scripts that build the UI and put it inside the program (build.sh, build-rc.sh), from the repo root.
#
# 2 builds writing frontend/build at once leave the page of one with the scripts of the other: HOPS then opens to a
# blank page, and nothing else notices (Task 5.B1b, 2026-12-22: it failed 13 of the upgrade proof's 18 tests).

# ui_build_lock — waits until no other build that takes this lock is running in this folder, then holds it until the
# calling script ends (on descriptor 8, on the frontend folder itself: no lock file to leave behind).
ui_build_lock() {
  if ! command -v flock >/dev/null; then
    echo "Note: this computer has no flock command, so don't run another HOPS build in this folder until this one ends." >&2
    return 0
  fi
  exec 8<frontend || return 1
  if ! flock -n 8; then
    echo "Another HOPS build is running in this folder; waiting for it to finish ..." >&2
    flock 8 || return 1
  fi
}

# ui_build_matches <folder> — the built page and its scripts come from the same build: SvelteKit writes the build's
# version into the page and into _app/version.json, and every _app file the page names is there (as it is, or packed).
ui_build_matches() {
  local dir=$1 page scripts file missing=
  page=$(sed -nE 's/^[[:space:]]*version: "([^"]+)".*/\1/p' "$dir/index.html") || page= # not there: said below, and not the end of a script with set -e
  scripts=$(sed -nE 's/.*"version":"([^"]+)".*/\1/p' "$dir/_app/version.json") || scripts=
  for file in $(grep -oE '/_app/[^"]+' "$dir/index.html" | sort -u); do
    [[ -f $dir$file || -f $dir$file.gz ]] || missing+=" $file"
  done
  if [[ -z $page || $page != "$scripts" || -n $missing ]]; then
    echo "✗ The built page and its scripts don't come from the same build (page: ${page:-none}; scripts: ${scripts:-none}; missing:${missing:- none})," >&2
    echo "  so HOPS would open to a blank page. Was another build running in this folder? Let it finish, then build again." >&2
    return 1
  fi
}
