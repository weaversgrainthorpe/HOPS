#!/usr/bin/env bash
# HOPS installer and upgrader: https://github.com/weaversgrainthorpe/HOPS
#
#   curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
#
# This script only downloads the HOPS program for this computer, checks it and runs it: `hops install`, with the
# options that were given to this script. What is found on this computer, what is changed and how it is put back
# when something fails is all in that program (backend/internal/selfinstall).
#
# Runs with bash 3.2 and the tools of macOS too. There is no `set -e`: each step that can fail says so in words.
{ # Everything is inside these brackets, so that nothing of a script that was cut off while it came in is run.
set -uf

RELEASES=https://github.com/weaversgrainthorpe/HOPS/releases
ISSUES=https://github.com/weaversgrainthorpe/HOPS/issues
# Each HOPS program that has `hops install` has this line of its help in it (installUsage in backend/cmd/hops/install.go),
# and no older one has. An older one is never run: HOPS 2 doesn't know the word install, and would start as root.
INSTALLS_ITSELF="hops install [options]"

print_help() {
  cat <<'HELP'
Usage:
  curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash
  curl -fsSL https://github.com/weaversgrainthorpe/HOPS/releases/latest/download/install.sh | sudo bash -s -- [options]
  sudo bash install.sh [options]

This installs HOPS on this computer, or upgrades the HOPS that is here. It downloads HOPS and checks the download. HOPS
then shows what it found and what it will do, and asks you. Where it can't ask, as in a script of your own, it goes ahead
with an install or an upgrade, but moves a HOPS to another place only with --yes.

Options:
  --yes                don't ask, go ahead. What HOPS isn't sure about is still not done
  --from <folder>      the data folder of the HOPS to upgrade: the one with the file hops.db in it
  --host <address>     have HOPS answer on this address only. Without it, it is as Settings in HOPS says
  --port <number>      go ahead only if this is the port that HOPS answers on
  --version <version>  install this version, such as 3.2.0, and not the newest one. It can't be older than 3.2.0
  --url <address>      download from this folder on a web server, and not from GitHub. It must hold SHA256SUMS and the
                       program for this computer, such as hops-linux-amd64
  --help, -h           show this, and do nothing

--url and --version together: the download comes from the address after --url, and is only installed if it is the version
after --version.
HELP
}

# ---- what is shown ----

folder=""    # of the download
running=0    # hops install has been started
began=0      # something has been shown

# told <text>... shows each on lines of 90 at most. One that starts with 2 spaces is to be typed, or a list, and stays as it is.
told() {
  local text word line
  for text in "$@"; do
    case $text in '' | '  '*) printf '%s\n' "$text"; continue ;; esac
    line=""
    for word in $text; do
      if [ -n "$line" ] && [ $((${#line} + 1 + ${#word})) -gt 90 ]; then
        printf '%s\n' "$line"
        line=$word
      else
        line="${line:+$line }$word"
      fi
    done
    printf '%s\n' "$line"
  done
}

say() { told "$@"; began=1; }

# stop <text>... ends the command. The texts say what is wrong, that nothing was changed, and what to do.
stop() {
  if [ "$began" = 1 ]; then echo >&2; fi
  told "$@" >&2
  exit 1
}

# mistyped <line> ends it for an option that isn't right.
mistyped() {
  told "$1 Nothing was downloaded or changed." "" >&2
  print_help >&2
  exit 2
}

# shown <text>: what was typed, without what a terminal would obey.
shown() { printf '%s' "$1" | LC_ALL=C tr -d '\000-\037\177'; }

# quoted <word>: as it has to be typed.
quoted() {
  case $1 in
    '' | *[!A-Za-z0-9_./:=,@%+-]*) printf "'%s'" "$(printf '%s' "$1" | sed "s/'/'\\\\''/g")" ;;
    *) printf '%s' "$1" ;;
  esac
}

# line_to_type <sudo or nothing> <option>...: this command, as it was typed.
line_to_type() {
  local with=$1 file=${BASH_SOURCE[0]:-} out word
  shift
  if [ -n "$file" ] && [ -f "$file" ]; then
    out="${with}bash $(quoted "$file")"
  else
    if command -v curl >/dev/null 2>&1 || ! command -v wget >/dev/null 2>&1; then out="curl -fsSL"; else out="wget -qO-"; fi
    out="$out $(quoted "$url/install.sh") | ${with}bash"
    if [ $# -gt 0 ]; then out="$out -s --"; fi
  fi
  for word in ${1+"$@"}; do out="$out $(quoted "$word")"; done
  printf '%s' "$out"
}

# ---- how it ends ----

# shellcheck disable=SC2317  # these 2 are called by the traps
clean_up() {
  local code=$?
  if [ -n "$folder" ] && ! rm -rf "$folder"; then
    told "The folder of the download couldn't be removed. It isn't needed any more, and does no harm. To remove it, type:" \
      "  sudo rm -rf $(quoted "$folder")" >&2
  fi
  exit "$code"
}

# A signal that comes while hops install runs is for that, and it is waited for: after Ctrl+C it puts everything back, and
# when the window is closed it goes on to its end. (bash runs this when the program that it waits for has ended. Because
# it is a handler, and not '', that program still gets the signal.)
# shellcheck disable=SC2317
signalled() {
  if [ "$running" = 1 ]; then return; fi
  if [ "$1" != 129 ]; then printf '\n%s\n' "Stopped. Nothing was changed." >&2; fi
  exit "$1"
}

# ---- the options ----

read_options() {
  local option value needs
  while [ $# -gt 0 ]; do
    option=${1%%=*}
    case $option in
      -h | --help) print_help; exit 0 ;;
      --yes)
        if [ "$1" != --yes ]; then mistyped "\"--yes\" is typed by itself, without \"$(shown "${1#--yes}")\"."; fi
        shift
        continue ;;
      --url | --host) needs="an address after it" ;;
      --version) needs="a version after it" ;;
      --from) needs="a folder after it" ;;
      --port) needs="a number from 1 to 65535 after it" ;;
      -*) mistyped "There is no option \"$(shown "$option")\"." ;;
      *) mistyped "\"$(shown "$1")\" isn't an option." ;;
    esac
    needs="\"$option\" needs $needs"
    if [ "$1" != "$option" ]; then
      value=${1#*=}
    else
      value=${2-}
      case $value in -*) value="" ;; esac # the next option
      if [ -n "$value" ]; then shift; fi
    fi
    shift
    if [ -z "$value" ]; then mistyped "$needs."; fi
    case $option in
      --url)
        if ! [[ $value =~ ^https?://[^/[:space:]][^[:space:]]*$ ]]; then
          mistyped "$needs that starts with https:// or http://, not \"$(shown "$value")\"."
        fi
        url=$value ;;
      --version)
        if ! [[ $value =~ ^v?([0-9]{1,6})\.([0-9]{1,6})\.([0-9]{1,6})(-[A-Za-z0-9.]+)?$ ]]; then
          mistyped "$needs, such as 3.2.0, not \"$(shown "$value")\"."
        fi
        version=${value#v}
        old=0
        if ((10#${BASH_REMATCH[1]} < 3 || (10#${BASH_REMATCH[1]} == 3 && 10#${BASH_REMATCH[2]} < 2))); then old=1; fi ;;
      --port)
        if ! [[ $value =~ ^[0-9]{1,6}$ ]] || ((10#$value < 1 || 10#$value > 65535)); then
          mistyped "$needs, not \"$(shown "$value")\"."
        fi ;;
    esac
  done
}

# ---- this computer ----

# which_file sets $file: the name of the program for this computer.
which_file() {
  local system machine bits="" kind
  local no32="This system runs a 32-bit OS, and HOPS needs a 64-bit one. On a Raspberry Pi 3, 4, 5 or Zero 2 W, install the 64-bit Raspberry Pi OS. The original Pi Zero / Zero W can't run a 64-bit OS, so it isn't supported."
  system=$(uname -s) || system=unknown
  machine=$(uname -m) || machine=unknown
  case $system in
    Linux)
      # What the system is made for, not its kernel: a 32-bit Raspberry Pi OS can have a 64-bit kernel.
      if command -v dpkg >/dev/null 2>&1 && kind=$(dpkg --print-architecture 2>/dev/null) && [ -n "$kind" ]; then
        machine=$kind
      else
        bits=$(getconf LONG_BIT 2>/dev/null) || bits=""
      fi
      case $machine in
        amd64 | x86_64) file=hops-linux-amd64 ;;
        arm64 | aarch64) file=hops-linux-arm64 ;;
        armhf | armel | armv6l | armv7l | armv8l | i?86) bits=32 ;;
      esac
      if [ "$bits" = 32 ]; then stop "$no32 Nothing was changed."; fi ;;
    Darwin)
      # A Terminal under Rosetta says x86_64 on a Mac with an Apple chip.
      if [ "$machine" = x86_64 ] && [ "$(sysctl -n hw.optional.arm64 2>/dev/null)" = 1 ]; then machine=arm64; fi
      case $machine in
        x86_64) file=hops-darwin-amd64 ;;
        arm64) file=hops-darwin-arm64 ;;
      esac ;;
    *)
      stop "There is no HOPS for this computer's system, \"$(shown "$system")\". Nothing was changed. HOPS runs on Linux, macOS and Windows. The guide says how to install it on each:" \
        "  https://github.com/weaversgrainthorpe/HOPS/blob/main/DEPLOY.md" ;;
  esac
  if [ -z "$file" ]; then
    stop "There is no HOPS for this computer's processor, \"$(shown "$machine")\". Nothing was changed." \
      "HOPS runs on 64-bit Intel and AMD processors (x86_64), and on 64-bit ARM ones (arm64), such as a Raspberry Pi's."
  fi
}

