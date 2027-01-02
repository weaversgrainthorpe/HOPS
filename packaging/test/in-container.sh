#!/usr/bin/env bash
# The part of the install.sh tests that runs inside a throwaway container, as root. run-tests.sh starts it; never start
# it by hand: it changes the computer that it runs on.
#
#   in-container.sh <group>
#
# The script under test is /packaging/install.sh itself, not a copy with changes. What it downloads comes from server.py,
# and the "HOPS" in it is made-up-hops.sh, which only writes down how it was called.
# shellcheck disable=SC2015,SC2016,SC2024
# (a check that fails prints that itself; the lines in single quotes are for another shell; root opens the output files)
set -uo pipefail

[[ -e /.dockerenv && $(id -u) == 0 && ${HOPS_THROWAWAY:-} == yes ]] || { echo "in-container.sh runs only in the container that run-tests.sh makes."; exit 2; }

SCRIPT=/packaging/install.sh
HERE=/packaging/test
T=/tmp/t
LAN=http://127.0.0.1:8099
LATEST="curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh"
mkdir -p "$T/bin" && chmod 755 "$T"
touch "$T/requests" "$T/called" && chmod 666 "$T/requests" "$T/called"

pass=0 failn=0
judged=1 name=""
ok() { echo "PASS: $1"; pass=$((pass + 1)); judged=1; }
bad() { echo "FAIL: $1"; failn=$((failn + 1)); judged=1; if [[ -e $T/out ]]; then head -n 30 "$T/out" | sed 's/^/    /'; fi; }

# verdict: each case passes or fails, also when a plain grep of its own was what failed.
verdict() { (( judged )) || bad "$name: a check of this case failed"; }
# clean makes ready for the next case.
clean() { verdict; judged=0; rm -f "$T/github" "$T/hops-does" "$T/old-hops-was-run" "${T:?}"/bin/* "$T/out"; : > "$T/requests"; : > "$T/called"; }

# try <exit code> <option>... runs install.sh with those options, with the output in $T/out.
try() {
  local want=$1 rc=0; shift
  PATH="$T/bin:$PATH" bash "$SCRIPT" "$@" < /dev/null > "$T/out" 2>&1 || rc=$?
  ends "$want" "$rc"
}
ends() { [[ $2 == "$1" ]] || { bad "$name: exit code $2, wanted $1"; return 1; }; }
# says <text>...: each is in the output, wherever its lines were broken.
says() {
  local t all; all=$(tr -s '\n ' '  ' < "$T/out")
  for t in "$@"; do [[ $all == *"$t"* ]] || { bad "$name: it doesn't say: $t"; return 1; }; done
}
saysnt() { local t; for t in "$@"; do ! grep -qF -- "$t" "$T/out" || { bad "$name: it says: $t"; return 1; }; done; }
# line <text>: a whole line, to be typed.
line() { grep -qxF -- "  $1" "$T/out" || { bad "$name: it has no line: $1"; return 1; }; }
called() { local t; for t in "$@"; do grep -qxF -- "$t" "$T/called" || { bad "$name: hops install wasn't called with: $t"; sed 's/^/    called: /' "$T/called"; return 1; }; done; }
not_called() { [[ ! -s $T/called && ! -e $T/old-hops-was-run ]] || { bad "$name: the program was run"; return 1; }; }
no_download() { [[ ! -s $T/requests ]] || { bad "$name: something was asked of the server: $(head -n 1 "$T/requests")"; return 1; }; }
asked() { grep -qxF -- "$1" "$T/requests" || { bad "$name: the server wasn't asked for $1"; sed 's/^/    asked: /' "$T/requests"; return 1; }; }
nothing_left() {
  local left; left=$(find /opt /var/lib /tmp /var/tmp /root -maxdepth 1 \( -name '.hops-*' -o -name 'tmp.*' \) 2>/dev/null)
  [[ -z $left ]] || { bad "$name: this was left behind: $left"; rm -rf /opt/.hops-* /var/lib/.hops-*; return 1; }
}
# refused <exit code> <option>...: as try, and nothing was run or left.
refused() { try "$@" && not_called && nothing_left; }
fake() { printf '#!/bin/bash\n%s\n' "$2" > "$T/bin/$1"; chmod 755 "$T/bin/$1"; }
# without <program>...: a PATH that has everything but these, in $few.
without() {
  local p b; few=$T/few; rm -rf "$few"; mkdir "$few"; chmod 755 "$few"
  for p in /usr/local/bin/* /usr/bin/* /bin/* /usr/sbin/* /sbin/*; do
    b=${p##*/}
    [[ " $* " == *" $b "* || -e $few/$b ]] || ln -s "$p" "$few/$b"
  done
}
try_with_few() {
  local want=$1 rc=0; shift
  PATH="$T/bin:$few" bash "$SCRIPT" "$@" < /dev/null > "$T/out" 2>&1 || rc=$?
  ends "$want" "$rc"
}

