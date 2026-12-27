# shellcheck shell=bash
# What the made-up HOPS program of the tests does: it writes down how it was called, in /tmp/t/called, and then does
# what /tmp/t/hops-does says. server.py gives it as the download; VERSION is its version.
if [[ ${1:-} == --version ]]; then echo "$VERSION"; exit 0; fi
T=/tmp/t
does=$(cat "$T/hops-does" 2>/dev/null) || does=""
here=$(dirname "$0")
{
  for a in "$@"; do echo "argument: $a"; done
  echo "in: $PWD"
  echo "folder: $here"
  echo "rights: $(stat -c '%a %u' "$here")"
  echo "user: $(id -u)"
  echo "input: $(timeout 5 cat | wc -c) bytes"
} > "$T/called"
echo "This is HOPS $VERSION."
case $does in
  'exit '*) exit "${does#exit }" ;;
  ask)
    printf 'Go ahead? [y/N] ' > /dev/tty
    read -r answer < /dev/tty || answer=none
    echo "answer: $answer" >> "$T/called" ;;
  follow)   # Ctrl+C is passed on to the work, which takes a while to put things back
    trap 'echo "Ctrl+C" >> "$T/called"' INT
    echo "Working ..."
    n=0
    while ! grep -q Ctrl+C "$T/called" && (( n++ < 100 )); do sleep 0.1; done
    sleep 1
    [[ -x $0 ]] && echo "still there after Ctrl+C" >> "$T/called"
    echo "Everything was put back."
    exit 1 ;;
  window)   # the work is outside the window, and the window's program ends when that is closed
    setsid bash -c "sleep 2; echo 'the work was done' >> $T/called" < /dev/null > /dev/null 2>&1 &
    trap 'echo "the window is gone" >> "$T/called"; exit 1' HUP
    echo "Working ..."
    n=0
    while (( n++ < 100 )); do sleep 0.1; done ;;
esac
exit 0
