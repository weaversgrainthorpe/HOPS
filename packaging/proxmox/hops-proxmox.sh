#!/usr/bin/env bash
# HOPS on Proxmox VE — creates an unprivileged Debian 12 LXC container and
# installs HOPS in it with the shared installer (install.sh).
#
# Run as root in the Proxmox host shell:
#
#   bash hops-proxmox.sh                       # menus (whiptail), else a y/N question
#   bash hops-proxmox.sh --url http://192.168.1.50:8099 --yes
#
# Options (install options only; HOPS settings live in its own GUI):
#   --id <n>            Container ID. Default: the next free ID.
#   --hostname <name>   Default: hops.
#   --cores <n>         Default: 1.
#   --memory <MB>       Default: 256.
#   --disk <GB>         Default: 2.
#   --storage <name>    Storage for the container disk (must be active and
#                       allow container content). Default: local-lvm if
#                       present, else the first storage that can hold it.
#   --bridge <name>     Network bridge (DHCP). Default: vmbr0.
#   --url <base>        Where install.sh, SHA256SUMS and the HOPS binaries
#                       are downloaded from. Default: the latest GitHub
#                       release (or the --version release).
#   --version <x.y.z>   Install this HOPS version, 3.2.0 or newer; it must
#                       report it on /api/health or the install counts as failed.
#   --ssh-key <file>    Public key file to authorise for root SSH. No root
#                       password is set; `pct enter <id>` on this host
#                       always gives a root shell.
#   --template-storage <name>  Where the Debian 12 template is kept.
#                       Default: local if it allows templates, else the
#                       first active storage that does.
#   --yes               Do not ask; use the flags and defaults as given.
#                       Needed when there is no terminal.
#   --dry-run           Print each command that would change something, run
#                       none of them, and exit 0.
#   -h, --help          Show this help.
#
# HOPS listens on port 8080 on a fresh install (change it later in HOPS,
# under Settings). The script finishes only when http://<ct-ip>:8080/api/health
# answers from this host; anything less is reported as a failure.
#
# The whole script is one main() called on the last line, so a truncated
# download piped to bash runs nothing.
set -Eeuo pipefail

DEFAULT_URL="https://github.com/weaversgrainthorpe/HOPS/releases/latest/download"
RELEASE_URL_PREFIX="https://github.com/weaversgrainthorpe/HOPS/releases/download"
HOPS_PORT=8080
CT_NET_TIMEOUT=90
CT_HEALTH_TIMEOUT=60

# ---- output / failure ------------------------------------------------------

tmp=""
id=""
RELEASES="https://github.com/weaversgrainthorpe/HOPS/releases"
ISSUES="https://github.com/weaversgrainthorpe/HOPS/issues"

log()  { echo "hops-proxmox: $*"; }
warn() { echo "hops-proxmox: WARNING: $*" >&2; }

# What is so on this server when the script stops here, and then, line by line, how to remove what it left behind.
left=("HOPS wasn't installed, and nothing was changed on this server.")

# fail <what went wrong> [what to do]... ends the script. Each text is a line of its own, and one that starts with 2
# spaces is to be typed.
fail() {
  trap - ERR
  if (( ${dry:-0} )); then left=("The dry run stopped here. Nothing was changed on this server."); fi
  printf '%s\n' "" "$1" "${left[0]}" "${@:2}" "${left[@]:1}" >&2
  exit 1
}

# shellcheck disable=SC2317,SC2329  # called from the ERR trap
on_err() {
  if (( BASH_SUBSHELL )); then exit 1; fi # in a $( ): the script itself comes here next, and says it once
  fail "This script stopped at something that it didn't expect." \
    "If the same command stops here again, please tell us, with everything that this window shows:" "  $ISSUES"
}
trap on_err ERR
trap 'fail "Stopped before it was done."' INT TERM HUP
trap 'if [[ -n $tmp ]]; then rm -rf "$tmp"; fi' EXIT

