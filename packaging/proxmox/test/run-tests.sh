#!/usr/bin/env bash
# Tests for packaging/proxmox/hops-proxmox.sh without a Proxmox host.
#
#   packaging/proxmox/test/run-tests.sh
#
# Puts stub pct/pveam/pvesm/pvesh/pveversion/curl/id/ip/sleep commands
# first on PATH. Each stub logs its argv to a log file; the tests then check
# what the script ran (or did not run) and its exit code and messages.
# STUB_* variables below are test-harness plumbing only.
# shellcheck disable=SC2016  # stub bodies are single-quoted on purpose
set -euo pipefail

HERE="$(cd "$(dirname "$0")" && pwd)"
SCRIPT="$HERE/../hops-proxmox.sh"
INSTALL_SH="$HERE/../../install.sh"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
stubs="$work/stubs"
mkdir -p "$stubs" "$work/served" "$work/empty-path"

# What the fake download server holds.
cp "$INSTALL_SH" "$work/served/install.sh"
(cd "$work/served" && sha256sum install.sh > SHA256SUMS)
# And one with a release from before hops install, whose install.sh doesn't know --yes.
mkdir "$work/served-old"
printf '#!/usr/bin/env bash\n# HOPS installer of 3.1.0\n' > "$work/served-old/install.sh"
(cd "$work/served-old" && sha256sum install.sh > SHA256SUMS)

stub() { # stub <name> <body>
  { echo '#!/usr/bin/env bash'
    echo 'echo "$(basename "$0") $*" >> "$STUB_LOG"'
    echo 'if [[ -n ${STUB_FAIL:-} && " $(basename "$0") $* " == *" $STUB_FAIL "* ]]; then echo "stub: simulated failure" >&2; exit 1; fi'
    echo 'if [[ -n ${STUB_STOP:-} && " $(basename "$0") $* " == *" $STUB_STOP "* ]]; then kill -TERM $PPID; fi'
    echo "$2"
  } > "$stubs/$1"
  chmod +x "$stubs/$1"
}

stub pveversion 'echo "pve-manager/8.2.4/faa83925c9641325 (running kernel: 6.8.8-2-pve)"'
stub pvesh '
if [[ $* == "get /cluster/nextid" ]]; then echo 105; exit 0; fi
if [[ $* == "get /cluster/nextid --vmid 200" ]]; then echo "400 Parameter verification failed. vmid: VM 200 already exists" >&2; exit 2; fi
if [[ $* == "get /cluster/nextid --vmid "* ]]; then echo "${4}"; exit 0; fi
exit 0'
stub pvesm '
case "$*" in
  "status -content vztmpl")
    printf "Name Type Status Total Used Available %%\n${STUB_VZTMPL:-local dir active 1 1 1 1%%}\n" ;;
  "status -content rootdir")
    printf "Name Type Status Total Used Available %%\n${STUB_ROOTDIR:-local-lvm lvmthin active 1 1 1 1%%}\nslow dir disabled 0 0 0 0%%\n" ;;
esac'
stub pveam '
case "$1" in
  list) echo "NAME SIZE" ;;
  available) [[ ${STUB_EMPTY_INDEX:-} == 1 ]] && exit 0; printf "system          alpine-3.20-default_20240908_amd64.tar.xz\nsystem          debian-12-standard_12.7-1_amd64.tar.zst\nsystem          debian-11-standard_11.7-1_amd64.tar.zst\n" ;;
esac'
stub pct '
case "$1" in
  exec)
    if [[ ${STUB_NET:-} == no-address && $* == *" ip -4 "* || ${STUB_NET:-} == no-names && $* == *getent* ]]; then exit 1; fi
    if [[ $* == *"hostname -I"* ]]; then echo "10.0.0.42 "; exit 0; fi
    if [[ $* == *hops-install.sh* ]]; then echo "hops-install: HOPS installed and healthy."; exit "${STUB_INSTALL_RC:-0}"; fi ;;
esac'
stub curl '
out=""; url=""
while [[ $# -gt 0 ]]; do
  case $1 in -o) out=$2; shift 2 ;; --retry|--connect-timeout|--max-time) shift 2 ;; -*) shift ;; *) url=$1; shift ;; esac
done
case $url in
  */api/health) [[ ${STUB_NO_ANSWER:-} == 1 ]] && exit 7; echo "{\"status\":\"ok\",\"version\":\"${STUB_HOPS_VERSION:-3.2.0}\"}"; exit 0 ;;
  */install.sh) src=install.sh ;;
  */SHA256SUMS) src=SHA256SUMS ;;
  *) echo "curl stub: unknown url $url" >&2; exit 22 ;;
