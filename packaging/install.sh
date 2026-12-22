#!/usr/bin/env bash
# HOPS installer / upgrader for Linux (systemd). Run as root; --help for usage.
#
# The whole script is one main() called on the last line, so a truncated
# `curl | bash` download runs nothing. Every failure prints a clear message
# and exits non-zero.
set -euo pipefail

DEFAULT_URL="https://github.com/weaversgrainthorpe/HOPS/releases/latest/download"
RELEASE_URL_PREFIX="https://github.com/weaversgrainthorpe/HOPS/releases/download"
INSTALL_DIR=/opt/hops
BIN="$INSTALL_DIR/hops"
PREV="$INSTALL_DIR/hops.prev"
FAILED="$INSTALL_DIR/hops.failed"
DATA_DIR=/var/lib/hops
UNIT_FILE=/etc/systemd/system/hops.service
UNIT_PREV="$UNIT_FILE.prev"
SERVICE=hops
SVC_USER=hops
HEALTH_TIMEOUT=60
# While HOPS says it is updating its data (an upgrade converting it, on a small
# computer or a big setup), install.sh keeps waiting with no deadline, and says
# so this often (seconds); past UPDATING_LONG it says where HOPS's log is, as
# HOPS's own "HOPS is updating" page does.
UPDATING_SAY_EVERY=60
UPDATING_LONG=600
# Units this script writes carry this marker; a hops.service without it was
# set up some other way (e.g. a v2 install) and is never touched.
UNIT_MARKER="# Written by HOPS install.sh"
UNIT_TEMPLATE=2

print_help() {
  cat <<'EOF'
HOPS installer / upgrader for Linux (systemd).

Usage (as root):
  curl -fsSL <base-url>/install.sh | sudo bash -s -- [options]
  sudo bash install.sh [options]

Options (install options only; HOPS settings are set in its GUI):
  --url <base>       Download from here. The directory must hold
                     hops-linux-<arch> and SHA256SUMS.
                     Default: the latest GitHub release.
  --version <x.y.z>  Install this release (GitHub tag v<x.y.z>) when --url is
                     not given. In every case HOPS must then report this
                     version on /api/health, or the install counts as failed.
  --port <n>         The port HOPS listens on, where health is checked.
                     Default: the port HOPS last used, else 8080. The port is
                     a HOPS setting: a new install starts on 8080; change it
                     in HOPS under Settings.
  -h, --help         Show this help.

Installs /opt/hops/hops, data in /var/lib/hops, and a hardened hops.service
run as the `hops` system user. Re-running upgrades in place: the previous
binary and unit are kept (hops.prev, hops.service.prev) and put back if the
new version fails before it changes your data. While the new version says it
is updating your data, the installer waits for it. Once it has begun
changing your data, the previous version is never put back on its own: the
installer says what happened and what to do. Local service changes belong in
a drop-in (systemctl edit hops); the installer rewrites hops.service itself.

If a run is interrupted (Ctrl+C, a dropped SSH session) after the service was
stopped, it puts the previous version back (unless the new one has begun
changing your data: then that one goes on) and records what it did in
/opt/hops/install-interrupted.log.
EOF
}

log() { echo "hops-install: $*"; }
warn() { echo "hops-install: WARNING: $*" >&2; }
die() { echo "hops-install: ERROR: $*" >&2; exit 1; }

# ---- helpers ----------------------------------------------------------------