start_server() {
  local host n=0; host=$(hostname)
  grep -q "$host" /etc/hosts || echo "127.0.0.1 $host" >> /etc/hosts
  openssl req -x509 -newkey rsa:2048 -nodes -days 2 -subj /CN=github.com -addext subjectAltName=DNS:github.com \
    -keyout "$T/key.pem" -out "$T/cert.pem" 2> /dev/null || { echo "FAIL: no certificate could be made"; exit 1; }
  cp "$T/cert.pem" /usr/local/share/ca-certificates/made-up.crt
  update-ca-certificates > /dev/null 2>&1 || { echo "FAIL: the certificate couldn't be made known"; exit 1; }
  python3 "$HERE/server.py" "$T" > "$T/server.log" 2>&1 &
  while [[ ! -e $T/ready ]]; do
    (( n++ < 100 )) || { echo "FAIL: the made-up server didn't start"; cat "$T/server.log"; exit 1; }
    sleep 0.1
  done
}

# ---- the options ----

group_options() {
  clean; name="--help shows the options, also without root, and does nothing"
  local rc=0; su sam -c "bash $SCRIPT --help" > "$T/out" 2>&1 || rc=$?
  ends 0 $rc && says "--yes" "--from <folder>" "--host <address>" "--port <number>" "--version <version>" "--url <address>" \
    "--url and --version together: the download comes from the address after --url, and is only installed if it is the version after --version." &&
    no_download && ok "$name"
  name="-h is the same"; try 0 -h && says "Usage:" && no_download && ok "$name"

  mis() { # mis <what it says> <option>...
    local want=$1; shift
    clean; name="mistyped: $*"
    refused 2 "$@" && says "$want" "Nothing was downloaded or changed." "Usage:" && no_download && ok "$name"
  }
  mis 'There is no option "--data".' --yes --data /srv/data
  mis '"install" isn'"'"'t an option.' install
  mis '"--url" needs an address after it.' --url=
  mis '"--port" needs a number after it.' --yes --port
  mis '"--from" needs a folder after it.' --from --yes
  mis '"--url" needs an address after it that starts with https:// or http://, not "github.com".' --url github.com
  mis '"--version" needs a version after it, such as 3.2.0, not "latest".' --version latest

  local v
  for v in v3.1.0 2.2.1 3.0.0-rc1; do
    clean; name="--version $v is refused before any download"
    refused 1 --version "$v" && says "This command only installs HOPS 3.2.0 and newer, not HOPS ${v#v}. Nothing was downloaded or changed." &&
      line "https://github.com/weaversgrainthorpe/HOPS/blob/v${v#v}/DEPLOY.md" && no_download && ok "$name"
  done
  clean; name="--version 3.1.0 is refused with --url too"
  refused 1 --url $LAN/good --version 3.1.0 && says "not HOPS 3.1.0" && no_download && ok "$name"
  for v in v3.2.0 3.2.0-rc1 3.10.0 4.0.0; do
    clean; name="--version $v is downloaded from its own place on GitHub"
    try 0 --version "$v" && asked "https /weaversgrainthorpe/HOPS/releases/download/v${v#v}/hops-linux-amd64" &&
      asked "https /weaversgrainthorpe/HOPS/releases/download/v${v#v}/SHA256SUMS" && called "argument: $v" && says "This is HOPS ${v#v}." && ok "$name"
  done
}

# ---- who, and on what ----

