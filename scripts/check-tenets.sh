#!/usr/bin/env bash
# HOPS's own guards: the mechanical checks behind TENETS.md (tenets and Rulings) and
# RULES-FOR-AGENTS.md, the maintainers' rulebook, which is kept out of the repository. The guards,
# their canaries and the contract they keep are in scripts/lib/tenet_guards.py; the known breaches a
# later task owns are in scripts/guard-waivers.txt.
#
#   ./scripts/check-tenets.sh            # every guard (exit 0 pass, 1 breach, 2 couldn't check)
#   ./scripts/check-tenets.sh --list     # what each guard checks
#   ./scripts/check-tenets.sh --build    # rebuild the UI first if its build is missing or stale
#   ./scripts/check-tenets.sh --public   # a clone without the local private files (said loudly)
#
# scripts/run-guards.sh runs these and the family's shared checks together; the git hooks call it
# (CONTRIBUTING.md › Git hooks).
set -uo pipefail
REPO_DIR="$(cd "$(dirname "$0")/.." && pwd)"
if ! command -v python3 >/dev/null 2>&1; then
  echo "✗ COULDN'T CHECK: python3 is not installed, so no tenet guard ran (exit 2, never a pass)." >&2
  exit 2
fi
exec python3 "$REPO_DIR/scripts/lib/tenet_guards.py" "$@"
