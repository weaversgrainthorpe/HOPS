#!/usr/bin/env bash
# Tests for packaging/install.sh and packaging/install.ps1. They need Docker.
#
#   packaging/test/run-tests.sh
#
# install.sh is never run on this computer itself. Each group runs in a container of its own that is thrown away, as root,
# without a network, and with nothing of this computer but the folder packaging/, read-only (in-container.sh). What the
# HOPS program does with the options is tested in backend/internal/selfinstall and backend/cmd/hops.
# install.ps1 is only read here (check-install-ps1.py): running it takes a Windows computer, where
# run-install-ps1.ps1 does it.
set -uo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
PACKAGING="$(cd "$HERE/.." && pwd)"
INSTALL_SH="$PACKAGING/install.sh"
IMAGE=hops-install-test:$(sha256sum "$HERE/Dockerfile" | cut -c1-12)
OLD_BASH=bash:3.2@sha256:cf0cad9724a4ef6abc3a94e83bb3b7622770ed3063f4a4827339c0ab62d2b643 # macOS has bash 3.2

pass=0 failn=0
ok()   { echo "PASS: $1"; pass=$((pass + 1)); }
bad()  { echo "FAIL: $1"; failn=$((failn + 1)); }

echo "== syntax + shellcheck"
for f in "$INSTALL_SH" "$HERE"/*.sh; do
  if bash -n "$f"; then ok "bash -n ${f##*/}"; else bad "bash -n ${f##*/}"; fi
done
if command -v shellcheck >/dev/null; then
  if shellcheck "$INSTALL_SH" "$HERE"/*.sh; then ok "shellcheck"; else bad "shellcheck"; fi
else
  bad "shellcheck not installed"
fi

echo "== install.sh and the HOPS program agree"
# The line that tells a HOPS with hops install from an older one, which must never be run.
word=$(sed -n 's/^INSTALLS_ITSELF="\(.*\)"$/\1/p' "$INSTALL_SH")
if [[ -n $word ]] && grep -qxF "  $word" "$PACKAGING/../backend/cmd/hops/install.go"; then
  ok "what install.sh looks for in the program is in its source"
else
  bad "install.sh looks for \"$word\" in the program, and that isn't a line of installUsage in backend/cmd/hops/install.go"
fi

echo "== install.ps1, by its text"
ps1=$(python3 "$HERE/check-install-ps1.py" 2>&1); rc=$?
printf '%s\n' "$ps1"
p=$(grep -c '^PASS: ' <<< "$ps1"); f=$(grep -c '^FAIL: ' <<< "$ps1")
pass=$((pass + p)); failn=$((failn + f))
if (( rc != 0 && f == 0 || p + f == 0 )); then bad "check-install-ps1.py didn't come to its end (exit code $rc)"; fi

if ! docker version >/dev/null 2>&1; then
  echo "FAIL: Docker can't be used here, so install.sh itself wasn't tested."
  exit 1
fi

if ! docker image inspect "$IMAGE" >/dev/null 2>&1; then
  echo "== the image of the tests is built, once"
  docker build -q -t "$IMAGE" - < "$HERE/Dockerfile" || { echo "FAIL: the image of packaging/test/Dockerfile couldn't be built, so install.sh itself wasn't tested."; exit 1; }
fi

# in_container <what this is> <image> <file> <groups> [docker option]... They all run at the same time.
outputs=$(mktemp -d) names=() runs=()
trap 'rm -rf "$outputs"' EXIT
in_container() {
  local what=$1 image=$2 file=$3 groups=$4; shift 4
  # shellcheck disable=SC2086  # the groups are separate words
  docker run --rm --network none --add-host github.com:127.0.0.1 --env HOPS_THROWAWAY=yes -v "$PACKAGING:/packaging:ro" "$@" \
    "$image" bash "/packaging/test/$file" $groups > "$outputs/${#runs[@]}" 2>&1 &
  names+=("$what") runs+=($!)
}
in_container "the options" "$IMAGE" in-container.sh options
in_container "this computer" "$IMAGE" in-container.sh computer
in_container "the download, with curl" "$IMAGE" in-container.sh curl
in_container "the download, with wget" "$IMAGE" in-container.sh wget
in_container "the download" "$IMAGE" in-container.sh download
in_container "hops install is called" "$IMAGE" in-container.sh called
in_container "in a terminal" "$IMAGE" in-container.sh terminal
in_container "/opt is noexec" "$IMAGE" in-container.sh noexec --tmpfs /opt:rw,noexec,mode=755
in_container "/opt is read-only" "$IMAGE" in-container.sh readonly --tmpfs /opt:ro,exec,mode=755
in_container "/opt is full" "$IMAGE" in-container.sh full --tmpfs /opt:rw,exec,mode=755,size=2m
in_container "bash 3.2" "$OLD_BASH" in-old-bash.sh ""

for i in "${!runs[@]}"; do
  rc=0; wait "${runs[i]}" || rc=$?
  echo "== ${names[i]}"
  cat "$outputs/$i"
  p=$(grep -c '^PASS: ' "$outputs/$i"); f=$(grep -c '^FAIL: ' "$outputs/$i")
  pass=$((pass + p)); failn=$((failn + f))
  if ! grep -q "^in the container: $p passed, $f failed$" "$outputs/$i" || (( rc != 0 && f == 0 )); then bad "${names[i]}: it didn't come to its end (exit code $rc)"; fi
done

echo
echo "$pass passed, $failn failed"
(( failn == 0 ))