group_computer() {
  as_user() { # as_user <exit code> <command>
    local want=$1 rc=0; su sam -c "$2" < /dev/null > "$T/out" 2>&1 || rc=$?; ends "$want" $rc
  }
  clean; name="not root: the script's own line, as it was typed through curl"
  as_user 1 "cat $SCRIPT | bash -s -- --from '/home/jo/my data' --yes" &&
    says "This command changes the whole computer, so it needs the rights of an administrator. Nothing was changed. Type:" &&
    line "$LATEST | sudo bash -s -- --from '/home/jo/my data' --yes" && no_download && not_called && ok "$name"
  clean; name="not root: without options"
  as_user 1 "cat $SCRIPT | bash" && line "$LATEST | sudo bash" && no_download && ok "$name"
  clean; name="not root: --url and --version are where the line fetches install.sh"
  as_user 1 "cat $SCRIPT | bash -s -- --url $LAN/good/ --version 3.2.0" &&
    line "curl -fsSL $LAN/good/install.sh | sudo bash -s -- --url $LAN/good/ --version 3.2.0" && no_download && ok "$name"
  clean; name="not root: the downloaded file"
  as_user 1 "bash $SCRIPT --from \"/home/jo/it's\"" && line "sudo bash /packaging/install.sh --from '/home/jo/it'\\''s'" && no_download && ok "$name"
  clean; name="not root, and there is no sudo"
  without sudo
  as_user 1 "cat $SCRIPT | PATH=$few bash" && line "su -" && line "$LATEST | bash" && no_download && ok "$name"
  clean; name="not root, and there is no curl"
  without curl
  as_user 1 "cat $SCRIPT | PATH=$few bash" && line "wget -qO- ${LATEST#curl -fsSL } | sudo bash" && ok "$name"

  computer() { # computer <system> <uname -m> <dpkg, or -> <getconf LONG_BIT, or ->
    fake uname 'if [[ $1 == -s ]]; then echo '"$1"'; else echo '"$2"'; fi'
    if [[ $3 == - ]]; then fake dpkg 'exit 1'; else fake dpkg "echo $3"; fi
    if [[ $4 == - ]]; then fake getconf 'exit 1'; else fake getconf "echo $4"; fi
  }
  picks() { # picks <file> <computer>...
    local file=$1; shift
    clean; computer "$@"; name="$* gets $file"
    try 0 --url $LAN/good && asked "http /good/$file" && called "argument: --url" && ok "$name"
  }
  picks hops-linux-amd64 Linux x86_64 amd64 64
  picks hops-linux-arm64 Linux aarch64 arm64 64
  picks hops-linux-amd64 Linux x86_64 - 64
  picks hops-linux-arm64 Linux aarch64 - 64
  picks hops-linux-amd64 Linux x86_64 - -
  local c
  for c in "aarch64 armhf 32" "i686 - 32"; do # a 32-bit Raspberry Pi OS with a 64-bit kernel, and an old PC
    clean; name="32-bit: $c"
    # shellcheck disable=SC2086  # 3 words
    computer Linux $c
    refused 1 && says "This system runs a 32-bit OS, and HOPS needs a 64-bit one. On a Raspberry Pi 3, 4, 5 or Zero 2 W, install the 64-bit Raspberry Pi OS. The original Pi Zero / Zero W can't run a 64-bit OS, so it isn't supported. Nothing was changed." &&
      no_download && ok "$name"
  done

  mkdir -p "/Library/Application Support"
  local p
  for p in "arm64 arm64 0" "x86_64 amd64 0" "x86_64 arm64 1"; do
    read -r c file rosetta <<< "$p"
    clean; computer Darwin "$c" darwin-arm64 64; fake sysctl "echo $rosetta"; name="a Mac: $c, Rosetta $rosetta"
    try 0 --url $LAN/good && asked "http /good/hops-darwin-$file" && grep -q '^folder: /Library/Application Support/.hops-download' "$T/called" && ok "$name"
  done

  a_mac() { # its programs stand in for the tools of macOS, which have no options that start with --
    local p
    clean; computer Darwin arm64 - -; fake sysctl "echo 1"
    without sha256sum dpkg getconf wget
    for p in awk chmod df grep mktemp rm sed tr; do
      fake $p 'for a; do case $a in --*) echo "illegal option $a" >&2; exit 64 ;; esac; done; exec /usr/bin/'$p' "$@"'
    done
    fake shasum '[[ "$1 $2" == "-a 256" ]] && exec /usr/bin/sha256sum "$3"'
  }
  a_mac; name="a Mac with its own tools"
  try_with_few 0 --url $LAN/good --from "/Users/sam/my data" --yes && asked "http /good/hops-darwin-arm64" && called "argument: /Users/sam/my data" "rights: 700 0" &&
    saysnt "illegal option" && [[ -z $(ls -A "/Library/Application Support") ]] && ok "$name"
  a_mac; name="a Mac: not root"
  as_user 1 "cat $SCRIPT | PATH=$T/bin:$few bash -s -- --yes" && line "$LATEST | sudo bash -s -- --yes" && no_download && ok "$name"
  a_mac; name="a Mac: nothing can be written"; fake mktemp 'exit 1'
  try_with_few 1 --url $LAN/good && says "Nothing can be written to the disk that /Library/Application Support is on, so HOPS can't be installed. Nothing was changed." "Disk Utility" "First Aid" &&
    line "df -h '/Library/Application Support'" && saysnt "SD card" && no_download && not_called && ok "$name"
  a_mac; name="a Mac: the program can't be started, as on a macOS that is too old"
  try_with_few 1 --url $LAN/wrong-processor && says "can't be started on this computer. Nothing was changed." "HOPS needs macOS 13 or newer." "About This Mac" && not_called && ok "$name"
  a_mac; name="a Mac: the file arrived damaged"
  try_with_few 1 --url $LAN/damaged && says "The file hops-darwin-arm64 arrived damaged" && line "shasum -a 256 hops-* install.sh > SHA256SUMS" && not_called && ok "$name"
  clean; name="shasum, where there is no sha256sum"; without sha256sum; fake shasum '[[ "$1 $2" == "-a 256" ]] && exec /usr/bin/sha256sum "$3"'
  try_with_few 0 --url $LAN/good && called "argument: install" && try_with_few 1 --url $LAN/damaged && says "arrived damaged" && ok "$name"
  clean; name="nothing to check the download with"; without sha256sum shasum
  try_with_few 1 --url $LAN/good && says "Nothing was changed." && line "sudo apt install coreutils" && no_download && not_called && ok "$name"
  clean; name="neither curl nor wget"; without curl wget
  try_with_few 1 --url $LAN/good && says "Nothing was changed." && line "sudo apt install curl" && no_download && ok "$name"
  clean; name="only BusyBox's wget"; without curl wget; fake wget 'echo "BusyBox v1.36.1 multi-call binary."; exit 1'
  try_with_few 1 --url $LAN/good && line "sudo apt install curl" && no_download && ok "$name"

  # without sudo, as in many containers, whoever runs this is root already
  clean; name="nothing to check the download with, and no sudo"; without sha256sum shasum sudo
  try_with_few 1 --url $LAN/good && line "apt install coreutils" && saysnt sudo && ok "$name"
  clean; name="neither curl nor wget, and no sudo"; without curl wget sudo
  try_with_few 1 --url $LAN/good && line "apt install curl" && saysnt sudo && ok "$name"
  clean; name="an older HOPS, and no sudo"; without sudo
  try_with_few 1 --url $LAN/old && line "curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/download/v<version>/install.sh | bash -s -- --version <version>" && saysnt sudo && ok "$name"

  mkdir -p /snap/bin # a curl that was installed with snap can write only in the home folder
  printf '#!/bin/bash\nto=; for a; do [[ $was != -o ]] || to=$a; was=$a; done\n[[ -z $to || $to == /root/* ]] || exit 23\nexec /usr/bin/curl "$@"\n' > /snap/bin/curl
  chmod 755 /snap/bin/curl
  clean; name="a curl from snap: wget is used"; without curl; few=/snap/bin:$few
  try_with_few 0 --url $LAN/good && called "argument: install" && ok "$name"
  clean; name="a curl from snap, and no wget"; without curl wget; few=/snap/bin:$few
  try_with_few 1 --url $LAN/good && says "The curl on this computer was installed with snap, and that one can't save files where HOPS goes. Nothing was changed." &&
    line "sudo apt install curl" && no_download && ok "$name"
  clean; name="a curl from snap, no wget and no sudo"; without curl wget sudo; few=/snap/bin:$few
  try_with_few 1 --url $LAN/good && line "apt install curl" && saysnt sudo && ok "$name"
  rm -r /snap
}