# fetch <url> <dest> — fails loudly on any HTTP or network error. Over https
# it refuses redirects to anything but https.
fetch() {
  local src=$1 dest=$2
  if [[ $fetcher == curl ]]; then
    local proto=()
    if [[ $src == https://* ]]; then proto=(--proto "=https" --proto-redir "=https"); fi
    curl -fsSL "${proto[@]}" --retry 3 --connect-timeout 15 -o "$dest" "$src" || die "download failed: $src"
  elif [[ $src == https://* ]]; then
    wget_https "$src" "$dest"
  else
    wget -q --tries=3 --timeout=15 -O "$dest" "$src" || die "download failed: $src"
  fi
  [[ -s $dest ]] || die "download was empty: $src"
}

# wget_https <url> <dest> — wget follows redirects to plain http even with
# --https-only (that flag only affects recursive mode), so redirects are
# followed here by hand and every hop must stay on https.
wget_https() {
  local u=$1 dest=$2 hop hdrs status loc rc detail
  for hop in 1 2 3 4 5 6; do
    rc=0
    hdrs=$(wget -q --max-redirect=0 --server-response --tries=3 --timeout=15 -O "$dest" "$u" 2>&1) || rc=$?
    if (( rc == 0 )); then return 0; fi
    status=$(printf '%s\n' "$hdrs" | awk '$1 ~ /^HTTP\// {s=$2} END {print s}')
    loc=$(printf '%s\n' "$hdrs" | awk 'tolower($1) == "location:" {l=$2} END {print l}' | tr -d '\r')
    if [[ $status != 3?? || -z $loc ]]; then
      # -q hides wget's reason (DNS, refused, TLS, timeout): ask once more.
      detail=$({ wget --max-redirect=0 --tries=1 --timeout=15 -O /dev/null "$u" 2>&1 || true; } | grep -v -e '^ ' -e '^$' | tail -n 2 | tr '\n' ' ') || detail=""
      die "download failed: $u (wget exit $rc${status:+, HTTP $status})${detail:+: $detail}"
    fi
    case $loc in
      //*) loc="https:$loc" ;;                                                  # protocol-relative
      /*) loc="${u%%://*}://$(echo "${u#*://}" | cut -d/ -f1)$loc" ;;          # host-relative
    esac
    [[ $loc == https://* ]] || die "download of $1 was redirected to '$loc', which is not an absolute https:// address — refusing"
    u=$loc
    (( hop < 6 )) || break
  done
  die "download of $1: too many redirects"
}

# health_get <url> — HOPS's answer into $health_body, also its "updating"
# and "can't start safely" answers, which come with an error status; non-zero
# when nothing answered. Never via a proxy.
health_get() {
  local out=""
  health_body=""
  if [[ $fetcher == curl ]]; then
    out=$(curl -sS --noproxy '*' --max-time 5 "$1" 2>/dev/null) || out=""
  else
    out=$(wget -q --no-proxy --timeout=5 --tries=1 --content-on-error -O - "$1" 2>/dev/null) || true
  fi
  [[ -n $out ]] || return 1
  health_body=$out
}

# health_status — the "status" of the last answer (ok, updating, unavailable,
# unsafe-to-start, busy, degraded), empty when it has none.
health_status() {
  if [[ $health_body =~ \"status\":\"([a-z-]+)\" ]]; then echo "${BASH_REMATCH[1]}"; fi
}

# dur_words <seconds> — "40 seconds", "1 minute", "12 minutes".
dur_words() {
  local s=$1
  if (( s == 1 )); then echo "1 second"
  elif (( s < 60 )); then echo "$s seconds"
  elif (( s < 120 )); then echo "1 minute"
  else echo "$((s / 60)) minutes"
  fi
}

port_in_use() {
  local p=$1
  if command -v ss >/dev/null 2>&1; then
    ss -Hltn "sport = :$p" 2>/dev/null | grep -q .
  else
    (exec 3<>"/dev/tcp/127.0.0.1/$p") 2>/dev/null
  fi
}

port_holder() {
  local p=$1 who=""
  if command -v ss >/dev/null 2>&1; then
    who=$(ss -Hltnp "sport = :$p" 2>/dev/null | grep -o 'users:(([^)]*' | head -1 | sed 's/users:((//') || who=""
  fi
  echo "${who:-unknown process}"
}

primary_ip() {
  local ip=""
  if command -v ip >/dev/null 2>&1; then
    ip=$(ip -4 route get 1.1.1.1 2>/dev/null | awk '{for(i=1;i<=NF;i++) if($i=="src"){print $(i+1); exit}}') || ip=""
  fi
  if [[ -z $ip ]] && command -v hostname >/dev/null 2>&1; then
    ip=$(hostname -I 2>/dev/null | awk '{print $1}') || ip=""
  fi
  echo "${ip:-<this-machine-ip>}"
}

# The address HOPS binds, from the effective ExecStart (a drop-in may add
# --host). Empty / wildcard means "all interfaces" → probe 127.0.0.1.
bound_host() {
  local exec h=""
  exec=$(systemctl show -p ExecStart "$SERVICE" 2>/dev/null) || exec=""
  if [[ $exec =~ --host[=[:space:]]+([^[:space:];]+) ]]; then h=${BASH_REMATCH[1]}; fi
  echo "$h"
}

health_host() {
  local h
  h=$(bound_host)
  case $h in
    ""|0.0.0.0|::|"[::]") echo 127.0.0.1 ;;
    *:*) echo "[${h#[}" | sed 's/\]*$/]/' ;;
    *) echo "$h" ;;
  esac
}

read_last_port() {
  local p=""
  if [[ -r $DATA_DIR/.last-port ]]; then p=$(tr -dc '0-9' < "$DATA_DIR/.last-port"); fi
  echo "$p"
}

# wait_healthy — succeeds once /api/health answers status "ok" (and the
# expected version, when one is required) while the service is running.
# It follows .last-port, which a starting HOPS rewrites, so a port change
# saved in Settings but not yet applied is found rather than misreported.
health_body=""
health_port=""
wait_healthy() {
  local want_version=$1 deadline=$((SECONDS + HEALTH_TIMEOUT)) host p=""
  health_body=""
  host=$(health_host)
  while (( SECONDS < deadline )); do
    p=$(read_last_port); p=${p:-$port}
    if health_get "http://$host:$p/api/health"; then
      if [[ $(health_status) == ok ]] && systemctl is-active --quiet "$SERVICE"; then
        if [[ -z $want_version || $health_body == *"\"version\":\"$want_version\""* ]]; then
          health_port=$p
          return 0
        fi
      fi
    fi
    sleep 2
  done
  health_port=$p
  return 1
}

# wait_new — waits for the new HOPS, as wait_healthy, except while it says it
# is updating its data: then it keeps waiting with no deadline (each
# "updating" answer starts HEALTH_TIMEOUT again) and says so. It stops at once
# on HOPS's "can't start safely" page. Non-zero: $new_state is what HOPS last
# answered: updating, cant-start, answers (not "ok", or another version) or
# silent (nothing).
new_state=""
wait_new() {
  local want_version=$1 deadline=$((SECONDS + HEALTH_TIMEOUT)) host p="" said=-1 long_said=0 secs
  host=$(health_host)
  new_state=silent
  while (( SECONDS < deadline )); do
    p=$(read_last_port); p=${p:-$port}
    health_port=$p
    if health_get "http://$host:$p/api/health"; then
      case $(health_status) in
        ok)
          if systemctl is-active --quiet "$SERVICE" && [[ -z $want_version || $health_body == *"\"version\":\"$want_version\""* ]]; then
            return 0
          fi
          new_state=answers ;;
        updating)
          seen_updating=1
          new_state=updating
          secs=0
          if [[ $health_body =~ \"seconds\":([0-9]+) ]]; then secs=${BASH_REMATCH[1]}; fi
          if (( said < 0 )); then
            log "HOPS is updating your data before it opens. This can take several minutes on a small computer; install.sh waits until it is ready."
            log "You can stop install.sh (Ctrl+C) at any time: HOPS goes on updating by itself."
            said=$SECONDS
          elif (( SECONDS - said >= UPDATING_SAY_EVERY )); then
            log "HOPS is still updating your data ($(dur_words "$secs") so far) ..."
            said=$SECONDS
          fi
          if (( secs >= UPDATING_LONG && ! long_said )); then
            log "This is taking longer than usual. HOPS's log says what it is doing: sudo journalctl -u $SERVICE -f"
            long_said=1
          fi
          deadline=$((SECONDS + HEALTH_TIMEOUT)) ;;
        unavailable|unsafe-to-start)
          new_state=cant-start
          return 1 ;;
        *) new_state=answers ;;
      esac
    fi
    sleep 2
  done
  return 1
}

# ---- once the new HOPS has begun changing the data ------------------------
# From then on the previous version is never put back on its own: it may not
# be able to read data the new one has begun to change (3.1 can't read 3.2's).

had_data=0       # the data folder held HOPS's database when the new HOPS started
data_before=""   # data_print then
started_new=0    # the new HOPS has been started
started_at=0     # when (seconds since 1970)
seen_updating=0  # it said it was updating the data

# data_print — the database files' sizes and change times (its shared-memory
# index, hops.db-shm, is not data and is left out).
data_print() {
  local f
  for f in "$DATA_DIR/hops.db" "$DATA_DIR/hops.db-wal" "$DATA_DIR/hops.db-journal"; do
    if [[ -e $f ]]; then stat -c '%n %s %y' "$f" 2>/dev/null || echo "$f unreadable"; else echo "$f none"; fi
  done
}

# touched — the new HOPS has begun changing the data that was there: it said
# it was updating it, or the database files changed.
touched() {
  (( started_new && had_data )) || return 1
  (( seen_updating )) && return 0
  [[ "$(data_print)" != "$data_before" ]]
}

# open_address — where to open HOPS (the LAN address when it listens on all).
open_address() {
  local ip
  ip=$(health_host)
  case $(bound_host) in ""|0.0.0.0|::|"[::]") ip=$(primary_ip) ;; esac
  echo "http://$ip:${health_port:-$port}"
}

# safe_words — where the data as it was before is: the new HOPS's safety
# backup, made at this start before it changed anything.
safe_words() {
  local b=""
  if [[ -d $DATA_DIR/backups ]] && (( started_at > 0 )); then
    b=$(find "$DATA_DIR/backups" -maxdepth 1 -type f -name 'hops-backup-*_pre-upgrade-to-*.db.gz' -newermt "@$started_at" 2>/dev/null | sort | tail -n 1) || b=""
  fi
  if [[ -n $b ]]; then
    echo "Your data as it was before is safe: HOPS kept it in the safety backup $b."
  else
    echo "Your data is safe: HOPS changes nothing until it has made a safety backup of it, in $DATA_DIR/backups."
  fi
}

# kept_new <what happened> <what to do> — the new HOPS has begun changing the
# data: it stays in place, and the admin is told so, that the data is safe and
# what to do. Ends the run (exit 1).
kept_new() {
  critical=0
  if ! systemctl is-active --quiet "$SERVICE"; then systemctl start "$SERVICE" >/dev/null 2>&1 || true; fi
  {
    echo "hops-install: ERROR: $1"
    echo "hops-install: The new HOPS was left in place, not put back to the previous version: it has begun updating your data, and the previous version may not be able to read it."
    echo "hops-install: $(safe_words)"
    echo "hops-install: What to do: $2"
  } >&2
  exit 1
}

show_logs() {
  {
    echo "---- systemctl status / last 30 log lines (journalctl -u $SERVICE -n 30) ----"
    systemctl status "$SERVICE" --no-pager -l 2>/dev/null | head -12 || true
    journalctl -u "$SERVICE" -n 30 --no-pager 2>/dev/null || echo "(journalctl unavailable)"
    echo "-----------------------------------------------------------------------------"
  } >&2
}

# Message tail for failures before the service is touched.
unchanged="Nothing was changed."

# Every file under the data directory must belong to the service user, or
# HOPS cannot write it (e.g. data copied in by root from a v2 install).
check_data_owner() {
  local bad
  [[ -d $DATA_DIR ]] || return 0
  bad=$(find "$DATA_DIR" ! -user "$SVC_USER" -print -quit 2>/dev/null) || bad=""
  if [[ -n $bad ]]; then
    die "$bad is owned by '$(stat -c %U "$bad")', not '$SVC_USER', so HOPS could not write its data. Fix with: chown -R $SVC_USER:$svc_group $DATA_DIR   then re-run. $unchanged"
  fi
}

# ---- the critical section guard --------------------------------------------
# Between stopping the service and a verified result, any exit (die, signal,
# set -e) must leave the machine as it was: old binary + unit back, service
# restarted if it was running. Fresh installs are cleanly un-installed.
critical=0
swapped_bin=0
swapped_unit=0
was_active=0
was_enabled=0
upgrade=0

# restore_previous — the caller stops the service first. Never writes over a
# file in place: copy to .restore, then rename (atomic; allowed even over a
# running executable; a full disk fails the copy, not the target).
restore_previous() {
  if (( swapped_bin )); then
    cp -p "$BIN" "$FAILED.tmp" 2>/dev/null && mv -f "$FAILED.tmp" "$FAILED" 2>/dev/null
    rm -f "$FAILED.tmp" 2>/dev/null
    if ! { cp -p "$PREV" "$BIN.restore" && mv -f "$BIN.restore" "$BIN"; }; then
      rm -f "$BIN.restore"
      return 1
    fi
    swapped_bin=0
  fi
  if (( swapped_unit )); then
    if [[ -e $UNIT_PREV ]]; then
      if ! { cp -p "$UNIT_PREV" "$UNIT_FILE.restore" && mv -f "$UNIT_FILE.restore" "$UNIT_FILE"; }; then
        rm -f "$UNIT_FILE.restore"
        return 1
      fi
    fi
    swapped_unit=0
  fi
  systemctl daemon-reload || return 1
  if (( ! was_enabled )); then systemctl disable "$SERVICE" >/dev/null 2>&1 || return 1; fi
}

# say — a message from the exit trap. It must never fail (a dropped SSH
# session makes writes to the terminal fail), and it is also appended to
# $TRAP_LOG so the outcome can be read after reconnecting.
TRAP_LOG="$INSTALL_DIR/install-interrupted.log"
# shellcheck disable=SC2317  # called from the trap handler
say() {
  echo "hops-install: $*" >&2 2>/dev/null || true
  { echo "$(date '+%F %T' 2>/dev/null) $*" >> "$TRAP_LOG"; } 2>/dev/null || true
}

uninstall_failed_fresh() {
  if (( swapped_unit )) || [[ -e $UNIT_FILE ]]; then
    systemctl disable --now "$SERVICE" >/dev/null 2>&1 || true
  fi
  if (( swapped_bin )) && [[ -e $BIN ]]; then mv -f "$BIN" "$FAILED" 2>/dev/null || rm -f "$BIN"; fi
  rm -f "$UNIT_FILE"
  systemctl daemon-reload >/dev/null 2>&1 || true
}

# shellcheck disable=SC2317  # invoked via trap
on_exit() {
  local rc=$?
  set +e
  trap '' INT TERM HUP PIPE   # finish restoring even if interrupted again or the output is gone
  rm -rf "${tmp:-/nonexistent}" "$BIN.new" "$UNIT_FILE.new" 2>/dev/null
  if (( critical )); then
    critical=0
    if ! touched && (( started_new )); then
      # Stopped first, then looked at again: it may have begun as it stopped.
      systemctl stop "$SERVICE" >/dev/null 2>&1
    fi
    if touched; then
      systemctl is-active --quiet "$SERVICE" || systemctl start "$SERVICE" >/dev/null 2>&1
      say "install.sh was stopped (exit $rc) after the new HOPS had begun updating your data. HOPS was left running and goes on by itself: it was not put back to the previous version, which may not be able to read your data now."
      say "$(safe_words)"
      say "Nothing else to do: open $(open_address) in a few minutes. It says \"HOPS is updating\" until it is ready, then opens HOPS. If it doesn't, HOPS's log says why: sudo journalctl -u $SERVICE -n 50"
    elif (( upgrade )); then
      say "the upgrade stopped part-way (exit $rc) — putting the previous HOPS back."
      systemctl stop "$SERVICE" >/dev/null 2>&1
      if restore_previous; then
        if (( was_active )); then
          if systemctl restart "$SERVICE" >/dev/null 2>&1; then
            if HEALTH_TIMEOUT=30 wait_healthy ""; then
              say "previous binary and unit restored; the previous version is running and healthy on port $health_port. The upgrade did NOT happen, and your data was not changed."
            else
              say "previous binary and unit restored and $SERVICE restarted, but it is NOT answering /api/health. Check: journalctl -u $SERVICE -n 30"
            fi
          else
            say "previous binary and unit restored, but $SERVICE did NOT restart. Check: journalctl -u $SERVICE -n 30"
          fi
        else
          say "previous binary and unit restored ($SERVICE was not running before, so it was left stopped). The upgrade did NOT happen."
        fi
      else
        say "RESTORE FAILED — HOPS may be broken. Previous binary: $PREV, previous unit: $UNIT_PREV."
      fi
    else
      local had_bin=$swapped_bin
      uninstall_failed_fresh
      if (( had_bin )); then
        say "the install stopped part-way (exit $rc); it was undone: service disabled and removed, binary moved to $FAILED."
      else
        say "the install stopped before HOPS was put in place (exit $rc); no service or binary was installed."
      fi
    fi
    say "(this outcome is also recorded in $TRAP_LOG)"
    (( rc != 0 )) || rc=1
  fi
  exit "$rc"
}

# ---- unit file ---------------------------------------------------------------

write_unit() {
  local out=$1 container=$2 native=$3
  {
    echo "$UNIT_MARKER (unit template $UNIT_TEMPLATE)."
    cat <<EOF
# Re-running the installer rewrites this file. Do not edit it: put local
# changes (e.g. a different --data folder) in a drop-in with
# \`systemctl edit hops\`, which the installer never touches. HOPS's settings,
# its port and where it listens included, are set in HOPS itself
# (Settings › Global settings), never here.
[Unit]
Description=HOPS - Home Operations Portal System
Documentation=https://github.com/weaversgrainthorpe/HOPS
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=$SVC_USER
Group=$svc_group
WorkingDirectory=$DATA_DIR
ExecStart=$BIN --data $DATA_DIR
Restart=on-failure
RestartSec=5
UMask=0027

# Hardening
NoNewPrivileges=true
ProtectSystem=strict
ReadWritePaths=$DATA_DIR
ProtectHome=true
PrivateTmp=true
RestrictSUIDSGID=true
RestrictRealtime=true
RestrictNamespaces=true
LockPersonality=true
RestrictAddressFamilies=AF_INET AF_INET6 AF_UNIX AF_NETLINK
# Lets HOPS bind a port below 1024 if one is chosen in Settings.
CapabilityBoundingSet=CAP_NET_BIND_SERVICE
AmbientCapabilities=CAP_NET_BIND_SERVICE
EOF
    if [[ $container == none ]]; then
      cat <<'EOF'
PrivateDevices=true
ProtectKernelTunables=true
ProtectKernelModules=true
ProtectKernelLogs=true
ProtectControlGroups=true
ProtectClock=true
ProtectHostname=true
EOF
    else
      echo "# Running in a container ($container): device/kernel/clock/hostname"
      echo "# protections are left out; unprivileged containers often refuse them."
    fi
    if [[ $native == yes ]]; then
      echo "SystemCallArchitectures=native"
    fi
    cat <<'EOF'

[Install]
WantedBy=multi-user.target
EOF
  } > "$out"
}

# Lines that matter when comparing units (comments and blanks dropped).
unit_body() { grep -vE '^[[:space:]]*(#|$)' "$1" || true; }

# ---- main ---------------------------------------------------------------------

main() {
  local url="" version="" port_arg=""
  while [[ $# -gt 0 ]]; do
    case $1 in
      --url) [[ $# -ge 2 ]] || die "--url needs a value"; url=$2; shift 2 ;;
      --url=*) url=${1#*=}; shift ;;
      --version) [[ $# -ge 2 ]] || die "--version needs a value"; version=$2; shift 2 ;;
      --version=*) version=${1#*=}; shift ;;
      --port) [[ $# -ge 2 ]] || die "--port needs a value"; port_arg=$2; shift 2 ;;
      --port=*) port_arg=${1#*=}; shift ;;
      -h|--help) print_help; exit 0 ;;
      *) die "unknown option '$1' (see --help)" ;;
    esac
  done

  version=${version#v}
  if [[ -n $version && ! $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9.]+)?$ ]]; then
    die "--version '$version' is not a version like 3.0.0 or 3.0.0-rc1"
  fi
  if [[ -n $port_arg ]] && ! { [[ $port_arg =~ ^[0-9]+$ ]] && (( port_arg >= 1 && port_arg <= 65535 )); }; then
    die "--port '$port_arg' is not a port number (1-65535)"
  fi
  if [[ -z $url ]]; then
    if [[ -n $version ]]; then url="$RELEASE_URL_PREFIX/v$version"; else url=$DEFAULT_URL; fi
  fi
  url=${url%/}
  case $url in
    https://*) ;;
    http://*) warn "--url is plain http: the checksum proves the files are intact, not who served them (fine for a trusted LAN only)." ;;
    *) die "--url '$url' must start with https:// or http://" ;;
  esac

  # ---- preflight (nothing is changed until the downloads verify) -----------

  if [[ $(id -u) -ne 0 ]]; then
    die "must run as root: curl -fsSL <base-url>/install.sh | sudo bash -s -- [options]   (or: sudo bash install.sh [options])"
  fi
  if [[ -s $TRAP_LOG ]]; then
    log "note: an earlier run was interrupted; what it did is recorded in $TRAP_LOG"
  fi
  [[ $(uname -s) == Linux ]] || die "this installer is for Linux; see DEPLOY.md for other systems"
  [[ -d /run/systemd/system ]] || die "systemd is not running on this machine; install.sh needs systemd (see DEPLOY.md for other options)"
  local cmd
  for cmd in systemctl sha256sum install awk getent id grep sed; do
    command -v "$cmd" >/dev/null 2>&1 || die "required command '$cmd' not found"
  done

  if command -v curl >/dev/null 2>&1; then
    fetcher=curl
  elif command -v wget >/dev/null 2>&1; then
    fetcher=wget
  else
    die "neither curl nor wget is installed; install one and re-run"
  fi

  # Architecture of the userland (what systemd and the OS are built for),
  # not the kernel: 32-bit Raspberry Pi OS on a 64-bit kernel is still 32-bit.
  # HOPS ships 64-bit builds only.
  local no32="this system runs a 32-bit OS, and HOPS needs a 64-bit one. On a Raspberry Pi 3, 4, 5 or Zero 2 W, install the 64-bit Raspberry Pi OS. The original Pi Zero / Zero W can't run a 64-bit OS, so it isn't supported."
  local arch="" native=yes how dpkg_arch bits
  if command -v dpkg >/dev/null 2>&1 && dpkg_arch=$(dpkg --print-architecture 2>/dev/null); then
    how="dpkg: $dpkg_arch"
    case $dpkg_arch in
      amd64) arch=amd64 ;;
      arm64) arch=arm64 ;;
      armhf|armel|i386) die "$no32" ;;
      *) die "unsupported architecture '$dpkg_arch' (supported: amd64, arm64)" ;;
    esac
  else
    bits=$(getconf LONG_BIT 2>/dev/null) || bits=""
    how="uname -m: $(uname -m), userland bits: ${bits:-unknown}"
    case $(uname -m) in
      x86_64|amd64) [[ $bits == 32 ]] && die "$no32"; arch=amd64 ;;
      aarch64|arm64) [[ $bits == 32 ]] && die "$no32"; arch=arm64 ;;
      armv6l|armv7l|armv8l|i?86) die "$no32" ;;
      *) die "unsupported CPU architecture '$(uname -m)' (supported: x86_64, aarch64)" ;;
    esac
    # Unsure whether the userland matches the binary → no syscall-arch filter.
    [[ -n $bits ]] || native=no
  fi
  local asset="hops-linux-$arch"

  local container=none
  if command -v systemd-detect-virt >/dev/null 2>&1; then
    container=$(systemd-detect-virt --container 2>/dev/null) || container=none
  fi

  # Refuse a hops.service this script did not write (v2 or a manual setup).
  local frag
  frag=$(systemctl show -p FragmentPath --value "$SERVICE" 2>/dev/null) || frag=""
  if [[ -n $frag && $frag != "$UNIT_FILE" ]]; then
    die "an existing $SERVICE service from another install method was found at $frag (ExecStart: $(systemctl show -p ExecStart --value "$SERVICE" 2>/dev/null | grep -o 'path=[^;]*' | head -1)). install.sh will not replace it. See DEPLOY.md, \"Upgrading from v2 with install.sh\"."
  fi
  if [[ -e $UNIT_FILE ]] && ! grep -qF "$UNIT_MARKER" "$UNIT_FILE"; then
    die "an existing $UNIT_FILE was not written by install.sh (ExecStart: $(grep -m1 '^ExecStart=' "$UNIT_FILE" | cut -d= -f2-)). It is probably a v2 or manual install; install.sh will not replace it or its data. See DEPLOY.md, \"Upgrading from v2 with install.sh\". Nothing was changed."
  fi
  if [[ -e $UNIT_FILE ]]; then
    local old_exec
    old_exec=$(grep -m1 '^ExecStart=' "$UNIT_FILE" | cut -d= -f2-) || old_exec=""
    if [[ $old_exec != "$BIN --data $DATA_DIR" ]]; then
      die "$UNIT_FILE was edited: its ExecStart is '$old_exec' (install.sh writes '$BIN --data $DATA_DIR'). Re-running would drop that change. Move it to a drop-in (sudo systemctl edit $SERVICE: an empty 'ExecStart=' line, then your ExecStart line), restore the ExecStart line in $UNIT_FILE, and re-run. Nothing was changed."
    fi
  fi

  [[ -e $BIN ]] && upgrade=1

  # Existing service user: must be usable as a system account.
  svc_group=$SVC_USER
  if getent passwd "$SVC_USER" >/dev/null; then
    local uid shell uid_min
    uid=$(id -u "$SVC_USER")
    svc_group=$(id -gn "$SVC_USER")
    shell=$(getent passwd "$SVC_USER" | cut -d: -f7)
    uid_min=$(awk '$1=="UID_MIN"{print $2}' /etc/login.defs 2>/dev/null) || uid_min=""
    uid_min=${uid_min:-1000}
    if (( uid >= uid_min )) || [[ $shell != */nologin && $shell != */false ]]; then
      warn "the existing '$SVC_USER' account (uid $uid, shell $shell) looks like a login user, not a system account. HOPS will run as it."
    fi
  fi
  if getent passwd "$SVC_USER" >/dev/null; then check_data_owner; fi

  # The port HOPS will listen on is a HOPS setting. HOPS records the port it
  # last used in .last-port; a brand-new install uses 8080.
  local last_port expect_port
  last_port=$(read_last_port)
  expect_port=${last_port:-8080}
  if [[ -z $port_arg ]]; then
    port=$expect_port
  elif [[ $port_arg != "$expect_port" ]]; then
    if [[ -z $last_port ]]; then
      die "--port $port_arg: a new HOPS install always starts on 8080. Install without --port, then change the port in HOPS under Settings."
    fi
    die "--port $port_arg, but HOPS is configured to listen on $expect_port (from $DATA_DIR/.last-port). Change the port in HOPS under Settings, or re-run without --port."
  else
    port=$port_arg
  fi
  # A new install has nothing to stop, so a busy port can be refused now.
  if [[ ! -e $BIN ]] && port_in_use "$port"; then
    die "port $port is already in use by $(port_holder "$port"); HOPS starts on $port. Free the port and re-run. $unchanged"
  fi

  # ---- download + verify -----------------------------------------------------

  tmp=$(mktemp -d)
  trap on_exit EXIT
  trap 'exit 130' INT; trap 'exit 143' TERM; trap 'exit 129' HUP

  log "architecture: $asset ($how)"
  log "downloading from $url (with $fetcher)"
  fetch "$url/$asset" "$tmp/$asset"
  fetch "$url/SHA256SUMS" "$tmp/SHA256SUMS"

  local expected actual
  expected=$(awk -v f="$asset" '$2 == f || $2 == "*" f { print $1; exit }' "$tmp/SHA256SUMS")
  [[ -n $expected ]] || die "SHA256SUMS from $url has no entry for $asset — refusing to install an unverified binary. Nothing was changed."
  actual=$(sha256sum "$tmp/$asset" | awk '{print $1}')
  if [[ $actual != "$expected" ]]; then
    die "checksum mismatch for $asset — expected $expected, got $actual. The download is corrupt or was tampered with; nothing was installed or changed."
  fi
  log "checksum OK ($actual)"

  # ---- prepare everything that can fail, before touching the service --------

  if ! getent passwd "$SVC_USER" >/dev/null; then
    local nologin=/usr/sbin/nologin
    [[ -x $nologin ]] || nologin=/bin/false
    if command -v useradd >/dev/null 2>&1; then
      useradd --system --user-group --home-dir "$DATA_DIR" --no-create-home --shell "$nologin" "$SVC_USER" \
        || die "could not create the '$SVC_USER' system user"
    elif command -v adduser >/dev/null 2>&1; then
      addgroup -S "$SVC_USER" 2>/dev/null || true
      adduser -S -D -H -h "$DATA_DIR" -s "$nologin" -G "$SVC_USER" "$SVC_USER" \
        || die "could not create the '$SVC_USER' system user"
    else
      die "neither useradd nor adduser is available to create the '$SVC_USER' user"
    fi
    svc_group=$(id -gn "$SVC_USER")
    log "created system user '$SVC_USER'"
  fi

  install -d -m 0755 "$INSTALL_DIR" || die "could not create $INSTALL_DIR"
  install -d -o "$SVC_USER" -g "$svc_group" -m 0750 "$DATA_DIR" || die "could not create $DATA_DIR"
  if (( ! upgrade )); then
    unchanged="Only the '$SVC_USER' user and the directories $INSTALL_DIR and $DATA_DIR were created; nothing else changed."
  fi
  check_data_owner

  # New binary and unit staged next to their targets (a full disk fails here).
  install -m 0755 "$tmp/$asset" "$BIN.new" || die "could not write $BIN.new (disk full?). $unchanged"
  write_unit "$tmp/hops.service" "$container" "$native"
  install -m 0644 "$tmp/hops.service" "$UNIT_FILE.new" || die "could not write $UNIT_FILE.new. $unchanged"
  if [[ $container != none ]]; then
    log "running in a container ($container): unit leaves out device/kernel/clock/hostname protections"
  fi

  if (( upgrade )); then
    log "existing install found — upgrading in place"
    if ! { cp -p "$BIN" "$PREV.tmp" && mv -f "$PREV.tmp" "$PREV"; }; then
      rm -f "$PREV.tmp"
      die "could not keep the current binary as $PREV (disk full?). Nothing was changed."
    fi
    if [[ -e $UNIT_FILE ]]; then
      cp -p "$UNIT_FILE" "$UNIT_PREV" || die "could not keep the current unit as $UNIT_PREV. Nothing was changed."
      if [[ "$(unit_body "$UNIT_FILE")" != "$(unit_body "$UNIT_FILE.new")" ]]; then
        log "hops.service changes (previous kept as $UNIT_PREV; local changes belong in 'systemctl edit hops'):"
        if command -v diff >/dev/null 2>&1; then
          diff -u <(unit_body "$UNIT_FILE") <(unit_body "$UNIT_FILE.new") | sed -n '3,$p' | sed 's/^/    /' || true
        else
          echo "    (diff not installed; compare $UNIT_PREV with $UNIT_FILE)"
        fi
      fi
    else
      rm -f "$UNIT_PREV"
    fi
    log "previous binary kept as $PREV"
  fi

  # ---- critical section: stop → swap → start --------------------------------

  if systemctl is-active --quiet "$SERVICE"; then was_active=1; fi
  if systemctl is-enabled --quiet "$SERVICE" 2>/dev/null; then was_enabled=1; fi
  critical=1
  if (( was_active )); then
    systemctl stop "$SERVICE" || die "could not stop $SERVICE"
  fi
  if port_in_use "$port"; then
    die "port $port is already in use by $(port_holder "$port"), so the new HOPS could not be checked there. Free the port and re-run."
  fi

  mv -f "$BIN.new" "$BIN" || die "could not move the new binary into place at $BIN"
  swapped_bin=1
  mv -f "$UNIT_FILE.new" "$UNIT_FILE" || die "could not move the new unit into place at $UNIT_FILE"
  swapped_unit=1
  systemctl daemon-reload || die "systemctl daemon-reload failed"
  systemctl enable "$SERVICE" >/dev/null 2>&1 || die "could not enable $SERVICE"
  # What the data was before the new HOPS starts on it (the previous one is stopped).
  if [[ -e $DATA_DIR/hops.db ]]; then had_data=1; fi
  data_before=$(data_print)
  started_at=$(date +%s)
  started_new=1
  systemctl restart "$SERVICE" || true   # health below decides success

  log "waiting up to ${HEALTH_TIMEOUT}s for /api/health (port $port; longer while HOPS says it is updating your data) ..."
  if wait_new "$version"; then
    critical=0
    local ip
    ip=$(health_host)
    # Bound to all interfaces → show the LAN address; else the bound one.
    case $(bound_host) in ""|0.0.0.0|::|"[::]") ip=$(primary_ip) ;; esac
    echo
    if (( upgrade )); then log "HOPS upgraded and healthy."; else log "HOPS installed and healthy."; fi
    log "health: $health_body"
    if [[ $health_port != "$port" ]]; then
      log "note: HOPS came up on port $health_port, not $port (a port change saved in Settings took effect on restart)."
    fi
    rm -f "$INSTALL_DIR/hops.failed"
    if [[ -e $TRAP_LOG ]]; then mv -f "$TRAP_LOG" "$TRAP_LOG.old" || true; fi
    echo
    echo "  Open HOPS:  http://$ip:$health_port"
    if (( ! upgrade && ! had_data )); then
      echo "  To sign in the first time, click the gear (Settings) at the top right and"
      echo "  type the password admin. HOPS then asks you to choose a password of your own."
    fi
    echo
    exit 0
  fi

  # ---- health failed ---------------------------------------------------------

  local why="HOPS did not report healthy on port $health_port within ${HEALTH_TIMEOUT}s"
  [[ -n $version ]] && why="$why (expected version $version)"
  [[ -n $health_body ]] && why="$why; last health answer: $health_body"
  # `critical` stays set until the undo below has finished, so a signal or a
  # failed write in this stretch still ends in the exit trap's restore.
  show_logs

  local look="If it doesn't open, HOPS's log says why: sudo journalctl -u $SERVICE -n 50"
  # It began changing the data (looked at again once stopped: it may have
  # begun as it stopped): it stays in place, started again.
  if ! touched; then systemctl stop "$SERVICE" >/dev/null 2>&1 || true; fi
  if touched; then
    case $new_state in
      cant-start) kept_new "HOPS began updating your data, then stopped: it says it can't start safely." \
        "open $(open_address) and sign in: the page says what went wrong and what to do next. HOPS's log says more: sudo journalctl -u $SERVICE -n 50" ;;
      updating) kept_new "HOPS stopped answering for ${HEALTH_TIMEOUT} seconds while it was updating your data." \
        "wait a few minutes, then open $(open_address). $look" ;;
      *) kept_new "$why, and it has begun changing your data." \
        "wait a few minutes, then open $(open_address). $look" ;;
    esac
  fi

  if (( upgrade )); then
    if [[ $new_state == cant-start ]]; then why="HOPS said it can't start safely on your data, before it changed anything (its log lines above say why)"; fi
    echo "hops-install: $why — rolling back to the previous binary and unit (your data was not changed)." >&2 || true
    restore_previous || die "ROLLBACK FAILED: could not restore $PREV / $UNIT_PREV. HOPS is NOT running. The failed binary is at $FAILED."
    if (( ! was_active )); then
      critical=0
      die "upgrade FAILED: $why. Previous binary and unit restored; $SERVICE was not running before, so it was left stopped. Failed binary: $FAILED."
    fi
    systemctl restart "$SERVICE" || true
    critical=0
    if wait_healthy ""; then
      die "upgrade FAILED and was rolled back: $why. The previous HOPS is running again on port $health_port ($health_body). The failed binary is kept at $FAILED."
    fi
    show_logs
    die "upgrade FAILED and the rollback did not come up healthy either. HOPS is NOT running. Restored binary: $BIN (copy at $PREV); failed binary: $FAILED. Check: journalctl -u $SERVICE -n 30"
  fi

  uninstall_failed_fresh
  critical=0
  die "install FAILED: $why. The service was disabled and removed and the binary moved to $FAILED, so a re-run starts clean. See the log lines above."
}

main "$@"