esac
cp "$STUB_DIR/served/$src" "$out"
if [[ ${STUB_OLD_RELEASE:-} == 1 ]]; then cp "$STUB_DIR/served-old/$src" "$out"; fi
if [[ $src == install.sh && ${STUB_TAMPER:-} == 1 ]]; then echo "# tampered" >> "$out"; fi
if [[ $src == install.sh && ${STUB_EMPTY_FILE:-} == 1 ]]; then : > "$out"; fi
if [[ $src == SHA256SUMS && ${STUB_NOT_LISTED:-} == 1 ]]; then echo "0000 hops-linux-amd64" > "$out"; fi'
stub id 'if [[ ${1:-} == -u ]]; then echo "${STUB_UID:-0}"; else /usr/bin/id "$@"; fi'
stub ip 'exit 0'
stub uname 'echo "${STUB_MACHINE:-x86_64}"'
stub mktemp '/usr/bin/mktemp "$@"'
stub sleep '/bin/sleep 0.2'

pass=0 failn=0
ok()   { echo "PASS: $1"; pass=$((pass + 1)); }
bad()  { echo "FAIL: $1"; failn=$((failn + 1)); }

# runit <name> <expected-rc> <args...> — runs the script with stubs; output in $work/<name>.out
runit() {
  local name=$1 want=$2; shift 2
  : > "$work/$name.log"
  local rc=0
  env PATH="$stubs:$PATH" STUB_LOG="$work/$name.log" STUB_DIR="$work" \
    STUB_FAIL="${STUB_FAIL:-}" STUB_OLD_RELEASE="${STUB_OLD_RELEASE:-}" STUB_HOPS_VERSION="${STUB_HOPS_VERSION:-3.2.0}" STUB_INSTALL_RC="${STUB_INSTALL_RC:-0}" STUB_TAMPER="${STUB_TAMPER:-}" \
    STUB_EMPTY_INDEX="${STUB_EMPTY_INDEX:-}" STUB_VZTMPL="${STUB_VZTMPL:-}" STUB_STOP="${STUB_STOP:-}" STUB_MACHINE="${STUB_MACHINE:-}" \
    STUB_NO_ANSWER="${STUB_NO_ANSWER:-}" STUB_EMPTY_FILE="${STUB_EMPTY_FILE:-}" STUB_NOT_LISTED="${STUB_NOT_LISTED:-}" STUB_NET="${STUB_NET:-}" \
    STUB_UID="${STUB_UID:-}" STUB_ROOTDIR="${STUB_ROOTDIR:-}" \
    bash "${RUN_SCRIPT:-$SCRIPT}" "$@" < /dev/null > "$work/$name.out" 2>&1 || rc=$?
  if [[ $rc != "$want" ]]; then
    bad "$name: exit $rc, wanted $want"; sed 's/^/    /' "$work/$name.out"; return 1
  fi
  return 0
}
has()    { grep -qE -- "$3" "$work/$1.$2" || { bad "$1: $2 lacks /$3/"; return 1; }; }
hasnt()  { ! grep -qE -- "$3" "$work/$1.$2" || { bad "$1: $2 unexpectedly has /$3/"; return 1; }; }

# A copy that waits 2 seconds, not a minute or more, for what the stubs never give.
sed -E 's/^(CT_NET_TIMEOUT|CT_HEALTH_TIMEOUT)=[0-9]+$/\1=2/' "$SCRIPT" > "$work/quick.sh"
if [[ $(grep -cE '^CT_(NET|HEALTH)_TIMEOUT=2$' "$work/quick.sh") != 2 ]]; then bad "the 2 waiting times weren't found in the script"; fi

# plain <name>: a failure is said for the person who reads it. No step, line number, command that failed or raw answer.
# (The lines with a + are the script's own list of what it runs, and stay.)
plain()  { grep -v '^+ ' "$work/$1.out" > "$work/$1.said"; hasnt "$1" said 'ERROR|step|at line|running:|exit(ed)? |code [0-9]|\{"|CT [0-9]|what to do:|see: |/api/'; }
# What it says of this server then.
NOTHING="^HOPS wasn't installed, and nothing was changed on this server\\.$"
MADE="^The new container 105 is still there, without a working HOPS\\.$"
REMOVE='^  pct destroy 105 --purge --force$'

MUTATING='^(pct (create|start|exec|push|destroy)|pveam (update|download)|curl )'