usage() {
  cat <<'EOF'
HOPS on Proxmox VE: creates an unprivileged Debian 12 LXC container and
installs HOPS in it with install.sh. Run as root in the Proxmox host shell.

  bash hops-proxmox.sh                                   # menus (whiptail), else a y/N question
  bash hops-proxmox.sh --url http://192.168.1.50:8099 --yes

Options:
  --id <n>                  Container ID (default: next free)
  --hostname <name>         Default: hops
  --cores <n>               Default: 1
  --memory <MB>             Default: 256
  --disk <GB>               Default: 2
  --storage <name>          Container disk storage (default: local-lvm, else
                            the first active storage for containers)
  --bridge <name>           Network bridge, DHCP (default: vmbr0)
  --url <base>              Where install.sh, SHA256SUMS and the binaries are
                            (default: the latest GitHub release)
  --version <x.y.z>         Install this HOPS version, 3.2.0 or newer, and
                            require it on /api/health
  --ssh-key <file>          Public key for root SSH (no password is set;
                            `pct enter <id>` always gives a shell)
  --template-storage <name> Where the Debian 12 template is kept (default:
                            local, else the first storage allowing templates)
  --yes                     No questions; use flags and defaults
  --dry-run                 Print each command that would change something, and
                            run none of them
  -h, --help                This help
EOF
}

# ct_storages — active storages that can hold container disks.
ct_storages() { pvesm status -content rootdir 2>/dev/null | awk 'NR>1 && $3=="active" {print $1}'; }
tmpl_storages() { pvesm status -content vztmpl 2>/dev/null | awk 'NR>1 && $3=="active" {print $1}'; }

# What was typed, as it is shown: an address in it without its name and password.
without_password() { printf '%s' "$1" | sed 's|://[^/]*@|://|g'; }

HELP=("To see the options and what each one needs, type:" "  bash hops-proxmox.sh --help")
need() { [[ $# -ge 2 ]] || fail "\"$1\" needs a value after it." "${HELP[@]}"; }

main() {
# ---- options ---------------------------------------------------------------

hostname="hops" cores="1" memory="256" disk="2" storage="" bridge="vmbr0"
url="" version="" ssh_key="" tstore="" yes=0 dry=0

while [[ $# -gt 0 ]]; do
  case $1 in
    --id) need "$@"; id=$2; shift 2 ;;
    --hostname) need "$@"; hostname=$2; shift 2 ;;
    --cores) need "$@"; cores=$2; shift 2 ;;
    --memory) need "$@"; memory=$2; shift 2 ;;
    --disk) need "$@"; disk=$2; shift 2 ;;
    --storage) need "$@"; storage=$2; shift 2 ;;
    --bridge) need "$@"; bridge=$2; shift 2 ;;
    --url) need "$@"; url=$2; shift 2 ;;
    --version) need "$@"; version=$2; shift 2 ;;
    --ssh-key) need "$@"; ssh_key=$2; shift 2 ;;
    --template-storage) need "$@"; tstore=$2; shift 2 ;;
    --yes|-y) yes=1; shift ;;
    --dry-run) dry=1; shift ;;
    -h|--help) usage; exit 0 ;;
    --id=*|--hostname=*|--cores=*|--memory=*|--disk=*|--storage=*|--bridge=*|--url=*|--version=*|--ssh-key=*|--template-storage=*)
      fail "\"${1%%=*}\" needs a space after it, not \"=\"." "${HELP[@]}" ;;
    *) fail "There is no option \"$(without_password "$1")\"." "${HELP[@]}" ;;
  esac
done

# typed <cmd...> — a command as it has to be typed, but for a password in an address.
typed() {
  local a out=""
  for a in "$@"; do
    a=$(without_password "$a")
    if [[ $a =~ ^[][A-Za-z0-9_./:=,@\<\>+-]+$ ]]; then out+=" $a"; else out+=" $(printf '%q' "$a")"; fi
  done
  echo "${out# }"
}
# run <cmd...> — a command that changes something. Printed always; skipped in
# --dry-run.
run() {
  echo "+ $(typed "$@")"
  (( dry )) && return 0
  "$@"
}

# query <placeholder> <cmd...> — a read-only command. In --dry-run without
# Proxmox tools it prints the placeholder instead.
query() {
  local ph=$1; shift
  if (( dry )) && ! command -v "$1" >/dev/null 2>&1; then
    echo "$ph"
    return 0
  fi
  "$@"
}

# ---- preflight -------------------------------------------------------------

