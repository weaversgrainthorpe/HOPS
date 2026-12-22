#!/usr/bin/env bash
# Tests for packaging/install.sh's upgrade and install, without root, systemd
# or a network.
#
#   packaging/test/run-tests.sh
#
# Runs a copy of install.sh whose fixed places (/opt/hops, /var/lib/hops,
# /etc/systemd/system, the hops user, the waits) point into a scratch folder,
# with stub systemctl/journalctl/curl/id/ip/ss/dpkg/sleep commands first on
# PATH. The "HOPS" it installs is a file; the systemctl stub records which one
# runs, and the curl stub answers /api/health the way that HOPS would, poll by
# poll, from the case's STUB_SCENARIO:
#
#   silent         nothing answers (connection refused)
#   updating:<s>   {"status":"updating","seconds":<s>} (HOPS's "HOPS is updating" page)
#   cant           {"status":"unavailable"} (HOPS's "can't start safely" page)
#   ok             {"status":"ok","version":<STUB_NEW_VERSION>}
#   …+touch        the poll also changes the database (the conversion writes)
#   …+backup       the poll also leaves the safety backup in backups/
#   …+kill:<SIG>   the poll also sends install.sh SIG (TERM: a stop; HUP: a
#                  dropped SSH session; Ctrl+C can't reach a background job)
#
# The last word repeats. STUB_* variables are test-harness plumbing only.
# shellcheck disable=SC2016  # stub bodies are single-quoted on purpose
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
INSTALL_SH="$HERE/../install.sh"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
stubs="$work/stubs"
mkdir -p "$stubs" "$work/served" "$work/run-systemd"

me=$(id -un)
# The copy under test: only its fixed places and waits differ.
script="$work/install.sh"
sed -e "s|^INSTALL_DIR=/opt/hops$|INSTALL_DIR=$work/root/opt/hops|" \
    -e "s|^DATA_DIR=/var/lib/hops$|DATA_DIR=$work/root/var/lib/hops|" \
    -e "s|^UNIT_FILE=/etc/systemd/system/hops.service$|UNIT_FILE=$work/root/etc/systemd/system/hops.service|" \
    -e "s|^SVC_USER=hops$|SVC_USER=$me|" \
    -e "s|^HEALTH_TIMEOUT=60$|HEALTH_TIMEOUT=3|" \
    -e "s|^UPDATING_SAY_EVERY=60$|UPDATING_SAY_EVERY=0|" \
    -e "s|\[\[ -d /run/systemd/system \]\]|[[ -d $work/run-systemd ]]|" \
    "$INSTALL_SH" > "$script"
for want in "INSTALL_DIR=$work/root/opt/hops" "DATA_DIR=$work/root/var/lib/hops" "SVC_USER=$me" \
            "HEALTH_TIMEOUT=3" "UPDATING_SAY_EVERY=0" "[[ -d $work/run-systemd ]]" \
            "UNIT_FILE=$work/root/etc/systemd/system/hops.service"; do
  grep -qF -- "$want" "$script" || { echo "FAIL: install.sh no longer has the line this harness rewrites to: $want"; exit 1; }
done
ROOT="$work/root"
BIN="$ROOT/opt/hops/hops"
DATA="$ROOT/var/lib/hops"
UNIT="$ROOT/etc/systemd/system/hops.service"

# What the fake download server holds: the new "HOPS".
printf '#!/bin/sh\n# fake hops NEW\n' > "$work/served/hops-linux-amd64"
(cd "$work/served" && sha256sum hops-linux-amd64 > SHA256SUMS)

stub() { # stub <name> <body>
  { echo '#!/usr/bin/env bash'
    echo 'echo "$(basename "$0") $*" >> "$STUB_LOG"'
    echo "$2"
  } > "$stubs/$1"
  chmod +x "$stubs/$1"
}