# find_tools sets $fetcher and $hasher.
find_tools() {
  local install="On Debian, Ubuntu and Raspberry Pi OS, this installs it:" again="Then run the same command again."
  if command -v curl >/dev/null 2>&1; then
    fetcher=curl
  elif command -v wget >/dev/null 2>&1 && wget --version 2>/dev/null | grep -q '^GNU Wget'; then
    fetcher=wget # the small wget of BusyBox can't be told to stay on https
  else
    stop "This command needs the program \"curl\" to download HOPS, and this computer hasn't got it. Nothing was changed." \
      "$install" "  sudo apt install curl" "$again"
  fi
  if command -v sha256sum >/dev/null 2>&1; then
    hasher=sha256sum
  elif command -v shasum >/dev/null 2>&1; then
    hasher="shasum -a 256" # macOS
  else
    stop "This command needs the program \"sha256sum\" to check the download, and this computer hasn't got it. Nothing was changed." \
      "$install" "  sudo apt install coreutils" "$again"
  fi
}

# ---- a folder for the download ----

# make_folder sets $folder: a new one of root's, where a program can be started.
make_folder() {
  local place
  case $file in
    hops-darwin-*) set -- "/Library/Application Support" /var/root ;;
    *) set -- /opt /var/lib ;; # as hops install does with its own
  esac
  for place in "$@"; do
    folder=$(mktemp -d "$place/.hops-download.XXXXXX" 2>/dev/null) || folder=""
    if [ -n "$folder" ] && printf '#!/bin/sh\n' 2>/dev/null >"$folder/try" && chmod 700 "$folder/try" && "$folder/try" 2>/dev/null; then
      return
    fi
    if [ -n "$folder" ]; then rm -rf "$folder"; fi
    folder=""
    say "No program can be started from \"$place\". Its disk may be mounted with the option noexec, or be full."
  done
  stop "HOPS can't be installed yet, as it needs one of those folders. Nothing was changed." \
    "To let programs run from the disk of \"$1\", until this computer starts again, type:" \
    "  sudo mount -o remount,exec $(quoted "$(df -Pk "$1" | sed -n '2s/^.*%[[:space:]]*//p')")" \
    "To see how full each disk is, type:" "  df -h" "Once that is put right, run the same command again."
}