# ---- the download, with curl and with wget ----

want() { # want <what this is> <kind, or github:<kind>> <text>...
  local what=$1 kind=$2; shift 2
  clean; name="$tool: $what"
  if [[ $kind == github:* ]]; then echo "${kind#github:}" > "$T/github"; try_with_few 1 "${extra[@]}"; else try_with_few 1 --url "$LAN/$kind" "${extra[@]}"; fi &&
    says "$@" && not_called && nothing_left && ok "$name"
}
by_tool() { # by_tool <curl or wget>
  local tool=$1
  if [[ $tool == curl ]]; then without; else without curl; fi
  local extra=(--yes)
  clean; name="$tool: from GitHub, which sends it on to another https:// address"
  try_with_few 0 && asked "https /weaversgrainthorpe/HOPS/releases/latest/download/hops-linux-amd64" && asked "https /assets/good@3.2.0/hops-linux-amd64" &&
    says "Downloading HOPS for this computer from GitHub. This can take a few minutes." "This is HOPS 3.2.0." && saysnt "http://" && nothing_left && ok "$name"
  clean; name="$tool: from a place of your own, with a / at its end"
  try_with_few 0 --url $LAN/good// && asked "http /good/SHA256SUMS" && says "nothing proves who sends the files" && ok "$name"
  clean; name="$tool: sent on to a path without its host"
  try_with_few 0 --url $LAN/sent-on && asked "http /good/hops-linux-amd64" && ok "$name"

  want "never from https:// to http://" github:to-http "Couldn't get the file SHA256SUMS from GitHub, so HOPS wasn't downloaded. Nothing was changed."
  ! grep -q '^http ' "$T/requests" || bad "$tool: http:// was asked after all"
  want "the file arrived damaged" damaged "The file hops-linux-amd64 arrived damaged: it isn't the one in the list at \"$LAN/damaged\" (SHA256SUMS). HOPS wasn't started, and nothing was changed."
  want "cut off halfway" halfway "The download from \"$LAN/halfway\" was cut off halfway, so what came wasn't used. Nothing was changed."
  want "it stops coming halfway" stuck "was cut off halfway"
  want "no such file at --url" 404 "There is no file SHA256SUMS at \"$LAN/404\". Nothing was changed." "The address after --url must be of a folder that holds SHA256SUMS and hops-linux-amd64."
  want "refused" 403 "Couldn't get the file SHA256SUMS from \"$LAN/403\", so HOPS wasn't downloaded. Nothing was changed."
  clean; name="$tool: nothing answers"
  try_with_few 1 --url http://jo:secret@127.0.0.1:9/hops && says "Couldn't get the file SHA256SUMS from \"http://127.0.0.1:9/hops\"" "run the same command again" && saysnt secret &&
    if [[ $tool == curl ]]; then line "curl -IL http://127.0.0.1:9/hops/SHA256SUMS"; else line "wget --spider http://127.0.0.1:9/hops/SHA256SUMS"; fi &&
    not_called && nothing_left && ok "$name"
  clean; name="$tool: a certificate that isn't trusted"
  grep -q other.example.com /etc/hosts || echo "127.0.0.1 other.example.com" >> /etc/hosts
  try_with_few 1 --url https://other.example.com/good && says "Couldn't get the file SHA256SUMS from \"https://other.example.com/good\"" && not_called && ok "$name"
}
group_curl() { by_tool curl; }
group_wget() { by_tool wget; }

