#!/usr/bin/env bash
# Sets up this clone's git hooks (scripts/hooks): every guard before each commit, the commit-message
# check (attribution, and waivers only with the owner's approval), and the pre-push gate (every guard
# again, the pushed commits, and no open waiver on main or a tag). Run once per clone:
#
#   scripts/install-hooks.sh
#
# 4 checks need files that are never in the public repo: the family's shared guard runner (next to
# this repo, ../family-guards/run.py), the maintainers' list of private names, the maintainers' own
# rulebook (2 files at the top of this repo) and 2 folders of other projects' files that tests read.
# Without them the hooks can't check everything, and a hook that can't check stops the commit
# (exit 2): it is never a pass. So a clone without them isn't set up: the hooks are for the
# maintainers' clones, and such a clone is checked with ./scripts/check-tenets.sh --public.
set -uo pipefail
REPO_DIR="$(git rev-parse --show-toplevel 2>/dev/null)" || { echo "✗ run this inside the HOPS clone" >&2; exit 2; }
cd "$REPO_DIR" || exit 2
[ $# -eq 0 ] || { echo "✗ unknown option: $1 (it takes none)" >&2; exit 2; }

missing=()
command -v python3 >/dev/null 2>&1 || { echo "✗ python3 is needed by the guards: install it first." >&2; exit 2; }
fg="$(git config --get hops.familyGuards 2>/dev/null || true)"
[ -n "$fg" ] || fg="$REPO_DIR/../family-guards/run.py"
[ -f "$fg" ] || missing+=("the family's shared guard runner ($fg)")
[ -f "$REPO_DIR/.superpowers/private-patterns.txt" ] || missing+=("the maintainers' private-name list")
for f in TENETS.md RULES-FOR-AGENTS.md; do
  [ -f "$REPO_DIR/$f" ] || missing+=("the maintainers' rulebook ($f)")
done
for d in backend/internal/discovery/testdata/real backend/internal/icodecode/testdata/fav; do
  [ -n "$(ls -A "$REPO_DIR/$d" 2>/dev/null)" ] || missing+=("the folder of other projects' files that tests read ($d)")
done

if [ ${#missing[@]} -gt 0 ]; then
  echo "✗ Not set up: this clone has no:" >&2
  printf '    - %s\n' "${missing[@]}" >&2
  echo "  These hooks are for the maintainers' clones. A maintainer: put them back, then run this again." >&2
  echo "  Anyone else: check a change with ./scripts/check-tenets.sh --public --build (CONTRIBUTING.md says more)." >&2
  exit 2
fi

chmod +x scripts/hooks/pre-commit scripts/hooks/commit-msg scripts/hooks/pre-push scripts/check-tenets.sh scripts/run-guards.sh
git config core.hooksPath scripts/hooks || exit 2
git config --unset hops.guards.public 2>/dev/null || true
echo "✓ hooks set up: every guard runs before each commit and again before each push; the commit message is"
echo "  checked; a push checks the commits it sends, and refuses main or a tag while a waiver is open."
