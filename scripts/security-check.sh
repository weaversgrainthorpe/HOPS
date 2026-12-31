#!/usr/bin/env bash
# HOPS security check: vulnerability, static, dependency and secrets scans, of HOPS and of the HOPS helper.
# Local and offline where possible. Only two steps use the network, each for its advisory list alone:
# govulncheck reads Go's vulnerability list (vuln.go.dev), and npm audit sends the dependency list to the npm
# registry (both approved by the owner). Go modules come only from the local module cache (GOPROXY=off).
# Usage: scripts/security-check.sh [--quick] [--no-npm-audit] [--out DIR]
#   --quick         skips the history secret scan (reported NOT RUN)
#   --no-npm-audit  doesn't send the dependency list to the npm registry (reported NOT RUN)
# Every step ends PASS, FAIL, INFO (a report only) or NOT RUN with its reason, never a silent pass. A missing tool
# is a FAIL with install instructions. A step that couldn't run (a list it couldn't reach) is NOT RUN and fails
# the script; only a NOT RUN asked for by an option leaves the exit code 0.
# gosec findings that were reviewed and accepted are in scripts/security/gosec-baseline.txt, each with its
# reason; gitleaks's are in .gitleaks.toml.
# NEVER scans or prints local private folders (never committed: tests/prerelease/hopsexport/), node_modules or
# data dirs, and prints paths from the repo only.
set -u
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT" || exit 2
source "$ROOT/scripts/lib/node.sh" || exit 2
export PATH="$PATH:$HOME/go/bin:$(go env GOPATH 2>/dev/null)/bin"
# The Go toolchain backend/go.mod names, and modules only from the local cache.
GO_WANT="$(sed -n 's/^toolchain //p' backend/go.mod | head -1)"
[ -n "$GO_WANT" ] || GO_WANT="go$(sed -n 's/^go //p' backend/go.mod | head -1)"
export GOTOOLCHAIN="$GO_WANT" GOPROXY=off
QUICK=0; NO_NPM=0; OUT_ARG=""
while [ $# -gt 0 ]; do
  case "$1" in
    --quick) QUICK=1 ;;
    --no-npm-audit) NO_NPM=1 ;;
    --out) [ $# -ge 2 ] || { echo "--out needs a folder" >&2; exit 2; }; OUT_ARG="$2"; shift ;;
    *) echo "unknown option: $1 (use --quick, --no-npm-audit, --out DIR)" >&2; exit 2 ;;
  esac
  shift
done
# Scan output goes to a fresh temp dir OUTSIDE the repo (or --out DIR, wiped first). --out is refused for
# /, your home folder, the repo or any folder holding it, and a folder with files in it that this script
# didn't make (it leaves a .hops-security-check mark), so a slip can never wipe something else.
if [ -n "$OUT_ARG" ]; then
  OUT="$(realpath -m -- "$OUT_ARG")" || { echo "--out: can't read that path" >&2; exit 2; }
  refuse() { echo "✗ --out $OUT_ARG refused: $1. Name an empty folder, or one an earlier run made." >&2; exit 2; }
  case "$OUT" in /|"$HOME"|"$ROOT") refuse "it is /, your home folder or the repo" ;; esac
  case "$ROOT/" in "$OUT"/*) refuse "it holds the repo" ;; esac
  case "$HOME/" in "$OUT"/*) refuse "it holds your home folder" ;; esac
  if [ -e "$OUT" ]; then
    [ -d "$OUT" ] || refuse "it isn't a folder"
    if [ -n "$(ls -A "$OUT")" ] && [ ! -f "$OUT/.hops-security-check" ]; then refuse "it has files this script didn't make"; fi
  fi
  rm -rf "$OUT"; mkdir -p "$OUT"; : > "$OUT/.hops-security-check"
else OUT="$(mktemp -d "${TMPDIR:-/var/tmp}/hops-security-check.XXXXXX")" || { echo "cannot create output dir" >&2; exit 2; }; fi  # config-guard: allow TMPDIR is the system's own temp folder, not a setting.
NAMES=(); RESULTS=(); COUNTS=(); NOTES=(); ASKED=()
# record NAME RESULT COUNT NOTE [asked]: "asked" marks a NOT RUN an option asked for.
record() { NAMES+=("$1"); RESULTS+=("$2"); COUNTS+=("$3"); NOTES+=("${4:-}"); ASKED+=("${5:-}"); }
need() { # tool, install hint, check name
  command -v "$1" >/dev/null 2>&1 && return 0
  echo "!! $1 is NOT INSTALLED -> check '$3' FAILED (not skipped). Install: $2" >&2
  record "$3" FAIL "n/a" "$1 not installed"; return 1
}

# Paths that must never be scanned (grep -E on paths, and git pathspec excludes).
# (data/ only where HOPS's own data folders are, as in .gitignore: discovery's data/ ships.)
EXCL_RE='(^|/)(node_modules|\.git|hopsexport|dist|build|\.svelte-kit)/|^(\./)?(backend/)?data/'
PATHSPEC=(':(exclude)tests/prerelease/hopsexport' ':(exclude)**/node_modules' ':(exclude)*package-lock.json')