# First, as an ordinary account doesn't find Proxmox's commands. (Where nothing is found, not even id, the next check says so.)
if [[ $(id -u 2>/dev/null) -ne 0 ]]; then
  if (( dry )); then
    warn "not root; a real run needs root"
  else
    fail "This script has to be run by root, and this window is signed in as somebody else." \
      "Sign in to the Proxmox web page as root, click your server's name on the left, then Shell, and run the command there."
  fi
fi

is_pve=1
for c in pveversion pct pveam pvesm pvesh; do
  command -v "$c" >/dev/null 2>&1 || is_pve=0
done
if (( is_pve )); then
  pve_ver=$(pveversion 2>/dev/null) || is_pve=0
fi
if (( ! is_pve )); then
  if (( dry )); then
    warn "this is not a Proxmox VE host; --dry-run uses placeholders for Proxmox queries"
  else
    fail "This isn't a Proxmox VE server: Proxmox's own commands weren't found here." \
      "In the Proxmox web page, click your server's name on the left, then Shell, and run the command there."
  fi
else
  log "Proxmox: $pve_ver"
fi
[[ $(uname -m) == x86_64 ]] || fail "This script only works on a Proxmox server with an Intel or AMD processor, and this one has another kind." \
  "On a 64-bit ARM processor, make a Debian container yourself and install HOPS in it. The guide says how:" \
  "  https://github.com/weaversgrainthorpe/HOPS/blob/main/DEPLOY-DETAILS.md#hops-in-a-container-you-already-have"
(( dry )) || command -v curl >/dev/null 2>&1 || fail "curl isn't installed on this server, and this script downloads HOPS with it." \
  "To install it, type this, then run the same command again:" "  apt install curl"

# interactive: 0 = no questions (--yes / --dry-run), 1 = whiptail menus,
# 2 = a plain y/N question (a terminal but no whiptail).
interactive=0
if (( ! yes && ! dry )); then
  if ! [[ -t 0 && -t 1 ]]; then
    fail "There is no terminal here to ask you in." \
      "Run the same command again with --yes at its end: it then doesn't ask, and goes ahead with the options you gave."
  elif command -v whiptail >/dev/null 2>&1; then
    interactive=1
  else
    interactive=2
  fi
fi

# ---- choices ---------------------------------------------------------------

wt() { whiptail --backtitle "HOPS on Proxmox VE" "$@" 3>&1 1>&2 2>&3; }
cancelled() { echo "hops-proxmox: cancelled; nothing was changed." >&2; exit 1; }

if [[ -z $id ]]; then
  id=$(query "<next-free-id>" pvesh get /cluster/nextid) || fail "Proxmox didn't say which container ID is free." \
    "Run the same command again with --id at its end, and after it a number that isn't in use, such as --id 105."
fi

if [[ -z $storage ]]; then
  if (( is_pve )); then
    local list
    list=$(ct_storages) || list=""
    if grep -qx local-lvm <<<"$list"; then storage=local-lvm; else storage=$(head -n1 <<<"$list"); fi
    [[ -n $storage ]] || fail "No active storage of this server can hold the disk of a container." \
      "In the Proxmox web page, click Datacenter, then Storage, then the storage to use, then Edit. Tick Enable, and choose Container under Content." \
      "Then run the same command again."
  else
    storage="<storage>"
  fi
fi
if [[ -z $tstore ]]; then
  if (( is_pve )); then
    local tlist
    tlist=$(tmpl_storages) || tlist=""
    if grep -qx local <<<"$tlist"; then tstore=local; else tstore=$(head -n1 <<<"$tlist"); fi
    [[ -n $tstore ]] || fail "No active storage of this server can hold container templates." \
      "In the Proxmox web page, click Datacenter, then Storage, then the storage to use, then Edit. Tick Enable, and choose Container template under Content." \
      "Then run the same command again."
  else
    tstore="<template-storage>"
  fi
fi
url=${url%/}
boxes=0             # 1 once the settings were typed in the boxes, and not as options

if (( interactive )); then
  summary() {
    printf 'Container ID: %s\nHostname: %s\nCores: %s\nMemory: %s MB\nDisk: %s GB on %s\nTemplates on: %s\nNetwork: DHCP on %s\nDownload from: %s\n' \
      "$id" "$hostname" "$cores" "$memory" "$disk" "$storage" "$tstore" "$bridge" "$(without_password "${url:-GitHub release}")"
    if [[ -n $version ]]; then echo "Version: ${version#v}"; fi
  }
