#!/usr/bin/env bash
# Sets up this clone's git hooks (scripts/hooks): every guard before each commit, the commit-message
# check, and the pre-push gate. Run once per clone, from anywhere inside it:
#
#   scripts/install-hooks.sh            # a maintainer's clone: every guard runs
#   scripts/install-hooks.sh --public   # a clone without the maintainers' local files (see below)
#
# Two guards need files that are never in the public repo: the family's shared guard runner (next to
# this repo, ../family-guards/run.py) and the maintainers' list of private names
# (.superpowers/private-patterns.txt). Without them, install with --public: those two guards then print
# NOT RUN on every commit, which is said, never a pass. Exit 2 if the setup can't be done.
set -uo pipefail
REPO_DIR="$(git rev-parse --show-toplevel 2>/dev/null)" || { echo "✗ run this inside the HOPS clone" >&2; exit 2; }
cd "$REPO_DIR" || exit 2

public=0
case "${1:-}" in
  "") ;;
  --public) public=1 ;;
  *) echo "✗ unknown option: $1 (use --public, or nothing)" >&2; exit 2 ;;
esac

missing=()
command -v python3 >/dev/null 2>&1 || { echo "✗ python3 is needed by the guards: install it first." >&2; exit 2; }
fg="$(git config --get hops.familyGuards 2>/dev/null || true)"
[ -n "$fg" ] || fg="$REPO_DIR/../family-guards/run.py"
[ -f "$fg" ] || missing+=("the family's shared guard runner ($fg)")
[ -f "$REPO_DIR/.superpowers/private-patterns.txt" ] || missing+=("the private-name list (.superpowers/private-patterns.txt)")

if [ ${#missing[@]} -gt 0 ] && [ $public -eq 0 ]; then
  echo "✗ Not set up: this clone has no:" >&2
  printf '    - %s\n' "${missing[@]}" >&2
  echo "  A maintainer: put them back, then run this again. Anyone else: run 'scripts/install-hooks.sh --public'." >&2
  exit 2
fi

chmod +x scripts/hooks/pre-commit scripts/hooks/commit-msg scripts/hooks/pre-push scripts/check-tenets.sh scripts/run-guards.sh
git config core.hooksPath scripts/hooks || exit 2
if [ $public -eq 1 ]; then
  git config hops.guards.public true
  echo "✓ hooks set up (--public): every guard runs before each commit, except:"
  printf '    - %s: NOT RUN, and said so on every commit\n' "${missing[@]:-none}"
else
  git config --unset hops.guards.public 2>/dev/null || true
  echo "✓ hooks set up: every guard runs before each commit (scripts/run-guards.sh), the commit message is"
  echo "  checked, and a push checks the commits it sends."
fi
