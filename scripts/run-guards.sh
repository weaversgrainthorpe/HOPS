#!/usr/bin/env bash
# Every guard, the way the git hooks run them: HOPS's own (scripts/check-tenets.sh, the tenets and the
# Rulings) and the family's shared checks (its `family-guards` guard), rebuilding the UI first if its build
# is missing or older than the source, so the built-UI guard always reads the current code.
#
#   ./scripts/run-guards.sh             # what the pre-commit hook runs (it adds --staged)
#
# Every guard runs: a guard whose local files are missing can't check, and that is exit 2, never a pass
# (only CI runs with --public). Exit 0 pass, 1 breach, 2 couldn't check.
set -uo pipefail
REPO_DIR="$(cd "$(dirname "$0")/.." && pwd)"
exec "$REPO_DIR/scripts/check-tenets.sh" --build "$@"