# HOPS is 2 Go modules: HOPS itself (backend/) and the HOPS helper (helper/). Each Go step checks both, with a line
# for each in the summary.
GO_MODULES=(backend helper)
# The systems both are made for (.github/workflows/release.yml, helper/scripts/build-release.sh).
GO_SYSTEMS=(linux windows darwin)

for m in "${GO_MODULES[@]}"; do
  echo "== go vet ($m)"
  if (cd "$m" && go vet ./... ) >"$OUT/vet-$m.txt" 2>&1; then record "go vet ($m)" PASS 0
  else n=$(grep -c . "$OUT/vet-$m.txt"); cat "$OUT/vet-$m.txt"; record "go vet ($m)" FAIL "$n"; fi
done

echo "== govulncheck"
if need govulncheck "go install golang.org/x/vuln/cmd/govulncheck@latest" govulncheck; then
  for m in "${GO_MODULES[@]}"; do
    echo "== govulncheck ($m)"
    (cd "$m" && govulncheck ./...) >"$OUT/govulncheck-$m.txt" 2>&1; rc=$?
    cat "$OUT/govulncheck-$m.txt"
    n=$(grep -c '^Vulnerability #' "$OUT/govulncheck-$m.txt")
    if [ $rc -eq 0 ] && grep -q 'No vulnerabilities found' "$OUT/govulncheck-$m.txt"; then record "govulncheck ($m)" PASS 0
    elif [ $rc -eq 0 ]; then record "govulncheck ($m)" FAIL "?" "ended well but didn't say it found none"
    elif [ "$n" -gt 0 ]; then record "govulncheck ($m)" FAIL "$n" "vulnerabilities the code in $m/ reaches"
    elif grep -qiE 'vuln\.go\.dev|dial tcp|no such host|connection refused|i/o timeout|TLS handshake' "$OUT/govulncheck-$m.txt"; then
      record "govulncheck ($m)" "NOT RUN" "?" "couldn't reach Go's vulnerability list (vuln.go.dev)"
    else record "govulncheck ($m)" FAIL "?" "couldn't run (rc=$rc), see above"; fi
  done
fi