# The service: its state in files (active, enabled, which binary runs).
stub systemctl '
svc=$STUB_DIR/svc
bin=$STUB_ROOT/opt/hops/hops
unit=$STUB_ROOT/etc/systemd/system/hops.service
args=" $* "
case "$1" in
  show)
    if [[ $args == *" FragmentPath "* ]]; then [[ -e $unit ]] && echo "$unit"; exit 0; fi
    if [[ $args == *" ExecStart "* ]]; then [[ -e $unit ]] && echo "ExecStart={ path=$bin ; argv[]=$bin --data $STUB_ROOT/var/lib/hops ; }"; exit 0; fi
    exit 0 ;;
  is-active) [[ -e $svc.active ]] ;;
  is-enabled) [[ -e $svc.enabled ]] ;;
  enable) touch "$svc.enabled" ;;
  disable) rm -f "$svc.enabled"; [[ $args == *" --now "* ]] && rm -f "$svc.active" "$svc.running"; exit 0 ;;
  stop)
    if [[ -n ${STUB_KILL_ON_STOP:-} && -e $svc.active ]] && grep -q OLD "$bin" 2>/dev/null; then
      kill -s "$STUB_KILL_ON_STOP" "$(cat "$STUB_DIR/pid")"
    fi
    # The new HOPS began writing just as it was stopped.
    if [[ ${STUB_TOUCH_ON_STOP:-} == 1 && $(cat "$svc.running" 2>/dev/null) == NEW ]]; then echo stop >> "$STUB_ROOT/var/lib/hops/hops.db"; fi
    rm -f "$svc.active" "$svc.running" ;;
  start|restart)
    touch "$svc.active"
    if grep -q NEW "$bin" 2>/dev/null; then echo NEW > "$svc.running"; else echo OLD > "$svc.running"; fi
    echo 0 > "$STUB_DIR/polls" ;;
  daemon-reload|status) exit 0 ;;
esac'
stub journalctl 'echo "(the last lines of HOPS'"'"'s log)"'
stub curl '
out=""; url=""
while [[ $# -gt 0 ]]; do
  case $1 in -o) out=$2; shift 2 ;; --retry|--connect-timeout|--max-time|--proto|--proto-redir|--noproxy) shift 2 ;; -*) shift ;; *) url=$1; shift ;; esac
done
case $url in
  */api/health) ;;
  */hops-linux-amd64|*/SHA256SUMS) cp "$STUB_DIR/served/${url##*/}" "$out"; exit 0 ;;
  *) echo "curl stub: unknown url $url" >&2; exit 22 ;;
esac
svc=$STUB_DIR/svc
[[ -e $svc.active ]] || { echo "curl: (7) Failed to connect" >&2; exit 7; }
if [[ $(cat "$svc.running") == OLD ]]; then echo "{\"status\":\"ok\",\"version\":\"3.1.0\"}"; exit 0; fi
n=$(cat "$STUB_DIR/polls"); echo $((n + 1)) > "$STUB_DIR/polls"
read -r -a words <<< "$STUB_SCENARIO"
w=${words[$n]:-${words[${#words[@]}-1]}}
IFS=+ read -r -a parts <<< "$w"
for x in "${parts[@]:1}"; do
  case $x in
    touch) echo "converted $n" >> "$STUB_ROOT/var/lib/hops/hops.db" ;;
    backup) mkdir -p "$STUB_ROOT/var/lib/hops/backups"; : > "$STUB_ROOT/var/lib/hops/backups/hops-backup-20261222T101500Z_pre-upgrade-to-3.2.0.db.gz" ;;
    kill:*) kill -s "${x#kill:}" "$(cat "$STUB_DIR/pid")" ;;
  esac
done
case ${parts[0]} in
  silent) echo "curl: (7) Failed to connect" >&2; exit 7 ;;
  updating:*) echo "{\"status\":\"updating\",\"seconds\":${parts[0]#updating:}}" ;;
  cant) echo "{\"status\":\"unavailable\"}" ;;
  ok) echo "{\"status\":\"ok\",\"version\":\"${STUB_NEW_VERSION:-3.2.0}\",\"uptime\":1}" ;;
esac'
stub id 'if [[ ${1:-} == -u && $# == 1 ]]; then echo 0; else /usr/bin/id "$@"; fi'
stub ip 'echo "1.1.1.1 via 192.0.2.1 dev eth0 src 192.0.2.10 uid 1000"'
stub ss 'exit 0'
stub dpkg 'echo amd64'
stub systemd-detect-virt 'echo none; exit 1'
stub sleep '/bin/sleep 0.05'

pass=0 failn=0
ok()   { echo "PASS: $1"; pass=$((pass + 1)); }
bad()  { echo "FAIL: $1"; failn=$((failn + 1)); }

# A HOPS installed by install.sh, running 3.1 on its data.
installed() {
  rm -rf "$ROOT" "$work"/svc.* && mkdir -p "$ROOT/opt/hops" "$DATA" "$(dirname "$UNIT")"
  printf '#!/bin/sh\n# fake hops OLD\n' > "$BIN"
  chmod 0755 "$BIN"
  printf '# Written by HOPS install.sh (unit template 2).\nExecStart=%s --data %s\n' "$BIN" "$DATA" > "$UNIT"
  echo "data as 3.1 left it" > "$DATA/hops.db"
  echo 18480 > "$DATA/.last-port"
  touch "$work/svc.active" "$work/svc.enabled"
  echo OLD > "$work/svc.running"
}
# Nothing installed yet.
bare() { rm -rf "$ROOT" "$work"/svc.* && mkdir -p "$ROOT/etc/systemd/system"; }

