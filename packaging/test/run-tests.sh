#!/usr/bin/env bash
# Tests for packaging/install.sh. They need Docker.
#
#   packaging/test/run-tests.sh
#
# install.sh is never run on this computer itself. Each group runs in a container of its own that is thrown away, as root,
# without a network, and with nothing of this computer but the folder packaging/, read-only (in-container.sh). What the
# HOPS program does with the options is tested in backend/internal/selfinstall and backend/cmd/hops.
set -uo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
PACKAGING="$(cd "$HERE/.." && pwd)"
INSTALL_SH="$PACKAGING/install.sh"
# Debian 12 with curl, wget, sudo, openssl and Python; and bash 3.2, which macOS has.
IMAGE=mcr.microsoft.com/devcontainers/python:3.12-bookworm
OLD_BASH=bash:3.2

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
# The word that tells a HOPS with hops install from an older one, which must never be run.
word=$(sed -n 's/^INSTALLS_ITSELF="\(.*\)"$/\1/p' "$INSTALL_SH")
if [[ -n $word ]] && grep -qE "^[[:space:]]*WorkCommand[[:space:]]*= \"$word\"" "$PACKAGING/../backend/internal/selfinstall/session.go"; then
  ok "the word that install.sh looks for in the program is in its source"
else
  bad "install.sh looks for the word \"$word\" in the program, and WorkCommand in backend/internal/selfinstall/session.go isn't that"
fi

if ! docker version >/dev/null 2>&1; then
  echo "FAIL: Docker can't be used here, so install.sh itself wasn't tested."
  exit 1
fi

# in_container <what this is> <image> <file> <groups> [docker option]...
in_container() {
  local what=$1 image=$2 file=$3 groups=$4 out rc=0; shift 4
  echo "== $what"
  # shellcheck disable=SC2086  # the groups are separate words
  out=$(docker run --rm --network none --add-host github.com:127.0.0.1 --env HOPS_THROWAWAY=yes -v "$PACKAGING:/packaging:ro" "$@" \
    "$image" bash "/packaging/test/$file" $groups 2>&1) || rc=$?
  printf '%s\n' "$out"
  local p f
  p=$(printf '%s\n' "$out" | grep -c '^PASS: ')
  f=$(printf '%s\n' "$out" | grep -c '^FAIL: ')
  pass=$((pass + p)); failn=$((failn + f))
  if ! grep -q "^in the container: $p passed, $f failed$" <<< "$out" || (( rc != 0 && f == 0 )); then bad "$what: it didn't come to its end (exit code $rc)"; fi
}
in_container "the options" "$IMAGE" in-container.sh options
in_container "this computer" "$IMAGE" in-container.sh computer
in_container "the download" "$IMAGE" in-container.sh download
in_container "hops install is called" "$IMAGE" in-container.sh called
in_container "in a terminal" "$IMAGE" in-container.sh terminal
in_container "/opt is noexec" "$IMAGE" in-container.sh noexec --tmpfs /opt:rw,noexec,mode=755
in_container "/opt and /var/lib are noexec" "$IMAGE" in-container.sh noexec_all --tmpfs /opt:rw,noexec,mode=755 --tmpfs /var/lib:rw,noexec,mode=755
in_container "/opt is full" "$IMAGE" in-container.sh full --tmpfs /opt:rw,exec,mode=755,size=2m
in_container "bash 3.2" "$OLD_BASH" in-old-bash.sh ""

echo
echo "$pass passed, $failn failed"
(( failn == 0 ))