echo "== gosec"
if need gosec "go install github.com/securego/gosec/v2/cmd/gosec@latest" gosec; then
  # Reviewed findings are in scripts/security/gosec-baseline.txt (rule, file, where, code, count, reason), or
  # excused at the line with `// #nosec Gxxx -- reason`. A finding in neither is NEW and fails this check; a
  # baseline entry no longer found is listed as stale (remove it). gosec's own output holds full paths, so it
  # stays in the output folder; the comparison prints paths from the repo.
  # gosec reads the files of one system's build at a time, so each module is read for every system HOPS and the
  # helper are made for. The baseline is one list for them all, so the reports are compared with it together: a
  # build that couldn't be read fails, and nothing is compared.
  reports=(); gosec_ran=1; declare -A unread=()
  for m in "${GO_MODULES[@]}"; do
    for goos in "${GO_SYSTEMS[@]}"; do
      f="$OUT/gosec-$m-$goos"
      (cd "$m" && GOOS=$goos CGO_ENABLED=0 gosec -quiet -fmt=json -out="$f.json" ./... ) >"$f.log" 2>&1; rc=$?
      if [ $rc -gt 1 ] || [ ! -s "$f.json" ]; then
        sed "s|$ROOT/||g" "$f.log"; unread[$m]+="${unread[$m]:+, }$goos (rc=$rc)"; gosec_ran=0
      else reports+=("$f.json"); fi
    done
  done
  if [ $gosec_ran -eq 0 ]; then
    for m in "${GO_MODULES[@]}"; do
      if [ -n "${unread[$m]:-}" ]; then record "gosec ($m)" FAIL "?" "couldn't read the build for: ${unread[$m]}, see above"
      else record "gosec ($m)" "NOT RUN" "?" "its findings weren't compared: the other part couldn't run"; fi
    done
  fi
  if [ $gosec_ran -eq 1 ]; then
    python3 scripts/security/gosec_baseline.py "${reports[@]}" scripts/security/gosec-baseline.txt "$ROOT" >"$OUT/gosec-baseline.txt" 2>&1; brc=$?
    cat "$OUT/gosec-baseline.txt"
    nst=$(grep -c '^stale' "$OUT/gosec-baseline.txt")
    for m in "${GO_MODULES[@]}"; do
      nnew=$(grep -cE "^NEW \(fails\): G[0-9]+ $m/" "$OUT/gosec-baseline.txt")
      # The builds gosec could only read in part: their reports' names end those lines.
      part="$(sed -nE "s/^  .* \(gosec-$m-([a-z]+)\.json\)\$/\1/p" "$OUT/gosec-baseline.txt" | sort -u | paste -sd, - | sed 's/,/, /g')"
      if [ -n "$part" ]; then record "gosec ($m)" FAIL "?" "couldn't read all of the build for: $part, see above"
      elif [ $brc -gt 1 ]; then record "gosec ($m)" FAIL "?" "couldn't check every finding, see above"
      elif [ "$nnew" -gt 0 ]; then record "gosec ($m)" FAIL "$nnew" "new findings, not in the baseline"
      else record "gosec ($m)" PASS 0 "every finding reviewed (baseline)$([ "$nst" -gt 0 ] && echo "; $nst stale baseline entries to remove")"; fi
    done
    # A new finding counted under neither module would otherwise leave 2 passes.
    if [ $brc -eq 1 ] && ! grep -qE "^NEW \(fails\): G[0-9]+ (backend|helper)/" "$OUT/gosec-baseline.txt"; then
      record gosec FAIL "?" "new findings outside backend/ and helper/, see above"
    fi
  fi
fi

echo "== npm audit"
if [ $NO_NPM -eq 1 ]; then
  echo "npm audit NOT RUN: --no-npm-audit was given, so the dependency list was not sent to the npm registry."
  record "npm audit" "NOT RUN" "-" "--no-npm-audit given: list not sent to the registry" asked