# runit <name> <expected-rc> <args...> — install.sh with the stubs, in the
# background (so a stub can signal it); output in $work/<name>.out.
runit() {
  local name=$1 want=$2; shift 2
  : > "$work/$name.log"
  echo 0 > "$work/polls"
  local rc=0
  env PATH="$stubs:$PATH" STUB_LOG="$work/$name.log" STUB_DIR="$work" STUB_ROOT="$ROOT" \
    STUB_SCENARIO="${STUB_SCENARIO:-ok}" STUB_NEW_VERSION="${STUB_NEW_VERSION:-3.2.0}" \
    STUB_KILL_ON_STOP="${STUB_KILL_ON_STOP:-}" STUB_TOUCH_ON_STOP="${STUB_TOUCH_ON_STOP:-}" \
    bash "$script" --url http://192.0.2.50:8099 "$@" < /dev/null > "$work/$name.out" 2>&1 &
  echo $! > "$work/pid"
  wait $! || rc=$?
  if [[ $rc != "$want" ]]; then
    bad "$name: exit $rc, wanted $want"; sed 's/^/    /' "$work/$name.out"; return 1
  fi
  return 0
}
has()    { grep -qF -- "$2" "$work/$1.out" || { bad "$1: the output lacks: $2"; sed 's/^/    /' "$work/$1.out"; return 1; }; }
hasnt()  { ! grep -qF -- "$2" "$work/$1.out" || { bad "$1: the output unexpectedly has: $2"; return 1; }; }
runs()   { [[ $(cat "$work/svc.running" 2>/dev/null) == "$2" && -e $work/svc.active ]] || { bad "$1: $2 HOPS is not the one running"; return 1; }; }
placed() { grep -q "$2" "$BIN" || { bad "$1: $BIN is not the $2 binary"; return 1; }; }

echo "== syntax + shellcheck"
if bash -n "$INSTALL_SH"; then ok "bash -n"; else bad "bash -n"; fi
if command -v shellcheck >/dev/null; then
  if shellcheck "$INSTALL_SH" "$0"; then ok "shellcheck"; else bad "shellcheck"; fi
else
  bad "shellcheck not installed"
fi

echo "== a new install: the first password"
bare
if STUB_SCENARIO="silent ok" runit fresh 0; then
  t=fresh
  has $t "HOPS installed and healthy." && has $t "Open HOPS:  http://192.0.2.10:8080" &&
  has $t "type the password admin. HOPS then asks you to choose a password of your own." &&
  runs $t NEW && ok $t
fi

echo "== a new install that never answers is undone, as before"
bare
if STUB_SCENARIO="silent" runit fresh_fails 1; then
  t=fresh_fails
  if has $t "install FAILED" && has $t "The service was disabled and removed"; then
    if [[ ! -e $UNIT && ! -e $BIN ]]; then ok $t; else bad "$t: the service or binary was left"; fi
  fi
fi

echo "== upgrade: HOPS updates its data, install.sh waits and says so, then it is ready"
installed
if STUB_SCENARIO="silent updating:3+backup+touch updating:70 updating:150 ok" runit up_updating 0; then
  t=up_updating
  has $t "HOPS is updating your data before it opens. This can take several minutes on a small computer; install.sh waits until it is ready." &&
  has $t "You can stop install.sh (Ctrl+C) at any time: HOPS goes on updating by itself." &&
  has $t "HOPS is still updating your data (1 minute so far) ..." &&
  has $t "HOPS is still updating your data (2 minutes so far) ..." &&
  hasnt $t "taking longer than usual" && hasnt $t "rolling back" && has $t "HOPS upgraded and healthy." &&
  hasnt $t "type the password admin" &&
  placed $t NEW && runs $t NEW && ok $t
fi

echo "== upgrade: updating past 10 minutes says where HOPS's log is"
installed
if STUB_SCENARIO="updating:5 updating:601+touch ok" runit up_long 0; then
  t=up_long
  has $t "This is taking longer than usual. HOPS's log says what it is doing: sudo journalctl -u hops -f" &&
  placed $t NEW && ok $t
fi

echo "== upgrade: the new HOPS never answers and never touched the data: rolled back, as before"
installed
if STUB_SCENARIO="silent" runit up_silent 1; then
  t=up_silent
  has $t "rolling back to the previous binary and unit (your data was not changed)" &&
  has $t "upgrade FAILED and was rolled back" && has $t "The previous HOPS is running again" &&
  placed $t OLD && runs $t OLD && ok $t
fi

