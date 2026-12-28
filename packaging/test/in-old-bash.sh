#!/usr/bin/env bash
# install.sh with bash 3.2, which is the one of macOS. It runs inside a throwaway container; run-tests.sh starts it. That
# has no curl, so a small one is made here that gives files from a folder: this is about bash, not about the download.
[[ -e /.dockerenv && $(id -u) == 0 && ${HOPS_THROWAWAY:-} == yes ]] || { echo "in-old-bash.sh runs only in the container that run-tests.sh makes."; exit 2; }
[[ ${BASH_VERSINFO[0]}.${BASH_VERSINFO[1]} == 3.2 ]] || { echo "FAIL: this is bash $BASH_VERSION, not 3.2"; exit 1; }
# shellcheck disable=SC2016  # those lines are for another shell
pass=0 failn=0
ok() { echo "PASS: bash 3.2: $1"; pass=$((pass + 1)); }
bad() { echo "FAIL: bash 3.2: $1"; failn=$((failn + 1)); sed 's/^/    /' /tmp/out; }

mkdir -p /tmp/files /tmp/bin
cat > /tmp/files/hops-linux-amd64 <<'HOPS'
#!/bin/sh
# hops install [options]
if [ "$1" = --version ]; then echo 3.2.0; exit 0; fi
for a in "$@"; do echo "argument: $a"; done
echo "input: $(wc -c | tr -d ' ') bytes"
exit 7
HOPS
(cd /tmp/files && sha256sum hops-linux-amd64 > SHA256SUMS)
cat > /tmp/bin/curl <<'CURL'
#!/bin/sh
while [ $# -gt 1 ]; do if [ "$1" = -o ]; then to=$2; fi; shift; done
if cp "/tmp/files/${1##*/}" "$to" 2>/dev/null; then printf 200; else printf 404; exit 22; fi
CURL
# shellcheck disable=SC2016
printf '#!/bin/sh\nif [ "$1" = -s ]; then echo Linux; else echo x86_64; fi\n' > /tmp/bin/uname
printf '#!/bin/sh\necho 64\n' > /tmp/bin/getconf
chmod 755 /tmp/bin/*
PATH=/tmp/bin:$PATH

if bash -n /packaging/install.sh 2> /tmp/out; then ok "the script can be read"; else bad "the script can be read"; fi
as=()
try() { # try <exit code> <what this is> <text> <option>...
  local want=$1 what=$2 text=$3 rc=0; shift 3
  bash ${as[@]+"${as[@]}"} -s -- "$@" < /packaging/install.sh > /tmp/out 2>&1 || rc=$?
  if [[ $rc == "$want" ]] && tr -s '\n ' '  ' < /tmp/out | grep -qF -- "$text"; then ok "$what"; else bad "$what: exit code $rc, wanted $want, with: $text"; fi
}
try 7 "without options" "argument: install input: 0 bytes"
try 7 "options go on" "argument: --from argument: /srv/a b input: 0 bytes" --version 3.2.0 --yes --from "/srv/a b"
try 1 "an older version" "not HOPS 3.1.0" --version 3.1.0
try 1 "another version than was asked for" "is version 3.2.0, not 3.2.0-rc1" --version 3.2.0-rc1
try 2 "mistyped" 'There is no option "--data".' --data /x
try 0 "--help" "Usage:" --help

# as a Mac, whose bash this is
mkdir -p "/Library/Application Support"
cp /tmp/files/hops-linux-amd64 /tmp/files/hops-darwin-arm64
(cd /tmp/files && sha256sum hops-* > SHA256SUMS)
cp /tmp/bin/uname /tmp/uname
# shellcheck disable=SC2016
printf '#!/bin/sh\nif [ "$1" = -s ]; then echo Darwin; else echo arm64; fi\n' > /tmp/bin/uname
try 7 "a Mac" "argument: install argument: --from argument: /Users/sam/my data input: 0 bytes" --from "/Users/sam/my data"
as=(--posix) # bash is what sh is on a Mac
try 7 "a Mac, typed with sh" "argument: install input: 0 bytes"
as=()
printf '#!/bin/sh\necho 501\n' > /tmp/bin/id
chmod 755 /tmp/bin/id
printf '#!/bin/sh\n' > /tmp/bin/sudo
chmod 755 /tmp/bin/sudo
try 1 "a Mac, not root" "install.sh | sudo bash -s -- --from '/Users/sam/my data'" --from "/Users/sam/my data"
rm /tmp/bin/id /tmp/bin/sudo
cp /tmp/uname /tmp/bin/uname

echo changed >> /tmp/files/hops-linux-amd64
try 1 "damaged" "arrived damaged"
rm /tmp/files/SHA256SUMS
try 1 "no such version" "GitHub has no HOPS 3.2.0." --version 3.2.0
echo "in the container: $pass passed, $failn failed"
(( failn == 0 ))