fi
if (( interactive == 2 )); then
  echo "hops-proxmox: whiptail is not installed, so no menus. These settings will be used:"
  summary | sed 's/^/  /'
  echo "  (to change any of them, answer n and re-run with options; see --help)"
  read -r -p "Install HOPS with these settings? [y/N] " answer || answer=""
  [[ $answer =~ ^[Yy] ]] || cancelled
elif (( interactive == 1 )); then
  if ! wt --title "Settings" --yes-button "Install" --no-button "Change" --yesno "$(summary)" 18 70; then
    boxes=1
    id=$(wt --inputbox "Container ID" 8 60 "$id") || cancelled
    hostname=$(wt --inputbox "Hostname" 8 60 "$hostname") || cancelled
    cores=$(wt --inputbox "CPU cores" 8 60 "$cores") || cancelled
    memory=$(wt --inputbox "Memory (MB)" 8 60 "$memory") || cancelled
    disk=$(wt --inputbox "Disk (GB)" 8 60 "$disk") || cancelled
    storage=$(wt --inputbox "Disk storage" 8 60 "$storage") || cancelled
    tstore=$(wt --inputbox "Template storage" 8 60 "$tstore") || cancelled
    bridge=$(wt --inputbox "Network bridge (DHCP)" 8 60 "$bridge") || cancelled
    local shown
    shown=$(without_password "$url")
    answer=$(wt --inputbox "Download address (empty = GitHub release)" 8 70 "$shown") || cancelled
    [[ $answer == "$shown" ]] || url=${answer%/} # left as it is, a password in it still counts
    wt --title "Settings" --yes-button "Install" --no-button "Cancel" --yesno "$(summary)" 18 70 || cancelled
  fi
fi

# ---- validation ------------------------------------------------------------