echo "== upgrade: the new HOPS never answers but has changed the data: left in place"
installed
if STUB_SCENARIO="silent+touch silent" runit up_silent_touched 1; then
  t=up_silent_touched
  has $t "and it has begun changing your data." &&
  has $t "The new HOPS was left in place, not put back to the previous version: it has begun updating your data, and the previous version may not be able to read it." &&
  has $t "Your data is safe: HOPS changes nothing until it has made a safety backup of it, in $DATA/backups." &&
  has $t "What to do: wait a few minutes, then open http://192.0.2.10:18480. If it doesn't open, HOPS's log says why: sudo journalctl -u hops -n 50" &&
  hasnt $t "rolling back" && placed $t NEW && runs $t NEW && ok $t
fi

echo "== upgrade: it begins changing the data just as install.sh stops it: started again, left in place"
installed
if STUB_SCENARIO="silent" STUB_TOUCH_ON_STOP=1 runit up_stop_race 1; then
  t=up_stop_race
  has $t "The new HOPS was left in place" && hasnt $t "rolling back" &&
  placed $t NEW && runs $t NEW && ok $t
fi

echo "== upgrade: updating, then silent: left in place"
installed
if STUB_SCENARIO="updating:5 silent" runit up_updating_silent 1; then
  t=up_updating_silent
  has $t "HOPS stopped answering for 3 seconds while it was updating your data." &&
  has $t "The new HOPS was left in place" && placed $t NEW && runs $t NEW && ok $t
fi

echo "== upgrade: updating, then the \"can't start safely\" page: left in place, names the safety backup"
installed
if STUB_SCENARIO="updating:5+backup cant" runit up_updating_cant 1; then
  t=up_updating_cant
  has $t "HOPS began updating your data, then stopped: it says it can't start safely." &&
  has $t "Your data as it was before is safe: HOPS kept it in the safety backup $DATA/backups/hops-backup-20261222T101500Z_pre-upgrade-to-3.2.0.db.gz." &&
  has $t "What to do: open http://192.0.2.10:18480 and sign in: the page says what went wrong and what to do next." &&
  placed $t NEW && runs $t NEW && ok $t
fi

echo "== upgrade: the \"can't start safely\" page before any change: rolled back"
installed
if STUB_SCENARIO="cant" runit up_cant 1; then
  t=up_cant
  has $t "HOPS said it can't start safely on your data, before it changed anything (its log lines above say why) — rolling back" &&
  placed $t OLD && runs $t OLD && ok $t
fi

echo "== upgrade: another version answers, after changing the data: left in place"
installed
if STUB_SCENARIO="ok+touch" runit up_wrong_version 1 --version 3.2.1; then
  t=up_wrong_version
  has $t "(expected version 3.2.1)" && has $t "The new HOPS was left in place" && placed $t NEW && ok $t
fi

echo "== upgrade: stopped (TERM) while HOPS updates: HOPS goes on, never the previous version"
installed
if STUB_SCENARIO="updating:4 updating:6+kill:TERM updating:8" runit up_stopped_updating 143; then
  t=up_stopped_updating
  has $t "install.sh was stopped (exit 143) after the new HOPS had begun updating your data. HOPS was left running and goes on by itself" &&
  has $t "Nothing else to do: open http://192.0.2.10:18480 in a few minutes. It says \"HOPS is updating\" until it is ready, then opens HOPS." &&
  grep -qF "after the new HOPS had begun updating your data" "$ROOT/opt/hops/install-interrupted.log" &&
  placed $t NEW && runs $t NEW && ok $t
fi

echo "== upgrade: the SSH session drops (HUP) while HOPS updates: the same"
installed
if STUB_SCENARIO="updating:4 updating:8+kill:HUP updating:9" runit up_hup_updating 129; then
  t=up_hup_updating
  has $t "install.sh was stopped (exit 129) after the new HOPS had begun updating your data." &&
  placed $t NEW && runs $t NEW && ok $t
fi

echo "== upgrade: stopped before the new HOPS started: the previous one back, as before"
installed
if STUB_KILL_ON_STOP=TERM runit up_stopped_before 143; then
  t=up_stopped_before
  has $t "the upgrade stopped part-way (exit 143) — putting the previous HOPS back." &&
  has $t "The upgrade did NOT happen, and your data was not changed." &&
  placed $t OLD && runs $t OLD && ok $t
fi

echo "== upgrade: stopped while the new HOPS was silent and hadn't touched the data: the previous one back"
installed
if STUB_SCENARIO="silent silent+kill:TERM silent" runit up_stopped_silent 143; then
  t=up_stopped_silent
  has $t "the upgrade stopped part-way (exit 143) — putting the previous HOPS back." &&
  placed $t OLD && runs $t OLD && ok $t
fi

echo
echo "$pass passed, $failn failed"
(( failn == 0 ))