echo "== syntax + shellcheck"
if bash -n "$SCRIPT"; then ok "bash -n"; else bad "bash -n"; fi
if command -v shellcheck >/dev/null; then
  if shellcheck "$SCRIPT" "$0"; then ok "shellcheck"; else bad "shellcheck"; fi
else
  bad "shellcheck not installed"
fi

echo "== dry-run CT (stubs answer read-only queries)"
if runit dry_ct 0 --dry-run --url http://172.16.0.50:8099; then
  t=dry_ct
  has $t out '^\+ pveam download local debian-12-standard_12.7-1_amd64.tar.zst' &&
  has $t out '^\+ pct create 105 local:vztmpl/debian-12-standard_12.7-1_amd64.tar.zst .*--memory 256 .*--rootfs local-lvm:2 .*bridge=vmbr0,ip=dhcp .*--unprivileged 1 --features nesting=1 --onboot 1' &&
  has $t out '^\+ pct start 105' &&
  has $t out '^\+ pct exec 105 -- bash /root/hops-install.sh --yes --url http://172.16.0.50:8099$' &&
  has $t out 'dry run complete' &&
  hasnt $t log "$MUTATING" && ok "dry-run CT prints commands, runs nothing mutating"
fi

if runit help 0 --help; then
  has help out '^  --dry-run +Print each command that would change something, and$' && has help out '^ +run none of them$' && hasnt help log . && ok "--help says what --dry-run prints"
fi

echo "== dry-run CT off Proxmox (placeholders)"
: > "$work/noprox.log"
rc=0; bash "$SCRIPT" --dry-run --url http://172.16.0.50:8099 > "$work/noprox.out" 2>&1 < /dev/null || rc=$?
if [[ $rc == 0 ]] && has noprox out 'not a Proxmox VE host' && has noprox out '^\+ pct create <next-free-id> '; then
  ok "dry-run without Proxmox uses placeholders"
else
  bad "dry-run without Proxmox (rc $rc)"; sed 's/^/    /' "$work/noprox.out"
fi

echo "== full CT run (stubs succeed)"
if runit full_ct 0 --yes --url http://172.16.0.50:8099 --hostname hops-trial; then
  t=full_ct
  has $t log '^pveam download local debian-12-standard_12.7-1_amd64.tar.zst' &&
  has $t log '^pct create 105 .*--hostname hops-trial' &&
  has $t log '^pct start 105' &&
  has $t log '^pct push 105 .*/install.sh /root/hops-install.sh' &&
  has $t log '^pct exec 105 -- bash /root/hops-install.sh --yes --url http://172.16.0.50:8099$' &&
  has $t log '^curl .*http://10.0.0.42:8080/api/health' &&
  has $t out 'install.sh checksum OK' &&
  has $t log '^curl .*--noproxy' &&
  has $t out '^ +http://10\.0\.0\.42:8080$' && has $t out '^ +pct enter 105$' && # each on a line of its own, to be copied whole
  has $t out 'HOPS is installed and running in container 105 \(hops-trial\)\.' && hasnt $t out 'healthy in CT' && hasnt $t out 'health: ' &&
  hasnt $t out 'Console' && ok "full CT run installs, checks health from host, prints URL + pct enter"
fi

echo "== CT: pct start fails after create"
if STUB_FAIL="pct start" runit fail_start 1 --yes --url http://172.16.0.50:8099; then
  t=fail_start
  has $t out "^Container 105 didn't start\\. Proxmox says why above\\.$" &&
  has $t out '^  pct start 105 --debug$' &&
  has $t out "$MADE" && has $t out "$REMOVE" && plain $t &&
  hasnt $t log '^pct exec' && ok "pct start failure: clear error, destroy hint, exit 1"
fi

echo "== CT: install.sh fails inside the CT"
if STUB_INSTALL_RC=3 runit fail_install 1 --yes --url http://172.16.0.50:8099; then
  t=fail_install
  has $t out "^HOPS couldn't be installed in container 105\\. Its own lines above say why, and what to do\\.$" &&
  has $t out '^  pct exec 105 -- bash /root/hops-install.sh --yes --url http://172.16.0.50:8099$' &&
  has $t out "$MADE" && has $t out "$REMOVE" && plain $t && hasnt $t out 'Open HOPS' && ok "install.sh failure: how to try again, and how to remove the container"
fi

