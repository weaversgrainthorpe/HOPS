#!/usr/bin/env bash
# Every guard, the way the git hooks run them: HOPS's own (scripts/check-tenets.sh, the tenets and the
# Rulings) and the family's shared checks (its `family-guards` guard), rebuilding the UI first if its build
# is missing or older than the source, so the built-UI guard always reads the current code.
#
#   ./scripts/run-guards.sh             # what the pre-commit hook runs (it adds --staged)
#
# Every guard runs: a guard whose local files are missing can't check, and that is exit 2, never a pass
# (only CI runs with --public). Exit 0 pass, 1 breach, 2 couldn't check.
#
# Then the developer scripts' own test (scripts/test/dev-scripts.sh, about 20 seconds; owner, 2026-12-29). With
# --staged (the pre-commit hook) it runs only when the staged change touches what it tests; without --staged (the
# pre-push hook, or by hand) it always runs. When it doesn't run, that is said: NOT RUN is never shown as a pass.
set -uo pipefail
REPO_DIR="$(cd "$(dirname "$0")/.." && pwd)"
"$REPO_DIR/scripts/check-tenets.sh" --build "$@"
rc=$?

# What the test reads: the scripts, and the placeholder that build.sh writes back (compared with git's copy).
SCRIPTS_TESTED='^(scripts/|tests/prerelease/start-test-server\.sh$|tests/prerelease/playwright\.config\.ts$|backend/internal/web/build/\.gitkeep$)'
run_scripts_test=1
for arg in "$@"; do
  if [[ "$arg" == --staged ]]; then
    if ! staged="$(git -C "$REPO_DIR" diff --cached --name-only)"; then
      echo "✗ COULDN'T CHECK: the staged files couldn't be listed, so there is no telling whether the developer scripts changed."
      exit 2
    fi
    grep -qE "$SCRIPTS_TESTED" <<<"$staged" || run_scripts_test=0
  fi
done
echo
echo "▸ developer scripts (scripts/test/dev-scripts.sh): build.sh, dev.sh, test-prerelease.sh and the test server's script"
if [[ $run_scripts_test == 0 ]]; then
  echo "    ! NOT RUN: the staged change touches none of the files it tests. This is not a pass; the pre-push hook runs it."
else
  out="$(bash "$REPO_DIR/scripts/test/dev-scripts.sh" 2>&1)"
  t=$?
  if [[ $t == 0 ]]; then
    echo "    ✓ PASS — $(tail -n 1 <<<"$out")"
  else
    grep -E '^FAIL' <<<"$out" | sed 's/^/        /'
    echo "    ✗ FAIL — $(tail -n 1 <<<"$out") (run: bash scripts/test/dev-scripts.sh)"
    [[ $rc == 0 ]] && rc=1
  fi
fi
exit $rc