elif need npm "install Node.js/npm from your package manager" npm-audit; then
  for d in frontend tests/prerelease; do
    if [ ! -f "$d/package-lock.json" ]; then record "npm audit prod ($d)" FAIL "?" "no package-lock.json"; continue; fi
    (cd "$d" && npm audit --omit=dev --audit-level=high) >"$OUT/npm-prod-$(basename "$d").txt" 2>&1; rc=$?
    cat "$OUT/npm-prod-$(basename "$d").txt"
    (cd "$d" && npm audit) >"$OUT/npm-full-$(basename "$d").txt" 2>&1; rcf=$?
    cat "$OUT/npm-full-$(basename "$d").txt"
    nf=$(grep -Eo '[0-9]+ (low|moderate|high|critical)' "$OUT/npm-full-$(basename "$d").txt" | awk '{s+=$1} END{print s+0}')
    np=$(grep -Eo '[0-9]+ (high|critical)' "$OUT/npm-prod-$(basename "$d").txt" | awk '{s+=$1} END{print s+0}')
    if [ $rc -eq 0 ]; then record "npm audit prod>=high ($d)" PASS 0
    elif grep -qiE 'ENOTFOUND|EAI_AGAIN|ECONNREFUSED|ETIMEDOUT|network' "$OUT/npm-prod-$(basename "$d").txt"; then record "npm audit prod>=high ($d)" "NOT RUN" "?" "couldn't reach the npm registry"
    else record "npm audit prod>=high ($d)" FAIL "$np"; fi
    # The full report is informational (dev deps): fails only if it could not run.
    if [ $rcf -eq 0 ]; then record "npm audit full ($d)" PASS 0
    elif [ "$nf" -gt 0 ]; then record "npm audit full ($d)" INFO "$nf" "report only (dev dependencies)"
    elif grep -qiE 'ENOTFOUND|EAI_AGAIN|ECONNREFUSED|ETIMEDOUT|network' "$OUT/npm-full-$(basename "$d").txt"; then record "npm audit full ($d)" "NOT RUN" "?" "couldn't reach the npm registry"
    else record "npm audit full ($d)" FAIL "?" "could not run"; fi
  done
fi

# Secrets. gitleaks if present; else a grep fallback. Findings print the RULE,
# file and commit only, never the matched text (so a hit never re-leaks).
RULES='AKIA[0-9A-Z]{16}|-----BEGIN ([A-Z]+ )?PRIVATE KEY-----|gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{50,}|xox[baprs]-[A-Za-z0-9-]{10,}|sk-[A-Za-z0-9]{32,}|AIza[0-9A-Za-z_-]{35}|eyJ[A-Za-z0-9_-]{15,}[.]eyJ[A-Za-z0-9_-]{15,}[.][A-Za-z0-9_-]{10,}|(api[_-]?key|secret|token|passw(or)?d|bearer)["'"'"' ]*[:=]["'"'"' ]*[A-Za-z0-9/+_=.-]{20,}["'"'"']'
echo "== secrets"
if command -v gitleaks >/dev/null 2>&1; then
  gitleaks dir . -c .gitleaks.toml --no-banner --redact -v >"$OUT/gl-tree.txt" 2>&1; rc1=$?
  [ $QUICK -eq 0 ] && { gitleaks git . -c .gitleaks.toml --no-banner --redact -v --log-opts="--all -- . :(exclude)tests/prerelease/hopsexport" >"$OUT/gl-hist.txt" 2>&1; rc2=$?; } || rc2=0
  # Exclusions and reasoned allowlists live in .gitleaks.toml. Exit 1 = leaks; any other non-zero = tool error.
  # Findings print redacted (rule, file, commit; never the secret).
  grep -vE '^\s*$' "$OUT/gl-tree.txt" | sed "s|$ROOT/||g"; [ $QUICK -eq 0 ] && grep -vE '^\s*$' "$OUT/gl-hist.txt" | sed "s|$ROOT/||g"
  n1=$(grep -c '^Finding:' "$OUT/gl-tree.txt"); n2=$(grep -c '^Finding:' "$OUT/gl-hist.txt" 2>/dev/null); n2=${n2:-0}
  [ "$n1" -eq 0 ] && [ $rc1 -ne 0 ] && n1="?"; [ "$n2" -eq 0 ] && [ $rc2 -ne 0 ] && n2="?"
  if [ $rc1 -eq 0 ]; then record "secrets: tree (gitleaks)" PASS 0
  elif [ $rc1 -eq 1 ]; then record "secrets: tree (gitleaks)" FAIL "$n1" "possible secrets"
  else record "secrets: tree (gitleaks)" FAIL "?" "couldn't run (rc=$rc1)"; fi
  if [ $QUICK -eq 1 ]; then record "secrets: history (gitleaks)" "NOT RUN" "-" "--quick given" asked
  elif [ $rc2 -eq 0 ]; then record "secrets: history (gitleaks)" PASS 0
  elif [ $rc2 -eq 1 ]; then record "secrets: history (gitleaks)" FAIL "$n2" "possible secrets"
  else record "secrets: history (gitleaks)" FAIL "?" "couldn't run (rc=$rc2)"; fi