group_download() { # what is the same with both
  local tool=curl extra=()
  without
  clean; name="a list with * before the names"
  try 0 --url $LAN/star && ok "$name"
  want "damaged, from GitHub" github:damaged "arrived damaged" "https://github.com/weaversgrainthorpe/HOPS/issues"
  want "the file isn't in SHA256SUMS" no-entry "The file SHA256SUMS at \"$LAN/no-entry\" doesn't have hops-linux-amd64 in it, so that can't be checked. It wasn't downloaded, and nothing was changed." "sha256sum hops-* install.sh > SHA256SUMS"
  ! grep -q hops-linux "$T/requests" || bad "a file that can't be checked was downloaded"
  want "a page to sign in to a network" github:sign-in-page "The list of checksums that came from GitHub (SHA256SUMS) doesn't have hops-linux-amd64 in it" "Something on your network may have answered in its place."
  want "GitHub hasn't got the newest one" github:404 "GitHub has no file SHA256SUMS for this HOPS. Nothing was changed."
  extra=(--version 3.9.9)
  want "no such version" github:404 "GitHub has no HOPS 3.9.9. Nothing was changed." "https://github.com/weaversgrainthorpe/HOPS/releases"
  extra=()
  want "an older HOPS is never run (--url)" old "What came from \"$LAN/old\" is a HOPS older than 3.2.0, or it isn't HOPS. It wasn't started, and nothing was changed."
  extra=(--version 3.2.0)
  want "an older HOPS is never run (under a newer number)" github:old "What came from GitHub is a HOPS older than 3.2.0, or it isn't HOPS."
  extra=()
  want "a program that can't be started here" wrong-processor "can't be started on this computer. Nothing was changed." && saysnt macOS
  clean; name="another version than was asked for"
  refused 1 --url $LAN/good --version 3.2.1 && says "The HOPS from \"$LAN/good\" is version 3.2.0, not 3.2.1. It wasn't installed, and nothing was changed." && ok "$name"
  clean; name="the version that was asked for, from --url"
  try 0 --url $LAN/good@3.2.0-rc1 --version v3.2.0-rc1 && called "argument: v3.2.0-rc1" && ok "$name"
}