echo "== tampered install.sh is refused before anything is created"
if STUB_TAMPER=1 runit tamper 1 --yes --url http://172.16.0.50:8099; then
  t=tamper
  has $t out "^The file install\\.sh arrived damaged: it isn't the one in the list at \"http://172\\.16\\.0\\.50:8099\" \\(SHA256SUMS\\), and it wasn't used\\.$" &&
  has $t out "$NOTHING" && plain $t && hasnt $t log '^pct create' &&
  ok "checksum mismatch stops before creation"
fi

echo "== version mismatch on health from host fails"
if STUB_HOPS_VERSION=3.2.0 runit badver 1 --yes --url http://172.16.0.50:8099 --version 3.2.1-rc1; then
  has badver log '^pct exec 105 -- bash /root/hops-install.sh --yes --url http://172.16.0.50:8099 --version 3.2.1-rc1$' &&
  has badver out "^What answers at http://10\\.0\\.0\\.42:8080 isn't a working HOPS 3\\.2\\.1-rc1\\.$" &&
  has badver out "^HOPS was installed in the new container 105, which is still there\\.$" &&
  has badver out "$REMOVE" && plain badver && ok "wrong version on /api/health is a failure"
fi

echo "== a version from before 3.2.0 is refused before anything is created"
for v in 3.1.0 v3.1.0 2.2.1 3.0.0-rc1; do
  if runit "old_$v" 1 --yes --version "$v"; then
    t="old_$v"
    has $t out "^This script only installs HOPS 3\\.2\\.0 and newer, not HOPS ${v#v}\\.$" && has $t out "$NOTHING" && hasnt $t out 'Nothing was' &&
    has $t out "https://github.com/weaversgrainthorpe/HOPS/blob/v${v#v}/DEPLOY.md" &&
    hasnt $t log '^curl ' && hasnt $t log '^pct ' && ok "--version $v is refused before any download"
  fi
done
for v in 3.2.0 3.2.0-rc1 3.10.0 4.0.0; do
  if STUB_HOPS_VERSION=$v runit "new_$v" 0 --yes --version "$v"; then
    has "new_$v" log "^pct exec 105 -- bash /root/hops-install.sh --yes --url https://github.com/weaversgrainthorpe/HOPS/releases/download/v$v --version $v$" && ok "--version $v is installed"
  fi
done
if STUB_OLD_RELEASE=1 runit old_url 1 --yes --url http://172.16.0.50:8099; then
  has old_url out '^What is at "http://172\.16\.0\.50:8099" is a HOPS older than 3\.2\.0, and this script only installs HOPS 3\.2\.0 and newer\.$' && hasnt old_url out 'Nothing was' && hasnt old_url log '^pct create' && has old_url out "$NOTHING" && plain old_url &&
  ok "an older release at --url is refused before creation"
fi

echo "== ID in use, no TTY without --yes, bad options"
runit idused 1 --yes --id 200 --url http://172.16.0.50:8099 && has idused out '^The ID 200 is taken already, by another container or virtual machine\.$' && has idused out "$NOTHING" && plain idused && hasnt idused log '^pct create' && ok "ID in use refused"
runit notty 1 --url http://172.16.0.50:8099 && has notty out '^There is no terminal here to ask you in\.$' && has notty out "$NOTHING" && plain notty && ok "no TTY needs --yes"
runit badtype 1 --yes --type vm && has badtype out '^There is no option "--type"\.$' && has badtype out '^  bash hops-proxmox\.sh --help$' && plain badtype && ok "--type (VM path) is gone"
runit badstore 1 --yes --storage slow --url http://172.16.0.50:8099 && has badstore out '^Proxmox has no active storage "slow" that can hold the disk of a container\.$' && has badstore out '^  pvesm status -content rootdir$' && plain badstore && hasnt badstore log '^pct create' && ok "inactive storage refused before creation"

# Template storage not called "local" (a real host had only "Data"): picked automatically.
if STUB_VZTMPL="Data dir active 1 1 1 1%%" runit tstore_auto 0 --yes --url http://172.16.0.50:8099; then
  has tstore_auto log '^pveam download Data ' && has tstore_auto out 'templates on Data' && ok "template storage picked automatically when there is no 'local'"
fi
if STUB_VZTMPL="local dir disabled 0 0 0 0%%" runit tstore_none 1 --yes --url http://172.16.0.50:8099; then
  has tstore_none out '^No active storage of this server can hold container templates\.$' && has tstore_none out "$NOTHING" && plain tstore_none && hasnt tstore_none log '^pveam (update|download)' && ok "no template storage refused before pveam"