else
  echo "(gitleaks not installed; using grep fallback. Better: go install github.com/zricethezav/gitleaks/v8@latest, or your package manager)" >&2
  : >"$OUT/secrets-tree.txt"
  while IFS= read -r f; do
    echo "$f" | grep -Eq "$EXCL_RE" && continue
    grep -Iq . "$f" 2>/dev/null || continue
    grep -EIn -- "$RULES" "$f" >/dev/null 2>&1 && grep -EIc -- "$RULES" "$f" | sed "s|^|$f: matching lines: |" >>"$OUT/secrets-tree.txt"
  done < <(git ls-files -co --exclude-standard -- "${PATHSPEC[@]}")
  cat "$OUT/secrets-tree.txt"
  n=$(grep -c . "$OUT/secrets-tree.txt")
  [ "$n" -eq 0 ] && record "secrets: tree (grep)" PASS 0 || record "secrets: tree (grep)" FAIL "$n" "files with hits"
  if [ $QUICK -eq 1 ]; then record "secrets: history (grep)" "NOT RUN" "-" "--quick given" asked
  else
    # Added lines across all history; print commit + file + count only.
    git log --all -p --no-color --format='@@C %h' -- . "${PATHSPEC[@]}" 2>"$OUT/hist.err" | awk -v re="$RULES" '
      /^@@C /{c=$2; next}
      /^\+\+\+ /{f=substr($0,7); next}
      /^\+[^+]/{ if ($0 ~ re) k[c" "f]++ }
      END{for (x in k) print x": "k[x]" matching added lines"}' >"$OUT/secrets-hist.txt"
    if [ -s "$OUT/hist.err" ]; then cat "$OUT/hist.err"; record "secrets: history (grep)" FAIL "?" "git log failed"
    else cat "$OUT/secrets-hist.txt"; n=$(grep -c . "$OUT/secrets-hist.txt")
      [ "$n" -eq 0 ] && record "secrets: history (grep)" PASS 0 || record "secrets: history (grep)" FAIL "$n" "commit/file pairs"; fi
  fi
fi

echo; echo "== SUMMARY (details: ${OUT/#$HOME/\~})"
printf '%-38s %-7s %-6s %s\n' CHECK RESULT COUNT NOTE
bad=0; asked=0
for i in "${!NAMES[@]}"; do
  printf '%-38s %-7s %-6s %s\n' "${NAMES[$i]}" "${RESULTS[$i]}" "${COUNTS[$i]}" "${NOTES[$i]}"
  case "${RESULTS[$i]}" in
    FAIL) bad=1 ;;
    "NOT RUN") if [ -n "${ASKED[$i]}" ]; then asked=1; else bad=1; fi ;;
    PASS|INFO) ;;
    *) bad=1 ;;
  esac
done
if [ $bad -eq 1 ]; then echo "RESULT: FAILED (a check failed or couldn't run)"
elif [ $asked -eq 1 ]; then echo "RESULT: passed, but NOT a full check: the NOT RUN steps above were left out as asked"
else echo "RESULT: PASSED (every check ran)"; fi
exit $bad