# ---- hops install is called ----

group_called() {
  clean; name="the options go on as they were typed, and nothing is added"
  mkdir -p /srv/a/data
  ( cd /srv/a && PATH="$T/bin:$PATH" bash $SCRIPT --url $LAN/good --yes --from data --port=8080 --host 192.0.2.7 < /dev/null > "$T/out" 2>&1 )
  local rc=$?
  ends 0 $rc && [[ $(grep -c ^argument: "$T/called") == 9 ]] && called "argument: install" "argument: --url" "argument: $LAN/good" "argument: --yes" "argument: --from" "argument: data" \
    "argument: --port=8080" "argument: --host" "argument: 192.0.2.7" "in: /srv/a" "user: 0" && ok "$name" || bad "$name: 9 words"
  clean; name="without options, only the word install"
  try 0 && [[ $(grep -c ^argument: "$T/called") == 1 ]] && called "argument: install" && ok "$name"
  clean; name="a folder with spaces and quotes"
  try 0 --url $LAN/good --from "/srv/jo's  data/*" && called "argument: /srv/jo's  data/*" && ok "$name"
  clean; name="it runs from a new folder of root's in /opt, which is gone afterwards"
  try 0 --url $LAN/good && called "rights: 700 0" && grep -q '^folder: /opt/.hops-download\.' "$T/called" && nothing_left && ok "$name"
  clean; name="typed with sh"
  local rc=0; dash -s -- --yes < $SCRIPT > "$T/out" 2>&1 || rc=$?
  ends 2 $rc && says 'Nothing was changed. Type "bash" in place of "sh", and run the same command again.' && not_called && no_download && ok "$name"
  local code
  for code in 0 1 2 130; do
    clean; name="exit code $code of hops install is the script's"; echo "exit $code" > "$T/hops-does"
    try "$code" --url $LAN/good && nothing_left && ok "$name"
  done

  clean; name="curl … | bash: the script isn't given to hops install"
  rc=0; cat $SCRIPT | bash -s -- --url $LAN/good > "$T/out" 2>&1 || rc=$?
  ends 0 $rc && called "input: 0 bytes" "argument: $LAN/good" && ok "$name"
  clean; name="an answer that is piped in isn't taken for one"
  rc=0; echo y | bash $SCRIPT --url $LAN/good > "$T/out" 2>&1 || rc=$?
  ends 0 $rc && called "input: 0 bytes" && ok "$name"

  clean; name="a script that was cut off runs nothing, wherever that was"
  local size n cut=0 b
  size=$(($(wc -c < $SCRIPT) - 1)) # without the last end of line, nothing is missing
  for b in curl wget id uname mktemp awk find sha256sum; do fake "$b" "echo $b >> $T/ran; exit 1"; done
  rm -f "$T/ran"
  for (( n = 1; n < size; n += (size - n > 200 ? 101 : 1) )); do
    head -c "$n" $SCRIPT | PATH="$T/bin:$PATH" bash -s -- --url $LAN/good > "$T/cut" 2>&1
    [[ ! -e $T/ran ]] && ! grep -q Downloading "$T/cut" || { bad "$name: $n of $size bytes ran $(sort -u "$T/ran" 2>/dev/null | tr '\n' ' ')"; break; }
    cut=$((cut + 1))
  done
  (( cut > 200 && n >= size )) && no_download && ok "$name ($cut places)"
}