# named <option> <box> sets $what to where the value was typed, for a message.
named() { if (( boxes )); then what="\"$2\""; else what="\"$1\""; fi; }
AGAIN="Run the command again with that put right."
num() {
  named "$1" "$2"
  if ! [[ $3 =~ ^[0-9]+$ ]] || (( 10#$3 < $4 )); then fail "$what has to be a whole number, $4 or more, not \"$3\"." "$AGAIN"; fi
}
[[ $id == "<next-free-id>" ]] || num --id "Container ID" "$id" 100
num --cores "CPU cores" "$cores" 1
num --memory "Memory (MB)" "$memory" 128
num --disk "Disk (GB)" "$disk" 1
named --hostname "Hostname"
[[ $hostname =~ ^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$ ]] || fail "$what has to be made of letters, digits and hyphens, such as hops, not \"$hostname\"." "$AGAIN"
named --bridge "Network bridge (DHCP)"
BRIDGES="The bridges of this server are in the Proxmox web page: click your server's name on the left, then Network, which is under System."
[[ $bridge =~ ^[A-Za-z0-9._-]+$ ]] || fail "$what has to be the name of a network bridge, such as vmbr0, not \"$bridge\"." "$BRIDGES" "$AGAIN"
version=${version#v}
if [[ -n $version && ! $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[A-Za-z0-9.]+)?$ ]]; then
  fail "\"--version\" has to be a version, such as 3.2.0, not \"$version\"." "$AGAIN"
fi
# An older install.sh doesn't know --yes, and an older HOPS can't install itself.
if [[ $version =~ ^([0-9]+)\.([0-9]+)\. ]] && (( 10#${BASH_REMATCH[1]} < 3 || (10#${BASH_REMATCH[1]} == 3 && 10#${BASH_REMATCH[2]} < 2) )); then
  fail "This script only installs HOPS 3.2.0 and newer, not HOPS $version." \
    "The steps for HOPS $version are in the guide of that version: https://github.com/weaversgrainthorpe/HOPS/blob/v$version/DEPLOY.md"
fi
named --url "Download address"
from=GitHub
reach="Check that this server can reach the internet"
if [[ -n $url ]]; then
  from="\"$(without_password "$url")\""
  where=after
  if (( boxes )); then where=in; fi
  reach="Check that the address $where $what is right, and that this server can reach it"
elif [[ -n $version ]]; then
  reach="Check that HOPS $version is in the list at $RELEASES, and that this server can reach the internet"
fi
if [[ -z $url ]]; then
  if [[ -n $version ]]; then url="$RELEASE_URL_PREFIX/v$version"; else url=$DEFAULT_URL; fi
fi
[[ $url =~ ^https?://[^[:space:]\'\"\\]+$ ]] || fail "$what has to be an address that starts with http:// or https://, without spaces or quotes." "$AGAIN"
ssh_pub=""
if [[ -n $ssh_key ]]; then
  [[ -r $ssh_key ]] || fail "The file \"$ssh_key\" can't be read." "Run the command again with the public key's own file name after --ssh-key. The file has to be on this server."
  ssh_pub=$(grep -E '^(ssh-|ecdsa-|sk-)' "$ssh_key" | head -n1) || true
  [[ -n $ssh_pub ]] || fail "The file \"$ssh_key\" holds no public key: a line that starts with ssh-ed25519 or ssh-rsa." \
    "It is in the file of the same name that ends in .pub. Run the command again with that one after --ssh-key."
fi

if (( is_pve )); then
  if [[ $id != "<next-free-id>" ]]; then
    named --id "Container ID"
    pvesh get /cluster/nextid --vmid "$id" >/dev/null 2>&1 || fail "The ID $id is taken already, by another container or virtual machine." \
      "Run the command again with another number for $what. The one that this script chooses by itself is free."
  fi
  named --template-storage "Template storage"
  tmpl_storages | grep -x -- "$tstore" >/dev/null \
    || fail "Proxmox has no active storage \"$tstore\" that can hold container templates." \
      "To see the ones that can, type:" "  pvesm status -content vztmpl" "Then run the command again with the name of one of them for $what."
  named --storage "Disk storage"
  ct_storages | grep -x -- "$storage" >/dev/null \
    || fail "Proxmox has no active storage \"$storage\" that can hold the disk of a container." \
      "To see the ones that can, type:" "  pvesm status -content rootdir" "Then run the command again with the name of one of them for $what."
  ip link show "$bridge" >/dev/null 2>&1 || fail "This server has no network bridge \"$bridge\"." "$BRIDGES" "$AGAIN"
fi

log "plan: container $id '$hostname', $cores core(s), ${memory} MB, ${disk} GB on $storage, templates on $tstore, DHCP on $bridge"
shown_url=$(without_password "$url")
log "HOPS download: $shown_url${version:+ (version $version)}"
(( dry )) && log "DRY RUN — the commands below are printed, not run."

# ---- install.sh: download + verify on this host ----------------------------

# What to do when the files that came aren't right.
broken=("Run the same command again. If it says this once more, please tell us:" "  $ISSUES")
[[ $from == GitHub ]] || broken=("Run the same command again. If it says this once more, put the files of that HOPS there again: install.sh, SHA256SUMS and hops-linux-amd64.")
# get <name>: that file, into $tmp.
get() {
  curl -fsSL --retry 3 --connect-timeout 15 -o "$tmp/$1" "$url/$1" || fail "Couldn't download $1 from $from." \
    "$reach. To see what goes wrong, type:" "  $(typed curl -IL "$url/$1")" "Once that is put right, run the same command again."
}
tmp=$(mktemp -d /var/tmp/hops-proxmox.XXXXXX 2>/dev/null || mktemp -d)
install_sha="<sha256-of-install.sh>"
if (( dry )); then
  echo "+ curl -fsSL $shown_url/install.sh  (verified against $shown_url/SHA256SUMS)"
else
  get install.sh
  get SHA256SUMS
  [[ -s $tmp/install.sh ]] || fail "The file install.sh from $from is empty." "${broken[@]}"
  listed=$(awk '$2=="install.sh" || $2=="*install.sh" {print $1; exit}' "$tmp/SHA256SUMS")
  [[ -n $listed ]] || fail "The list of checksums from $from (SHA256SUMS) doesn't have install.sh in it, so that can't be checked and wasn't used." "${broken[@]}"
  install_sha=$(sha256sum "$tmp/install.sh" | awk '{print $1}')
  [[ $install_sha == "$listed" ]] || fail "The file install.sh arrived damaged: it isn't the one in the list at $from (SHA256SUMS), and it wasn't used." "${broken[@]}"
  log "install.sh checksum OK ($install_sha)"
  # Seen before the container is made: an install.sh of before 3.2.0 would refuse --yes in it.
  grep -q '^INSTALLS_ITSELF=' "$tmp/install.sh" || fail "What is at $from is a HOPS older than 3.2.0, and this script only installs HOPS 3.2.0 and newer." \
    "Run the command again with --version and a newer one from $RELEASES, or with a --url that holds HOPS 3.2.0 or newer."
fi

# There is nobody to ask in the container: the questions were asked here.
inst_args=(--yes --url "$url")
[[ -n $version ]] && inst_args+=(--version "$version")

# health_from_host <ip> <timeout> — succeeds once HOPS answers healthy.
health_body=""
health_from_host() {
  local ip=$1 deadline=$((SECONDS + $2))
  while (( SECONDS < deadline )); do
    if health_body=$(curl -fsS --noproxy '*' --max-time 5 "http://$ip:$HOPS_PORT/api/health" 2>/dev/null) \
       && [[ $health_body == *'"status":"ok"'* ]] \
       && [[ -z $version || $health_body == *"\"version\":\"$version\""* ]]; then
      return 0
    fi
    sleep 3
  done
  return 1
}

done_banner() {
  echo
  log "HOPS is installed and running in container $id ($hostname)."
  echo
  echo "  Open HOPS. Type this in a web browser:"
  echo "    http://$1:$HOPS_PORT"
  echo
  echo "  To work inside the container, type this here, on the Proxmox server. root has no password there${ssh_pub:+; SSH works with your key}."
  echo "    pct enter $id"
  echo
}

# ---- CT --------------------------------------------------------------------

install_ct() {
  local tmpl=""
  local remove="  pct destroy $id --purge --force"
  if (( is_pve )); then
    tmpl=$(pveam list "$tstore" 2>/dev/null | awk '{print $1}' | sed -n 's#^.*vztmpl/\(debian-12-standard_[^ ]*\)$#\1#p' | sort -V | tail -n1) || tmpl=""
  fi
  if [[ -z $tmpl ]]; then
    left=("HOPS wasn't installed, and no container was made.")
    run pveam update || fail "Proxmox couldn't renew its list of container templates. It says why above." \
      "Check that this server can reach the internet, then run the same command again."
    if (( is_pve )); then
      tmpl=$(pveam available --section system | awk '{print $2}' | grep '^debian-12-standard_' | sort -V | tail -n1) || tmpl=""
      # --dry-run skips 'pveam update', so the index may be empty here.
      if [[ -z $tmpl ]] && (( dry )); then tmpl="debian-12-standard_<latest>_amd64.tar.zst"; fi
      [[ -n $tmpl ]] || fail "There is no Debian 12 in Proxmox's list of container templates, and the container for HOPS is made from it." \
        "To renew that list, type this, and look at what it says:" "  pveam update" \
        "Then run the same command again. If it says this once more, please tell us:" "  $ISSUES"
    else
      tmpl="debian-12-standard_<ver>_amd64.tar.zst"
    fi
    run pveam download "$tstore" "$tmpl" || fail "The Debian 12 template couldn't be downloaded to the storage \"$tstore\". Proxmox says why above." \
      "Check that this server can reach the internet, and that \"$tstore\" has room, then run the same command again." \
      "To keep it on another storage, run it with --template-storage and the name of that one."
  else
    log "using template $tstore:vztmpl/$tmpl"
  fi

  local create=(pct create "$id" "$tstore:vztmpl/$tmpl"
    --hostname "$hostname" --cores "$cores" --memory "$memory" --swap 256
    --rootfs "$storage:$disk" --net0 "name=eth0,bridge=$bridge,ip=dhcp"
    --unprivileged 1 --features nesting=1 --onboot 1 --ostype debian
    --description "HOPS (installed by hops-proxmox.sh)")
  [[ -n $ssh_key ]] && create+=(--ssh-public-keys "$ssh_key")
  # Proxmox mostly clears up after itself. The name is looked at, as the ID can be of somebody else's by now.
  left=("HOPS wasn't installed. Container $id may be there, half made." "This lists the containers of this server:" "  pct list"
    "If $id is there with the name $hostname, this removes it, with everything in it:" "$remove")
  run "${create[@]}" || fail "Proxmox couldn't make container $id. It says why above." "Once that is put right, run the same command again."

  left=("The new container $id is still there, without a working HOPS."
    "To start over, remove that container, with everything in it, then run the same command again. This removes it:" "$remove")
  run pct start "$id" || fail "Container $id didn't start. Proxmox says why above." "To see more about it, type:" "  pct start $id --debug"

  echo "+ wait up to ${CT_NET_TIMEOUT}s for an IPv4 address and DNS inside container $id (pct exec)"
  if (( ! dry )); then
    local deadline=$((SECONDS + CT_NET_TIMEOUT)) ok=0
    while (( SECONDS < deadline )); do
      if pct exec "$id" -- sh -c 'ip -4 -o addr show scope global | grep -q inet && getent hosts deb.debian.org >/dev/null' >/dev/null 2>&1; then
        ok=1; break
      fi
      sleep 2
    done
    if (( ! ok )) && pct exec "$id" -- sh -c 'ip -4 -o addr show scope global | grep -q inet' >/dev/null 2>&1; then
      fail "Container $id has an address on your network, but it can't look up names on the internet, such as deb.debian.org." \
        "It gets curl from there, and HOPS is downloaded with that. Check that this server can reach the internet, and that the name server (DNS) works. To see which one the container uses, type:" \
        "  pct exec $id -- cat /etc/resolv.conf"
    fi
    (( ok )) || fail "Container $id got no address from your router within $CT_NET_TIMEOUT seconds." \
      "Check that the network bridge \"$bridge\" is connected to your network, and that your router gives out addresses (DHCP). To see what the container has now, type:" \
      "  pct exec $id -- ip address"
  fi

  run pct exec "$id" -- bash -c 'dpkg -s curl ca-certificates >/dev/null 2>&1 || { export DEBIAN_FRONTEND=noninteractive; apt-get update -q && apt-get install -y -q curl ca-certificates; }' \
    || fail "curl couldn't be installed in container $id, and HOPS is downloaded with it. The lines above say why." \
      "The container has to reach the internet for that. To see if it can now, type:" "  pct exec $id -- apt-get update"

  run pct push "$id" "$tmp/install.sh" /root/hops-install.sh --perms 0755 || fail "install.sh couldn't be copied into container $id. Proxmox says why above."
  log "running install.sh inside container $id (its output follows)"
  local rc=0
  run pct exec "$id" -- bash /root/hops-install.sh "${inst_args[@]}" || rc=$?
  local first=":"
  [[ $url == "$shown_url" ]] || first=". First type the name and the password back into the address:"
  (( rc == 0 )) || fail "HOPS couldn't be installed in container $id. Its own lines above say why, and what to do." \
    "Once that is put right, this tries it again in the same container$first" "  $(typed pct exec "$id" -- bash /root/hops-install.sh "${inst_args[@]}")"
  left=("HOPS was installed in the new container $id, which is still there."
    "If you don't want to keep that container, this removes it, with everything in it:" "$remove")

  local ip="<ct-ip>"
  if (( ! dry )); then
    ip=$(pct exec "$id" -- hostname -I 2>/dev/null | awk '{print $1}') || ip=""
    [[ -n $ip ]] || fail "The address of container $id couldn't be read." \
      "To see that address, type this. It is the first one shown:" "  pct exec $id -- hostname -I" \
      "Then type http://, that address and :$HOPS_PORT in a web browser."
  fi
  echo "+ poll http://$ip:$HOPS_PORT/api/health from this host (up to ${CT_HEALTH_TIMEOUT}s)"
  if (( dry )); then return 0; fi
  if ! health_from_host "$ip" "$CT_HEALTH_TIMEOUT"; then
    if [[ -n $health_body ]]; then
      fail "What answers at http://$ip:$HOPS_PORT isn't a working HOPS${version:+ $version}." \
        "To see what HOPS says about itself, type:" "  pct exec $id -- journalctl -u hops --no-pager"
    fi
    fail "This server gets no answer from HOPS at \"http://$ip:$HOPS_PORT\"." \
      "Type that address in a web browser on your own computer. If it opens, HOPS works, and only this server can't reach it." \
      "If it doesn't, check that the network bridge \"$bridge\" is on the same network as your computer."
  fi
  done_banner "$ip"
}

install_ct
(( dry )) && log "dry run complete; nothing was changed."
exit 0
}

main "$@"