# ---- the download ----

# fetch <name>: that file from $url, into $folder. It ends the command when that fails.
fetch() {
  local to=$folder/$1 how status=""
  how=failed
  if [ "$fetcher" = curl ]; then with_curl "$url/$1" "$to"; else with_wget "$url/$1" "$to"; fi
  # A connection that ended is something else when part of the file had come.
  case $how in name | silent | slow | failed) if [ -s "$to" ]; then how=halfway; fi ;; esac
  if [ "$how" != ok ]; then not_fetched "$1"; fi
}

# with_curl and with_wget <address> <file> set $how: ok, or what went wrong.
with_curl() {
  local only="=http,https"
  case $1 in https://*) only="=https" ;; esac
  status=$(curl -gfsL --proto "$only" --proto-redir "$only" --retry 3 --connect-timeout 15 --speed-limit 1 --speed-time 20 \
    -w '%{http_code}' -o "$2" "$1" </dev/null)
  case $? in
    0) how=ok ;;
    1) how=unsafe ;;
    5 | 6) how=name ;;
    7) how=silent ;;
    18) how=halfway ;;
    22 | 47) how=refused ;; # 47: sent on again and again
    23) how=unwritten ;;
    28) how=slow ;;
    35 | 51 | 53 | 54 | 58 | 59 | 60 | 66 | 77 | 80 | 82 | 83 | 90 | 91) how=certificate ;;
  esac
}