fi
if STUB_ROOTDIR="local-lvm lvmthin disabled 0 0 0 0%%" runit storage_none 1 --yes --url http://172.16.0.50:8099; then
  has storage_none out '^No active storage of this server can hold the disk of a container\.$' && has storage_none out ' choose Container under Content\.$' &&
    has storage_none out "$NOTHING" && plain storage_none && hasnt storage_none log "$MUTATING" && ok "no storage for the disk refused before any download"
fi
# A dry run that stops early says so; it never claims an install failed.
if STUB_VZTMPL="local dir disabled 0 0 0 0%%" runit dry_stop 1 --dry-run --url http://172.16.0.50:8099; then
  has dry_stop out '^The dry run stopped here\. Nothing was changed on this server\.$' && hasnt dry_stop out "wasn't installed" && ok "dry-run failure wording"
fi
# A terminal but no whiptail (a real Proxmox host lacked it): a plain y/N question.
if command -v script >/dev/null; then
  mkdir -p "$work/nowt"
  for f in /usr/bin/* /bin/*; do # -L, not -e: a computer may have a link there that leads nowhere
    b=$(basename "$f"); [[ $b == whiptail || -L $work/nowt/$b ]] || ln -s "$f" "$work/nowt/$b"
  done
  asktty() { # asktty <name> <answer> [<address>]
    : > "$work/$1.log"
    printf '%s\n' "$2" | env PATH="$stubs:$work/nowt" STUB_LOG="$work/$1.log" STUB_DIR="$work" \
      script -qec "bash '$SCRIPT' --url ${3:-http://172.16.0.50:8099}" /dev/null > "$work/$1.out" 2>&1 || true
  }
  asktty ask_no n
  has ask_no out 'whiptail is not installed' && has ask_no out 'Templates on: local' && has ask_no out 'cancelled; nothing was changed' \
    && hasnt ask_no log '^pct create' && ok "no whiptail: answering n changes nothing"
  asktty ask_yes y
  has ask_yes log '^pct create' && has ask_yes out 'HOPS installed and healthy' && ok "no whiptail: answering y installs"
else
  bad "script(1) not installed; the no-whiptail question is untested"
fi
# With whiptail: a stand-in that chooses Change, and leaves each box as it is but for "CPU cores".
mkdir "$work/wt"
cat > "$work/wt/whiptail" <<'STUB'
#!/usr/bin/env bash
printf '%s\n' "$*" >> "$STUB_LOG.wt"
while [[ $# -gt 0 && $1 != --yesno && $1 != --inputbox ]]; do shift; done
if [[ $1 == --yesno ]]; then [[ $(grep -c -- --yesno "$STUB_LOG.wt") -gt 1 ]]; exit; fi
if [[ $2 == "CPU cores" ]]; then echo "$STUB_CORES" >&2; else echo "$5" >&2; fi
STUB
chmod +x "$work/wt/whiptail"
menus() { # menus <name> <what is typed in "CPU cores"> <option>...
  local name=$1 cores=$2; shift 2
  : > "$work/$name.log"
  env PATH="$work/wt:$stubs:$PATH" STUB_LOG="$work/$name.log" STUB_DIR="$work" STUB_CORES="$cores" \
    script -qec "bash '$SCRIPT' $*" /dev/null < /dev/null 2>&1 | tr -d '\r' > "$work/$name.out" || true
}
menus boxes two --url http://172.16.0.50:8099
has boxes out '^"CPU cores" has to be a whole number, 1 or more, not "two"\.$' && has boxes out "$NOTHING" && hasnt boxes out '"--cores"' && plain boxes &&
  hasnt boxes log '^pct create' && ok "a wrong value typed in a box is said by the name of that box"
STUB_FAIL="http://172.16.0.50:8099/install.sh" menus boxes_download 2 --url http://172.16.0.50:8099
has boxes_download out '^Check that the address in "Download address" is right, and that this server can reach it\. ' && hasnt boxes_download log '^pct create' &&
  ok "an address typed in a box is said to be in that box"
menus boxes_ok 2 --url http://172.16.0.50:8099
has boxes_ok log '^pct create 105 .*--cores 2 ' && has boxes_ok out 'Open HOPS' && ok "settings changed in the boxes are used"
has boxes_ok log.wt '--yes-button Install --no-button Change --yesno ' && has boxes_ok log.wt '--yes-button Install --no-button Cancel --yesno ' && hasnt boxes_ok log.wt '^Version: ' &&
  ok "after the boxes, its buttons say Install and Cancel"
menus boxes_version 2 --version 3.2.0
has boxes_version log.wt '^Version: 3\.2\.0( |$)' && ok "a version that was given is in the settings that are shown"
S=http://sam:geheim@172.16.0.50:8099
menus boxes_secret 1 --url $S
hasnt boxes_secret out geheim && hasnt boxes_secret log.wt geheim && has boxes_secret log.wt 'http://172\.16\.0\.50:8099' &&
  has boxes_secret log "^curl .* $S/install\\.sh$" && ok "a password in --url isn't shown in the menus, and is used when that box is left as it is"
menus boxes_capitals 1 --url HTTP://${S#http://}
hasnt boxes_capitals out geheim && hasnt boxes_capitals log.wt geheim && ok "nor is it with HTTP:// in capitals"
asktty ask_secret y "$S"
hasnt ask_secret out geheim && has ask_secret log "^curl .* $S/install\\.sh$" && ok "no whiptail: a password in --url isn't shown"
runit badtstore 1 --yes --template-storage nope --url http://172.16.0.50:8099 && has badtstore out '^Proxmox has no active storage "nope" that can hold container templates\.$' && has badtstore out '^  pvesm status -content vztmpl$' && plain badtstore && hasnt badtstore log '^pveam (update|download)' && ok "bad template storage refused before pveam update"

echo "== dry-run with an empty template index (pveam update is skipped)"
if STUB_EMPTY_INDEX=1 runit dry_noindex 0 --dry-run --url http://172.16.0.50:8099; then
  has dry_noindex out '^\+ pct create 105 local:vztmpl/debian-12-standard_<latest>_amd64.tar.zst' && ok "dry-run uses a template placeholder"
fi

echo "== each other failure says what is wrong, what is left behind and what to do next"
U=http://172.16.0.50:8099
# says <name> <what is left> <regex>... : what a failed run of that name has to say.
says() {
  local name=$1 left=$2 text; shift 2
  has "$name" out "$left" && plain "$name" || return 0
  for text in "$@"; do has "$name" out "$text" || return 0; done
  ok "says it for its reader: $name"
}
typed() { # typed <name> <regex of what is wrong> <option>... : refused before anything is downloaded or made
  local name=$1 wrong=$2; shift 2
  if runit "$name" 1 --yes --url $U "$@" && hasnt "$name" log "$MUTATING"; then says "$name" "$NOTHING" "$wrong"; fi
}
typed no_value '^"--cores" needs a value after it\.$' --cores
typed cores '^"--cores" has to be a whole number, 1 or more, not "two"\.$' --cores two
typed memory '^"--memory" has to be a whole number, 128 or more, not "64"\.$' --memory 64
typed hostname '^"--hostname" has to be made of letters, digits and hyphens, such as hops, not "my hops"\.$' --hostname "my hops"
typed bridge '^"--bridge" has to be the name of a network bridge, such as vmbr0, not "vm br0"\.$' --bridge "vm br0"
typed version '^"--version" has to be a version, such as 3\.2\.0, not "newest"\.$' --version newest
typed address '^"--url" has to be an address that starts with http:// or https://, without spaces or quotes\.$' --url ftp://192.0.2.1
typed no_key "^The file \"$work/none\" can't be read\\.$" --ssh-key "$work/none"
echo "not a key" > "$work/not-a-key"
typed not_a_key "^The file \"$work/not-a-key\" holds no public key: a line that starts with ssh-ed25519 or ssh-rsa\\.$" --ssh-key "$work/not-a-key"
echo "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAA Sam's laptop" > "$work/sams.pub"
if runit quote_key 0 --yes --url $U --ssh-key "$work/sams.pub"; then
  has quote_key log "^pct create 105 .*--ssh-public-keys $work/sams\\.pub$" && ok "a key with a ' in its comment is used"; fi
if STUB_MACHINE=aarch64 runit arm 1 --yes --url $U; then
  says arm "$NOTHING" '^This script only works on a Proxmox server with an Intel or AMD processor, and this one has another kind\.$' 'DEPLOY-DETAILS\.md#hops-in-a-container-you-already-have$'; fi
ROOT="^This script has to be run by root, and this window is signed in as somebody else\\.$"
if STUB_UID=1000 runit not_root 1 --yes --url $U; then says not_root "$NOTHING" "$ROOT" '^Sign in to the Proxmox web page as root, '; fi
# An ordinary account doesn't find Proxmox's commands: they are in /usr/sbin.
mkdir "$work/ordinary" && cp "$stubs/id" "$work/ordinary/"
rc=0; env PATH="$work/ordinary:/usr/bin:/bin" STUB_LOG="$work/ordinary.log" STUB_UID=1000 bash "$SCRIPT" --yes > "$work/ordinary.out" 2>&1 < /dev/null || rc=$?
if [[ $rc != 1 ]]; then bad "ordinary: exit $rc, wanted 1"; else says ordinary "$NOTHING" "$ROOT"; fi
if STUB_FAIL="ip link" runit no_bridge 1 --yes --url $U --bridge vmbr9; then
  says no_bridge "$NOTHING" '^This server has no network bridge "vmbr9"\.$'; fi
if STUB_FAIL="pvesh get /cluster/nextid" runit no_id 1 --yes --url $U; then
  says no_id "$NOTHING" "^Proxmox didn't say which container ID is free\\.$" '--id 105'; fi
if STUB_FAIL="$U/install.sh" runit no_download 1 --yes --url $U; then
  says no_download "$NOTHING" "^Couldn't download install\\.sh from \"$U\"\\.$" "^  curl -IL $U/install\\.sh$" 'the address after "--url"'; fi
A='http://172.16.0.50:8099/files?of=a&who=$b' # in a line to type, a shell must take it as one word
if STUB_FAIL="$A/install.sh" runit odd_address 1 --yes --url "$A"; then
  says odd_address "$NOTHING" '^  curl -IL http://172\.16\.0\.50:8099/files\\\?of=a\\&who=\\\$b/install\.sh$'; fi
if STUB_FAIL="https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/SHA256SUMS" runit no_list 1 --yes; then
  says no_list "$NOTHING" "^Couldn't download SHA256SUMS from GitHub\\.$" 'can reach the internet'; fi
if STUB_EMPTY_FILE=1 runit empty 1 --yes --url $U; then
  says empty "$NOTHING" "^The file install\\.sh from \"$U\" is empty\\.$" '^Run the same command again\.'; fi
if STUB_NOT_LISTED=1 runit not_listed 1 --yes; then
  says not_listed "$NOTHING" "^The list of checksums from GitHub \\(SHA256SUMS\\) doesn't have install\\.sh in it, so that can't be checked and wasn't used\\.$" '^  https://github.com/weaversgrainthorpe/HOPS/issues$'; fi
if STUB_FAIL=mktemp runit unforeseen 1 --yes --url $U; then
  says unforeseen "$NOTHING" "^This script stopped at something that it didn't expect\\.$" '^  https://github.com/weaversgrainthorpe/HOPS/issues$'
  if [[ $(grep -c '^This script stopped' "$work/unforeseen.out") == 1 ]]; then ok "and it is said once"; else bad "unforeseen: it isn't said once"; fi
fi
NONE="^HOPS wasn't installed, and no container was made\\.$"
if STUB_FAIL="pveam update" runit no_templates 1 --yes --url $U; then
  says no_templates "$NONE" "^Proxmox couldn't renew its list of container templates\\. It says why above\\.$" '^Check that this server can reach the internet, then run the same command again\.$'; fi
if STUB_EMPTY_INDEX=1 runit no_debian 1 --yes --url $U; then
  says no_debian "$NONE" '^There is no Debian 12 in Proxmox.s list of container templates, and the container for HOPS is made from it\.$' '^  pveam update$'; fi
if STUB_FAIL="pveam download" runit no_template 1 --yes --url $U; then
  says no_template "$NONE" '^The Debian 12 template couldn.t be downloaded to the storage "local"\. Proxmox says why above\.$' 'with --template-storage and the name'; fi
HALF="^HOPS wasn't installed\\. Container 105 may be there, half made\\.$"
if STUB_FAIL="pct create" runit no_create 1 --yes --url $U; then
  says no_create "$HALF" "^Proxmox couldn't make container 105\\. It says why above\\.$" '^  pct list$' '^If 105 is there with the name hops, ' "$REMOVE"; fi
if STUB_STOP="pct create" runit stop_create 1 --yes --url $U; then
  says stop_create "$HALF" '^Stopped before it was done\.$' '^  pct list$' "$REMOVE"; fi
if STUB_STOP="pveam download" runit stop_early 1 --yes --url $U; then says stop_early "$NONE" '^Stopped before it was done\.$'; fi
# No address is one thing, and an address without names (as on a server without the internet) another.
if STUB_NET=no-address RUN_SCRIPT="$work/quick.sh" runit no_address 1 --yes --url $U; then
  says no_address "$MADE" '^Container 105 got no address from your router within 2 seconds\.$' '"vmbr0"' '^  pct exec 105 -- ip address$' "$REMOVE"
  hasnt no_address out 'names' || true
fi
if STUB_NET=no-names RUN_SCRIPT="$work/quick.sh" runit no_names 1 --yes --url $U; then
  says no_names "$MADE" "^Container 105 has an address on your network, but it can't look up names on the internet, such as deb\\.debian\\.org\\.$" '^  pct exec 105 -- cat /etc/resolv\.conf$' "$REMOVE"
  hasnt no_names out 'no address|router' || true
fi
if STUB_FAIL="pct exec 105 -- bash -c" runit no_curl 1 --yes --url $U; then
  says no_curl "$MADE" "^curl couldn't be installed in container 105, and HOPS is downloaded with it\\. The lines above say why\\.$" '^  pct exec 105 -- apt-get update$' "$REMOVE"; fi
if STUB_FAIL="pct push" runit no_push 1 --yes --url $U; then
  says no_push "$MADE" "^install\\.sh couldn't be copied into container 105\\. Proxmox says why above\\.$" "$REMOVE"; fi
INSIDE="^HOPS was installed in the new container 105, which is still there\\.$"
if STUB_FAIL="pct exec 105 -- hostname" runit no_ip 1 --yes --url $U; then
  says no_ip "$INSIDE" "^The address of container 105 couldn't be read\\.$" '^  pct exec 105 -- hostname -I$' "$REMOVE"; fi
if STUB_NO_ANSWER=1 RUN_SCRIPT="$work/quick.sh" runit no_answer 1 --yes --url $U; then
  says no_answer "$INSIDE" '^This server gets no answer from HOPS at "http://10\.0\.0\.42:8080"\.$' "$REMOVE" \
    "^Type that address in a web browser on your own computer\\. If it opens, HOPS works, and only this server can't reach it\\.$" \
    "^If it doesn't, check that the network bridge \"vmbr0\" is on the same network as your computer\\.$"
  hasnt no_answer out '[Ff]irewall' || true # the card that this script gives the container has none
fi

echo "== a password in --url is used, and never shown"
kept() { # kept <name> : nothing that this run showed has it
  if hasnt "$1" out geheim; then ok "the password isn't shown: $1"; fi
}
if runit secret_full 0 --yes --url $S; then
  has secret_full log "^curl .* $S/install\\.sh$" && has secret_full log "^pct exec 105 -- bash /root/hops-install\\.sh --yes --url $S$" &&
  has secret_full out "^\\+ pct exec 105 -- bash /root/hops-install\\.sh --yes --url $U$" && kept secret_full; fi
if runit secret_dry 0 --dry-run --url $S; then kept secret_dry; fi
if STUB_FAIL="$S/install.sh" runit secret_download 1 --yes --url $S; then has secret_download out "^  curl -IL $U/install\\.sh$" && kept secret_download; fi
if STUB_TAMPER=1 runit secret_damaged 1 --yes --url $S; then has secret_damaged out "at \"$U\"" && kept secret_damaged; fi
if STUB_OLD_RELEASE=1 runit secret_old 1 --yes --url $S; then has secret_old out "at \"$U\"" && kept secret_old; fi
if runit secret_wrong 1 --yes --url "$S/my hops"; then kept secret_wrong; fi
typed secret_equals '^"--url" needs a space after it, not "="\.$' "--url=$S" && kept secret_equals
typed secret_mistyped "^There is no option \"-url=$U\"\\.$" "-url=$S" && kept secret_mistyped
typed secret_alone "^There is no option \"$U\"\\.$" "$S" && kept secret_alone
if STUB_INSTALL_RC=3 runit secret_install 1 --yes --url $S; then
  has secret_install out '^Once that is put right, this tries it again in the same container\. First type the name and the password back into the address:$' &&
  has secret_install out "^  pct exec 105 -- bash /root/hops-install\\.sh --yes --url $U$" && kept secret_install; fi

echo "== not a Proxmox host (empty PATH, so even on a PVE node nothing real runs)"
rc=0; env -i PATH="$work/empty-path" "$BASH" "$SCRIPT" --yes > "$work/nopve.out" 2>&1 < /dev/null || rc=$?
[[ $rc == 1 ]] && has nopve out "^This isn't a Proxmox VE server: Proxmox's own commands weren't found here\\.$" && has nopve out "$NOTHING" && plain nopve && ok "refuses off Proxmox"

echo
echo "passed: $pass, failed: $failn"
(( failn == 0 ))
