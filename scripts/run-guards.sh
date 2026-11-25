#!/usr/bin/env bash
# Every guard, the way the git hooks run them: HOPS's own (scripts/check-tenets.sh, the tenets and the
# Rulings) and the family's shared checks (its `family-guards` guard), rebuilding the UI first if its build
# is missing or older than the source, so the built-UI guard always reads the current code.
#
#   ./scripts/run-guards.sh             # what the pre-commit hook runs (it adds --staged)
#
# A clone set up with `scripts/install-hooks.sh --public` (no local private files) runs with --public:
# the guards that need those files print NOT RUN on every run. Exit 0 pass, 1 breach, 2 couldn't check.
set -uo pipefail
REPO_DIR="$(cd "$(dirname "$0")/.." && pwd)"
args=(--build)
if [ "$(git -C "$REPO_DIR" config --get hops.guards.public 2>/dev/null)" = "true" ]; then
  args+=(--public)
fi
exec "$REPO_DIR/scripts/check-tenets.sh" "${args[@]}" "$@"