# wget goes on to an http:// address even with --https-only (that is for -r), so each step is taken here, one at a time.
with_wget() {
  local at=$1 to=$2 said code next
  for _ in 1 2 3 4 5 6 7 8 9 10; do
    said=$(LC_ALL=C wget -nv --server-response --max-redirect=0 --tries=3 --timeout=15 -O "$to" "$at" 2>&1 </dev/null)
    code=$?
    status=$(printf '%s\n' "$said" | awk '$1 ~ /^HTTP\// { s = $2 } END { print s }')
    case $code in
      0) how=ok; return ;;
      3) how=unwritten; return ;;
      4)
        how=silent
        case $said in *"unable to resolve"*) how=name ;; *"timed out"*) how=slow ;; esac
        return ;;
      5) how=certificate; return ;;
      8) how=refused ;;
      *) how=failed; return ;;
    esac
    next=$(printf '%s\n' "$said" | tr -d '\r' | awk 'tolower($1) == "location:" { l = $2 } END { print l }')
    case $status in 3??) ;; *) return ;; esac
    case $next in
      '') return ;;
      *://*) ;;
      /*) next=$(printf '%s' "$at" | sed 's|^\([a-z]*://[^/]*\).*|\1|')$next ;;
      *) return ;;
    esac
    case $1,$next in https://*,https://* | http://*,http://* | http://*,https://*) ;; *) how=unsafe; return ;; esac
    at=$next
  done
}

# not_fetched <name> ends the command, and says why.
not_fetched() {
  local name=$1 again="Then run the same command again." host test reason
  host=$(printf '%s' "$url" | sed 's|^\([a-z]*://\)\([^/]*@\)\{0,1\}\([^/]*\).*|\1\3|')
  if [ "$fetcher" = curl ]; then test="  curl -I $(quoted "$host")"; else test="  wget --spider $(quoted "$host")"; fi
  case $how in
    name | silent | slow | failed)
      case $how in
        name) reason="Its name couldn't be looked up." ;;
        silent) reason="Nothing answered there." ;;
        slow) reason="It took too long to answer." ;;
        *) reason="The connection was lost before anything came." ;;
      esac
      local check="Check that this computer is on the network, and that the address is right."
      if [ "$from" = GitHub ]; then check="Check that this computer can reach the internet."; fi
      stop "Couldn't reach $from, so HOPS wasn't downloaded. Nothing was changed. $reason" \
        "$check To test it, type:" "$test" "When that shows an answer, run the same command again." ;;
    halfway)
      stop "The download from $from was cut off halfway, so what came wasn't used. Nothing was changed." \
        "The connection was lost, or nothing came any more. Run the same command again." ;;
    unwritten)
      stop "There is no room for the download on the disk that ${folder%/*} is on, or nothing can be written to it. HOPS wasn't downloaded, and nothing was changed." \
        "Make room on that disk. To see how full it is, type:" "  df -h $(quoted "${folder%/*}")" "$again" ;;
    certificate)
      stop "Couldn't make a safe connection to $from, so HOPS wasn't downloaded. Nothing was changed." \
        "This is often because the date of this computer is wrong. It says that it is now $(LC_ALL=C date '+%d %B %Y at %H:%M' | sed 's/^0//')." \
        "If that isn't right, put it right first. Where the clock is set over the network, type:" "  sudo timedatectl set-ntp true" \
        "If the date is right, the list of certificates that this computer trusts may be missing or too old. On Debian, Ubuntu and Raspberry Pi OS, this puts it right:" \
        "  sudo apt install ca-certificates" "$again" ;;
    unsafe)
      stop "$from sent this command on to an address that doesn't start with https://, so HOPS wasn't downloaded. Nothing was changed." \
        "Something on your network may have answered in its place. Run the same command again, or try another network." ;;
  esac
  case $status in
    404 | 410)
      if [ "$from" != GitHub ]; then
        stop "There is no file $name at $from. Nothing was changed." \
          "The address after --url must be of a folder that holds SHA256SUMS and $file. Check it, then run the command again with the right one."
      elif [ -n "$version" ] && [ "$name" = SHA256SUMS ]; then
        stop "GitHub has no HOPS $version. Nothing was changed. The versions that it has are listed here:" "  $RELEASES" \
          "Run the command again with one of those after --version, or without --version for the newest."
      fi
      stop "GitHub has no file $name for this HOPS. Nothing was changed." \
        "A new version may be on its way there just now. Wait a few minutes, then run the same command again. If it still says this, please tell us:" "  $ISSUES" ;;
    401 | 403 | 407)
      stop "$from refused to give the file $name, so HOPS wasn't downloaded. Nothing was changed." \
        "It may want a name and password, or a proxy or firewall on your network may be in between. To see what answers, type:" "$test" \
        "Once that is put right, run the same command again." ;;
  esac
  stop "$from has a problem of its own just now and didn't give the file $name, so HOPS wasn't downloaded. Nothing was changed." \
    "Wait a few minutes, then run the same command again."
}

# download puts the program in $folder, checked.
download() {
  local listed got
  say "Downloading HOPS${version:+ $version} for this computer from $from ..."
  fetch SHA256SUMS
  listed=$(awk -v f="$file" '$2 == f || $2 == "*" f { print tolower($1); exit }' "$folder/SHA256SUMS")
  if ! [[ $listed =~ ^[0-9a-f]{64}$ ]]; then
    if [ "$from" = GitHub ]; then
      stop "The list of checksums that came from GitHub (SHA256SUMS) doesn't have $file in it, so that can't be checked. It wasn't downloaded, and nothing was changed." \
        "Something on your network may have answered in its place. Run the same command again, or try another network. If it still says this, please tell us:" "  $ISSUES"
    fi
    stop "The file SHA256SUMS at $from doesn't have $file in it, so that can't be checked. It wasn't downloaded, and nothing was changed." \
      "Make that list again. In the folder with the programs, type:" "  sha256sum hops-* install.sh > SHA256SUMS" "Then run the same command again."
  fi
  fetch "$file"
  # shellcheck disable=SC2086  # it can be a program and its options
  got=$($hasher "$folder/$file" | awk '{ print $1 }')
  if [ "$got" != "$listed" ]; then
    set -- "The file $file arrived damaged: it isn't the one in the list at $from (SHA256SUMS). HOPS wasn't started, and nothing was changed."
    if [ "$from" = GitHub ]; then
      stop "$1" "Run the same command again. If it says this once more, somebody may have changed that file. Please tell us:" "  $ISSUES"
    fi
    stop "$1" "Run the same command again. If it says this once more, the list may be older than the file, or somebody may have changed the file. If you put it there yourself, make the list again. In the folder with the programs, type:" \
      "  sha256sum hops-* install.sh > SHA256SUMS"
  fi
  say "It arrived undamaged."
}

# look_at_it finds out what was downloaded. It is only started when it is known to have `hops install`.
look_at_it() {
  local has
  if ! LC_ALL=C grep -qF "$INSTALLS_ITSELF" "$folder/$file"; then
    if [ "$from" != GitHub ]; then
      stop "The file $file from $from is a HOPS older than 3.2.0, or it isn't HOPS. This command only installs HOPS 3.2.0 and newer, so it wasn't started, and nothing was changed." \
        "Put HOPS 3.2.0 or newer there, then run the same command again. Or leave out --url: HOPS then comes from GitHub. An older HOPS has its steps in the guide of its own version:" \
        "  https://github.com/weaversgrainthorpe/HOPS/blob/v<version>/DEPLOY.md" "Change <version> to that version, such as 3.1.0."
    elif [ -n "$version" ]; then
      stop "What GitHub has as HOPS $version isn't that, so it wasn't started, and nothing was changed. Please tell us:" "  $ISSUES"
    fi
    stop "The newest HOPS on GitHub is older than 3.2.0, and this command only installs HOPS 3.2.0 and newer. It wasn't started, and nothing was changed." \
      "Look in this list for a version that is newer:" "  $RELEASES" \
      "Then type this line, with that version in both places of <version>, such as 3.2.0-rc1:" "  curl -fsSL $RELEASES/download/v<version>/install.sh | sudo bash -s -- --version <version>"
  fi
  if ! chmod 700 "$folder/$file" || ! has=$("$folder/$file" --version 2>/dev/null </dev/null); then
    stop "The HOPS that was downloaded, $file, can't be started on this computer. Nothing was changed." \
      "To see what this computer is, type:" "  uname -a" "Please tell us, with what that shows:" "  $ISSUES"
  fi
  if [ -n "$version" ] && [ "$has" != "$version" ]; then
    stop "The HOPS from $from is version $(shown "$has"), not $version. It wasn't installed, and nothing was changed." \
      "To install HOPS $(shown "$has"), run the command again with that after --version."
  fi
}

# ---- main ----

main() {
  # `local` in bash is seen by the functions that are called from here.
  local url="" version="" old=0 from=GitHub file="" fetcher="" hasher=""
  read_options ${1+"$@"}
  if [ "$old" = 1 ]; then
    stop "This command only installs HOPS 3.2.0 and newer, not HOPS $version. Nothing was downloaded or changed." \
      "The steps for HOPS $version are in the guide of that version:" \
      "  https://github.com/weaversgrainthorpe/HOPS/blob/v$version/DEPLOY.md"
  fi
  if [ -n "$url" ]; then
    while [ "${url%/}" != "$url" ]; do url=${url%/}; done
    from="\"$(shown "$url" | sed 's|^\([a-z]*://\)[^/]*@|\1|')\"" # without a password that is in it
  elif [ -n "$version" ]; then
    url=$RELEASES/download/v$version
  else
    url=$RELEASES/latest/download
  fi

  if [ "$(id -u)" != 0 ]; then
    if command -v sudo >/dev/null 2>&1; then
      stop "This command changes the whole computer, so it needs the rights of an administrator. Nothing was changed. Type:" \
        "  $(line_to_type "sudo " ${1+"$@"})"
    fi
    stop "This command changes the whole computer, so it needs the rights of an administrator. Nothing was changed. This computer has no sudo, so first become root, with root's password. Type:" "  su -" "Then type:" \
      "  $(line_to_type "" ${1+"$@"})"
  fi

  which_file
  find_tools
  trap clean_up EXIT
  trap 'signalled 130' INT
  trap 'signalled 143' TERM
  trap 'signalled 129' HUP
  trap 'signalled 141' PIPE
  case $url in
    http://*) say "The address after --url starts with http://, so nothing proves who sends the files. The check only shows that they arrive undamaged. Use such an address only on a network of your own." ;;
  esac
  make_folder
  download
  look_at_it

  echo
  # Its input isn't this script's, which is the script itself in `curl … | sudo bash`. It asks its questions in the terminal.
  running=1
  "$folder/$file" install ${1+"$@"} </dev/null
}

main ${1+"$@"}
exit
}