# ---- in a terminal ----

group_terminal() {
  local pty n line="cat $SCRIPT | sudo bash -s -- --url $LAN/good"
  type_it() { # type_it <exit code> <command> <wait for> <type>...
    local want=$1 rc=0; shift
    python3 $HERE/terminal.py sam "$@" > "$T/out" 2>&1 || rc=$?
    ends "$want" $rc
  }
  for pty in use_pty '!use_pty'; do
    echo "Defaults $pty" > /etc/sudoers.d/zz-made-up; chmod 440 /etc/sudoers.d/zz-made-up
    clean; name="curl … | sudo bash ($pty): the question is asked and answered in the terminal"; echo ask > "$T/hops-does"
    type_it 0 "$line" "[y/N] " 'yes please\n' && called "answer: yes please" "input: 0 bytes" "user: 0" && nothing_left && ok "$name"
    clean; name="Ctrl+C ($pty) goes to hops install, which is waited for"; echo follow > "$T/hops-does"
    type_it 1 "$line" "Working ..." '\x03' && called "Ctrl+C" "still there after Ctrl+C" && says "Everything was put back." && saysnt "Stopped." && nothing_left && ok "$name"
    clean; name="Ctrl+C ($pty) during the download"
    type_it 130 "cat $SCRIPT | sudo bash -s -- --url $LAN/slow" "Downloading" '\x03' && says "Stopped. Nothing was changed." && not_called && nothing_left && ok "$name"
    clean; name="the window is closed ($pty): hops install goes on to its end, and then the folder goes"; echo window > "$T/hops-does"
    type_it 129 "$line" "Working ..." close
    n=0; until grep -q 'the work was done' "$T/called" || (( n++ > 100 )); do sleep 0.1; done
    sleep 0.5
    called "the window is gone" "the work was done" && nothing_left && ! pgrep -f 'bash -s -- --url' > /dev/null && ok "$name"
  done
  rm -f /etc/sudoers.d/zz-made-up
  clean; name="the script alone is told to stop (kill) while hops install runs: it is waited for"; echo follow > "$T/hops-does"
  bash $SCRIPT --url $LAN/good < /dev/null > "$T/out" 2>&1 &
  local script=$! rc=0; n=0
  until grep -q Working "$T/out" 2>/dev/null || (( n++ > 100 )); do sleep 0.1; done
  kill -TERM "$script"; sleep 0.5
  if kill -0 "$script" 2>/dev/null; then echo "Ctrl+C" >> "$T/called"; wait "$script" || rc=$?; ends 1 $rc && called "still there after Ctrl+C" && nothing_left && ok "$name"
  else bad "$name: it ended first"; fi
}

# ---- where it is downloaded to ----

cant_write() { # cant_write <option>...
  try_with_few 1 "$@" && not_called && nothing_left && saysnt noexec &&
    says "Nothing can be written to the disk that /opt is on, so HOPS can't be installed. Nothing was changed." "read-only" "SD card" && line "df -h /opt" && ok "$name"
}
group_noexec() { # /opt is mounted noexec
  clean; name="no program can be started from /opt"
  refused 1 --url $LAN/good && no_download && says "No program can be started from /opt, so HOPS can't be installed. Nothing was changed." && line "sudo mount -o remount,exec /opt" && ok "$name"
  clean; name="no program can be started from /opt, and there is no sudo"; without sudo
  try_with_few 1 --url $LAN/good && line "mount -o remount,exec /opt" && saysnt sudo && ok "$name"
}
group_readonly() { # /opt is read-only
  clean; name="/opt is read-only"; without; cant_write --url $LAN/good && no_download
}
group_full() { # /opt has 2 MB
  local tool
  for tool in curl wget; do
    if [[ $tool == curl ]]; then without; else without curl; fi
    clean; name="$tool: the disk gets full during the download"; cant_write --url $LAN/big
  done
  head -c 3000000 /dev/zero > /opt/full 2>/dev/null
  clean; name="the disk is full already"; cant_write --url $LAN/good && no_download
}

start_server
for g in "$@"; do "group_$g"; done
verdict
echo "in the container: $pass passed, $failn failed"
(( failn == 0 && pass > 0 ))
