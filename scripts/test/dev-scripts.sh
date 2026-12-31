#!/usr/bin/env bash
# Tests for 8 developer scripts and a git hook: scripts/build.sh, scripts/dev.sh, scripts/test-prerelease.sh,
# tests/prerelease/start-test-server.sh, scripts/install-hooks.sh, scripts/check-versions.sh,
# scripts/deploy-local.sh, scripts/security-check.sh and scripts/hooks/pre-push. From any folder, in about 20 seconds:
#
#   scripts/test/dev-scripts.sh
#
# Each script runs whole, as a copy in a throwaway folder, where go, npm, npx, node, ssh, scp and the security
# scanners are the stand-ins below. So nothing is built or downloaded, no HOPS is started, no other computer is reached, and ports 8080 and 5173
# are never used.
set -uo pipefail

# A git hook hands its own repository to every git that runs under it (GIT_DIR and the like). Nothing below may act
# on that one: a `git init` or `git config` in a throwaway folder would change the real repository. So forget it.
unset $(git rev-parse --local-env-vars 2>/dev/null)

REPO="$(cd "$(dirname "$0")/../.." && pwd)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
BASH_BIN="$(command -v bash)"

pass=0 failn=0
ok()  { echo "PASS: $1"; pass=$((pass + 1)); }
bad() { echo "FAIL: $1"; failn=$((failn + 1)); [[ -f "$OUT" ]] && sed 's/^/      | /' "$OUT"; }
check() { local what=$1; shift; if "$@"; then ok "$what"; else bad "$what"; fi; }
says()     { grep -qF -- "$1" "$OUT"; }
says_not() { ! grep -qF -- "$1" "$OUT"; }
did()      { grep -qF -- "$1" "$TREE/did"; }
did_not()  { ! grep -qF -- "$1" "$TREE/did"; }

# new_tree <script>...: a folder with a copy of those scripts and nothing else of HOPS but the shared ones they use.
new_tree() {
  TREE="$(mktemp -d "$WORK/tree.XXXXXX")" OUT="$TREE/out"
  mkdir -p "$TREE"/{bin,home,tmp,scripts/{lib,hooks},frontend/{src,static,scripts},backend/{cmd,internal/web/build},helper,tests/prerelease}
  : > "$TREE/did"
  cp "$REPO"/scripts/lib/{node,ui-build}.sh "$TREE/scripts/lib/"
  local f
  for f in "$@"; do cp "$REPO/$f" "$TREE/$f"; done
  echo '{ "engines": { "node": ">=24" } }' > "$TREE/frontend/package.json"
  touch "$TREE"/frontend/{package-lock.json,vite.config.ts,src/app.html}
  echo 9.9.9 > "$TREE/VERSION"
  stand_in node '[[ $1 != -p ]] || echo 24.0.0'
}

# stand_in <program> <what it does>: a program of that name for the script under test. Each writes what it did to "did".
stand_in() {
  printf '#!%s\nTREE=%q\ndid() { echo "$*" >> "$TREE/did"; }\n%s\n' "$BASH_BIN" "$TREE" "$2" > "$TREE/bin/$1"
  chmod +x "$TREE/bin/$1"
}

# run <seconds> <script>...: runs it from the top of its folder; its exit code is in rc (124: still running then).
run() {
  local limit=$1; shift
  (cd "$TREE" && env HOME="$TREE/home" TMPDIR="$TREE/tmp" PATH="$TREE/bin:$PATH" timeout -k 5 "$limit" "$@") > "$OUT" 2>&1
  rc=$?
}

echo "== build.sh leaves the placeholder that git tracks, and never puts it in the program"
KEEP=backend/internal/web/build/.gitkeep
git -C "$REPO" show "HEAD:$KEEP" > "$WORK/gitkeep" || { echo "FAIL: couldn't read $KEEP from git"; exit 1; }
as_git_has_it() { cmp -s "$WORK/gitkeep" "$TREE/$KEEP"; }
build_tree() {
  new_tree scripts/build.sh
  cp "$WORK/gitkeep" "$TREE/$KEEP"
  cat > "$TREE/scripts/build-helper-bundle.sh" <<SH
#!$BASH_BIN
echo "bundle \$1" >> "$TREE/did"
[[ \$1 == --clean || ! -e "$TREE/bundle-fails" ]]
SH
  chmod +x "$TREE/scripts/build-helper-bundle.sh"
  stand_in npm '[[ "$*" == "run build" ]] || exit 0
[[ ! -e "$TREE/npm-fails" ]] || exit 1
mkdir -p build/_app && touch build/_app/a.js && echo "{\"version\":\"1\"}" > build/_app/version.json
printf "%s\n" "version: \"1\"" "import(\"/_app/a.js\")" > build/index.html'
  stand_in go 'if [[ -e "$TREE/backend/internal/web/build/.gitkeep" ]]; then did "built with the placeholder"; else did "built without the placeholder"; fi
[[ -e "$TREE/backend/internal/web/build/index.html" ]] && did "built with the web pages"
[[ ! -e "$TREE/go-fails" ]]'
}
build_tree; run 20 ./scripts/build.sh
check "a build that works ends with 0" test "$rc" = 0
check "a build that works: the placeholder is back as git has it" as_git_has_it
check "a build that works: the program was built without the placeholder" did "built without the placeholder"
check "a build that works: the program was built with the web pages" did "built with the web pages"
for what in npm bundle go; do
  build_tree; touch "$TREE/$what-fails"; run 20 ./scripts/build.sh
  check "a build that fails ($what) ends with an error" test "$rc" != 0
  check "a build that fails ($what): the placeholder is there as git has it" as_git_has_it
  [[ $what == npm ]] || check "a build that fails ($what): the helper downloads are emptied" did "bundle --clean"
done

for what in "another version" "a missing file" "no version"; do
  build_tree
  case $what in
    "another version") bad='echo "{\"version\":\"2\"}" > build/_app/version.json' why="page: 1; scripts: 2; missing: none" ;;
    "a missing file")  bad='rm build/_app/a.js' why="page: 1; scripts: 1; missing: /_app/a.js" ;;
    "no version")      bad='rm build/_app/version.json' why="page: 1; scripts: none; missing: none" ;;
  esac
  echo "$bad" >> "$TREE/bin/npm"; run 20 ./scripts/build.sh
  check "web pages of 2 builds ($what): the build ends with an error" test "$rc" != 0
  check "web pages of 2 builds ($what): it says what doesn't match" says "$why"
  check "web pages of 2 builds ($what): no program is built" did_not "built with"
done

echo "== dev.sh says that the servers are running only when the web one is"
PORT="$(python3 -c 'import socket; s = socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])')"
BANNER="HOPS Development Servers Running"
ERROR="ERROR: the web page server (frontend) failed to start; its output is above."
dev_tree() { # <what the web page server does>
  new_tree scripts/dev.sh
  # The copy uses a free port, and waits 3 seconds and not 30.
  sed -i "s/5173/$PORT/g; s/^WEB_WAIT=30\$/WEB_WAIT=3/" "$TREE/scripts/dev.sh"
  stand_in go 'printf "#!%s\necho \$\$ > %q\nexec sleep 60\n" "$BASH" "$TREE/backend-pid" > hops; chmod +x hops'
  stand_in npm "$1"
}
backend_stopped() { [[ -s "$TREE/backend-pid" ]] && ! kill -0 "$(< "$TREE/backend-pid")" 2>/dev/null; }

dev_tree 'echo "vite says why"; exit 1'; run 12 ./scripts/dev.sh
check "the web page server exits: it says so" says "$ERROR"
check "the web page server exits: its own output is there" says "vite says why"
check "the web page server exits: no banner" says_not "$BANNER"
check "the web page server exits: dev.sh ends with 1" test "$rc" = 1
check "the web page server exits: the backend is stopped" backend_stopped

dev_tree 'exec sleep 60'; run 12 ./scripts/dev.sh
check "the web page server never answers: it says so" says "$ERROR"
check "the web page server never answers: no banner" says_not "$BANNER"
check "the web page server never answers: dev.sh ends with 1" test "$rc" = 1
check "the web page server never answers: the backend is stopped" backend_stopped

dev_tree "sleep 1; exec python3 -m http.server --bind 127.0.0.1 $PORT"; run 6 ./scripts/dev.sh
check "the web page server answers: the banner is shown" says "$BANNER"
check "the web page server answers: no error" says_not "$ERROR"
check "the web page server answers: dev.sh runs until it is stopped" test "$rc" = 124
check "the web page server answers: the backend is stopped with dev.sh" backend_stopped

dev_tree 'did "npm $*"; exec sleep 60'
exec 4< <(exec python3 -c 'import signal, socket, sys
s = socket.create_server(("127.0.0.1", int(sys.argv[1]))); print("ready", flush=True); signal.pause()' "$PORT")
other=$!
read -r _ <&4 # it has the port now
run 12 ./scripts/dev.sh
check "another program has the port: it says so" says "ERROR: another program is already using port $PORT, so the web page server (frontend) can't start. Stop that program, then run this again."
check "another program has the port: no banner" says_not "$BANNER"
check "another program has the port: the web page server isn't started" did_not "npm run dev"
check "another program has the port: dev.sh ends with 1" test "$rc" = 1
check "another program has the port: the backend is stopped" backend_stopped
check "another program has the port: that program still runs" kill -0 "$other"
kill "$other"; exec 4<&-

dev_tree 'did "npm $*"; exec sleep 60'
stand_in go 'echo "go says why" >&2; exit 1'
printf '#!%s\necho "an older backend ran" >> %q\nexec sleep 60\n' "$BASH_BIN" "$TREE/did" > "$TREE/backend/hops"; chmod +x "$TREE/backend/hops"
run 12 ./scripts/dev.sh
check "the backend fails to build: it says so" says "ERROR: the backend failed to build; the error is above."
check "the backend fails to build: the error is there" says "go says why"
check "the backend fails to build: an older one isn't started" did_not "an older backend ran"
check "the backend fails to build: the web page server isn't started" did_not "npm run dev"
check "the backend fails to build: dev.sh ends with 1" test "$rc" = 1

echo "== start-test-server.sh uses a frontend build only when no source is newer"
server_tree() {
  new_tree tests/prerelease/start-test-server.sh
  echo > "$TREE/tests/prerelease/seed-settings.py"
  stand_in npm 'did "npm $*"; flock -n "$TREE/frontend" true && did "the build ran without the lock"
mkdir -p build; echo new > build/index.html'
  # What go "builds" is a HOPS that stops at once: by then the frontend has been dealt with.
  stand_in go 'while [[ $1 != -o ]]; do shift; done
printf "#!%s\nflock -n %q true && echo HOPS started without the lock >> %q\nexit 1\n" "$BASH" "$TREE/frontend" "$TREE/did" > "$2"; chmod +x "$2"'
  find "$TREE/frontend" -exec touch -d '2 hours ago' {} +
}
built() { mkdir -p "$TREE/frontend/build"; echo old > "$TREE/frontend/build/index.html"; touch -d '1 hour ago' "$TREE/frontend/build/index.html"; }
BUILDS="Building frontend (sources are newer than the build)"
USES="Using the frontend build already there (no source is newer)"

server_tree; built; run 20 ./tests/prerelease/start-test-server.sh
check "nothing is newer: it says it uses the build there" says "$USES"
check "nothing is newer: no build" did_not "npm run build"
for f in src/app.html static/new.png scripts/pack-gzip.mjs package.json package-lock.json vite.config.ts; do
  server_tree; built; mkdir -p "$(dirname "$TREE/frontend/$f")"; touch "$TREE/frontend/$f"; run 20 ./tests/prerelease/start-test-server.sh
  check "$f is newer: it says it builds" says "$BUILDS"
  check "$f is newer: it builds" did "npm run build"
done
check "the build held the lock of the UI builds" did_not "the build ran without the lock"
check "HOPS runs without that lock" did "HOPS started without the lock"
server_tree; run 20 ./tests/prerelease/start-test-server.sh
check "there is no build: it builds" did "npm run build"

echo "== test-prerelease.sh downloads the browser only when it isn't there"
DOWNLOADS="(Chromium for the tests is not on this computer: downloading it)"
THERE="(Chromium for the tests is already on this computer)"
browser_tree() {
  new_tree scripts/test-prerelease.sh
  mkdir -p "$TREE/tests/prerelease/node_modules" "$TREE/browsers"
  printf '#!%s\n' "$BASH_BIN" > "$TREE/scripts/check-versions.sh"; chmod +x "$TREE/scripts/check-versions.sh"
  stand_in go ''; stand_in npm ''
  # As Playwright 1.60 answers: a list of the parts, each with the folder it belongs in.
  stand_in npx 'did "npx $*"
case "$*" in
  "playwright --version") echo "Version 1.60.0" ;;
  "playwright install --dry-run chromium")
    [[ ! -e "$TREE/question-fails" ]] || { echo "playwright broke" >&2; exit 1; }
    [[ ! -e "$TREE/answer-names-nothing" ]] || { echo "Something else"; exit 0; }
    for part in chromium-1223 ffmpeg-1011 chromium_headless_shell-1223; do
      printf "%s\n  Install location:    %s\n  Download url:        https://cdn.example.com/x.zip\n\n" "$part" "$TREE/browsers/$part"
    done ;;
  "playwright install chromium") [[ ! -e "$TREE/download-fails" ]] || { echo "no network" >&2; exit 1; } ;;
esac'
}
installed() { local p; for p in "$@"; do mkdir -p "$TREE/browsers/$p"; touch "$TREE/browsers/$p/INSTALLATION_COMPLETE"; done; }

browser_tree; run 20 ./scripts/test-prerelease.sh
check "no browser: it says it downloads" says "$DOWNLOADS"
check "no browser: it installs Chromium" did "npx playwright install chromium"
check "no browser: then the tests run" did "npx playwright test"

browser_tree; installed chromium-1223 ffmpeg-1011; mkdir "$TREE/browsers/chromium_headless_shell-1223"; run 20 ./scripts/test-prerelease.sh
check "a part of the browser is only half there: it installs Chromium" did "npx playwright install chromium"

browser_tree; installed chromium-1223 ffmpeg-1011 chromium_headless_shell-1223; run 20 ./scripts/test-prerelease.sh
check "the browser is there: it says so" says "$THERE"
check "the browser is there: no download" did_not "npx playwright install chromium"
check "the browser is there: the tests run" did "npx playwright test"

browser_tree; touch "$TREE/download-fails"; run 20 ./scripts/test-prerelease.sh
check "the download fails: the script stops with that error" test "$rc" != 0
check "the download fails: the error is shown" says "no network"
check "the download fails: no test runs" did_not "npx playwright test"

for what in question-fails answer-names-nothing; do
  browser_tree; touch "$TREE/$what"; run 20 ./scripts/test-prerelease.sh
  check "it can't tell ($what): the script stops with an error" test "$rc" != 0
  check "it can't tell ($what): it never says the browser is there" says_not "$THERE"
  check "it can't tell ($what): no test runs" did_not "npx playwright test"
done

echo "== install-hooks.sh sets up only a clone that has all 4 kinds of the maintainers' files, and says which are missing"
RULEBOOK=(TENETS.md RULES-FOR-AGENTS.md)
TEST_DATA=(backend/internal/discovery/testdata/real backend/internal/icodecode/testdata/fav)
hooks_tree() { # a clone of its own, one folder down, so that nothing of this computer's is beside it
  new_tree; TREE="$TREE/clone/hops"; mkdir -p "$TREE"/{home,tmp,bin,scripts/hooks}; OUT="$TREE/out"
  cp "$REPO/scripts/install-hooks.sh" "$TREE/scripts/"
  touch "$TREE"/scripts/{check-tenets.sh,run-guards.sh} "$TREE"/scripts/hooks/{pre-commit,commit-msg,pre-push}
  git -C "$TREE" init -q
  # Stop here, loudly, if git would act on any repository but the throwaway one.
  [[ "$(git -C "$TREE" rev-parse --absolute-git-dir 2>/dev/null)" == "$(cd "$TREE" && pwd -P)/.git" ]] ||
    { echo "FAIL: the throwaway clone is not a repository of its own; nothing was run on it"; exit 1; }
}
hooks_set() { [[ "$(git -C "$TREE" config --local --get core.hooksPath)" == scripts/hooks ]]; }
hooks_not_set() { [[ -z "$(git -C "$TREE" config --local --get core.hooksPath)" ]]; }
all_there() {
  mkdir -p "$TREE/../family-guards" "$TREE/.superpowers" "${TEST_DATA[@]/#/$TREE/}"
  touch "$TREE/../family-guards/run.py" "$TREE/.superpowers/private-patterns.txt" "${RULEBOOK[@]/#/$TREE/}"
  local d; for d in "${TEST_DATA[@]}"; do touch "$TREE/$d/a-file"; done
}

hooks_tree; run 20 ./scripts/install-hooks.sh
check "a plain clone: it ends with 2" test "$rc" = 2
check "a plain clone: the hooks are not set up" hooks_not_set
check "a plain clone: it names the guard runner" says "the family's shared guard runner"
check "a plain clone: it names the private-name list" says "the maintainers' private-name list"
for f in "${RULEBOOK[@]}"; do check "a plain clone: it names the rulebook's $f" says "the maintainers' rulebook ($f)"; done
for d in "${TEST_DATA[@]}"; do check "a plain clone: it names $d" says "the folder of other projects' files that tests read ($d)"; done
check "a plain clone: it says how anyone else checks a change" says "./scripts/check-tenets.sh --public --build"
check "a plain clone: it speaks of no pull request" says_not "pull request"

for gone in "${RULEBOOK[@]}"; do
  hooks_tree; all_there; rm "$TREE/$gone"; run 20 ./scripts/install-hooks.sh
  check "only $gone is missing: it ends with 2" test "$rc" = 2
  check "only $gone is missing: it names it" says "the maintainers' rulebook ($gone)"
  check "only $gone is missing: the hooks are not set up" hooks_not_set
done
for empty in "${TEST_DATA[@]}"; do
  hooks_tree; all_there; rm "$TREE/$empty/a-file"; run 20 ./scripts/install-hooks.sh
  check "only $empty is empty: it ends with 2" test "$rc" = 2
  check "only $empty is empty: it names it" says "that tests read ($empty)"
  check "only $empty is empty: the hooks are not set up" hooks_not_set
done

hooks_tree; all_there; run 20 ./scripts/install-hooks.sh
check "everything is there: it ends with 0" test "$rc" = 0
check "everything is there: it says the hooks are set up" says "hooks set up"
check "everything is there: git uses scripts/hooks" hooks_set

echo "== check-versions.sh fails when any place that states the version disagrees, or no longer states it"
STATES=(VERSION backend/internal/version/version.go frontend/package.json README.md DEPLOY.md DEPLOY-DETAILS.md
        USER_GUIDE.md QUICKSTART.md docs/index.html docs/compare.html)
versions_tree() { # this repository's own files that state the version, and the script
  new_tree scripts/check-versions.sh
  local f; for f in "${STATES[@]}"; do mkdir -p "$TREE/$(dirname "$f")"; cp "$REPO/$f" "$TREE/$f"; done
}
# other <file> <the words just before the version>: that one place says 0.0.1
other() { sed -i -E "0,/($2)[0-9]+\\.[0-9]+\\.[0-9]+/s//\\10.0.1/" "$TREE/$1"; }

versions_tree; run 20 ./scripts/check-versions.sh
check "every place agrees: it ends with 0" test "$rc" = 0
check "every place agrees: it says so" says "Versions aligned"

versions_tree; other docs/index.html '"softwareVersion": *"'; run 20 ./scripts/check-versions.sh
check "the website's own data has another version: it ends with 1" test "$rc" = 1
check "the website's own data has another version: it names the place" says "docs/index.html softwareVersion = 0.0.1"

versions_tree; other docs/compare.html 'class="badge">v'; run 20 ./scripts/check-versions.sh
check "the badge on the page about other dashboards has another version: it ends with 1" test "$rc" = 1
check "the badge on the page about other dashboards has another version: it names the place" says "docs/compare.html = 0.0.1"

versions_tree; other docs/index.html 'class="badge">v'; run 20 ./scripts/check-versions.sh
check "the website's badge has another version: it ends with 1" test "$rc" = 1
check "the website's badge has another version: it names the place" says "docs/index.html = 0.0.1"

versions_tree; sed -i '/"softwareVersion"/d' "$TREE/docs/index.html"; run 20 ./scripts/check-versions.sh
check "the website's own data no longer states a version: it ends with 1" test "$rc" = 1
check "the website's own data no longer states a version: it says MISSING" says "docs/index.html softwareVersion = MISSING"

versions_tree; sed -i -E 's/("version": "9?[0-9.]+)"/\1-rc1"/' "$TREE/frontend/package.json"; run 20 ./scripts/check-versions.sh
check "package.json's version can't be read: it ends with 1" test "$rc" = 1
check "package.json's version can't be read: it says MISSING" says "frontend/package.json = MISSING"

versions_tree; sed -i -E 's/Minor = [0-9]+/Minor = theMinor/; s/withPrerelease\("[^"]*"/withPrerelease(number/' "$TREE/backend/internal/version/version.go"; run 20 ./scripts/check-versions.sh
check "version.go's version can't be read: it ends with 1" test "$rc" = 1
check "version.go's version can't be read: it says MISSING" says "version.go String() = MISSING"
check "one of version.go's 3 numbers can't be read: it says which" grep -qE 'Major\.Minor\.Patch = [0-9]+\.MISSING\.[0-9]+' "$OUT"

echo "== deploy-local.sh updates the dev box only, and only with --dev-only"
deploy_tree() { # <the dev box> <what HOPS there answers, as its status>: a repository of its own, on main, with an older conf
  new_tree scripts/deploy-local.sh
  mkdir -p "$TREE/frontend/src/lib/icons"
  echo 'export {};' > "$TREE/frontend/src/lib/icons/offline-bundle.ts"
  printf '#!%s\n' "$BASH_BIN" | tee "$TREE/scripts/check-versions.sh" > "$TREE/scripts/build-helper-bundle.sh"
  echo "echo \"bundle \$1\" >> \"$TREE/did\"" >> "$TREE/scripts/build-helper-bundle.sh"
  chmod +x "$TREE"/scripts/*.sh
  local git=(git -C "$TREE" -c user.name=t -c user.email=t@example.invalid -c core.hooksPath=/dev/null)
  git init -q -b main "$TREE"
  # Stop here, loudly, if git would act on any repository but the throwaway one.
  [[ "$(git -C "$TREE" rev-parse --absolute-git-dir 2>/dev/null)" == "$(cd "$TREE" && pwd -P)/.git" ]] ||
    { echo "FAIL: the throwaway tree is not a repository of its own; nothing was run on it"; exit 1; }
  "${git[@]}" add scripts frontend VERSION && "${git[@]}" commit -qm "one" && "${git[@]}" tag v9.9.8
  "${git[@]}" commit -q --allow-empty -m "two"
  BUILT="9.9.9-dev.1.$(git -C "$TREE" rev-parse --short=8 HEAD)"
  printf '%s\n' 'PROD_HOST="user@prod.invalid"' 'PROD_DIR="/srv/prod"' "MIRROR_HOST=\"$1\"" 'DEV_DIR="/srv/dev"' \
    'DEV_SERVICE="dev-hops"' > "$TREE/scripts/deploy-local.conf"
  stand_in npm 'did "npm $*"; mkdir -p build; echo page > build/index.html'
  stand_in go 'did "go $*"'
  stand_in scp 'did "scp $*"'
  stand_in ssh "did \"ssh \$*\"; echo '{\"version\":\"$BUILT\",\"status\":\"$2\"}'"
}
did_nothing() { [[ ! -s "$TREE/did" ]]; }

for conf in "an older conf" "no conf"; do
  deploy_tree user@dev.invalid ok; [[ $conf == "an older conf" ]] || rm "$TREE/scripts/deploy-local.conf"
  run 20 ./scripts/deploy-local.sh
  check "without --dev-only ($conf): it doesn't end with 0" test "$rc" = 2
  check "without --dev-only ($conf): it says that nothing was changed" says "Nothing was changed."
  check "without --dev-only ($conf): it says how prod is upgraded" says "Prod is upgraded with the install command"
  check "without --dev-only ($conf): it builds nothing and reaches no computer" did_nothing
done

deploy_tree user@dev.invalid ok; run 20 ./scripts/deploy-local.sh --dev-only
check "--dev-only, with an older conf that has PROD_ lines: it ends with 0" test "$rc" = 0
check "--dev-only: it says which build the dev box runs" says "✓ dev-hops restarted on commit"
check "--dev-only: the program has the party themes in order and the build's label" did " build -tags partycycle -ldflags=-s -w -X github.com/weaversgrainthorpe/HOPS/internal/version.Prerelease=dev.1."
check "--dev-only: the helper downloads have the build's version" did "bundle $BUILT"
check "--dev-only: the program goes to the dev box's folder" did "user@dev.invalid:/srv/dev/hops.new"
check "--dev-only: the dev box's service is restarted" did "sudo systemctl restart dev-hops"
check "--dev-only: prod is never reached" did_not "prod"

deploy_tree user@dev.invalid degraded; run 20 ./scripts/deploy-local.sh --dev-only
check "--dev-only, and the dev box answers degraded: it ends with 1" test "$rc" = 1
check "--dev-only, and the dev box answers degraded: it says so" says "✗ dev-hops update failed: $BUILT (degraded)"

deploy_tree "" ok; run 20 ./scripts/deploy-local.sh --dev-only
check "--dev-only with no dev box named: it ends with 1" test "$rc" = 1
check "--dev-only with no dev box named: it builds nothing and reaches no computer" did_nothing

echo "== security-check.sh looks at HOPS and at the HOPS helper, and fails when any step of either fails"
security_tree() { # go vet, govulncheck and gosec find nothing, unless a file named <program>-<module> says what they do (gosec: for the build in $GOOS)
  new_tree scripts/security-check.sh
  mkdir -p "$TREE/scripts/security"
  cp "$REPO/scripts/security/gosec_baseline.py" "$TREE/scripts/security/"
  printf 'G104\tbackend/a.go\tfile top\tgo()\tx1\ta made-up reviewed finding\n' > "$TREE/scripts/security/gosec-baseline.txt"
  local m; for m in backend helper; do echo "go 1.0.0" > "$TREE/$m/go.mod"; echo 'go()' > "$TREE/$m/a.go"; done
  local as='what="$(basename "$0")-$(basename "$PWD")"; did "$what"; [[ ! -e "$TREE/$what" ]] || { . "$TREE/$what"; }'
  stand_in go "[[ \$1 == vet ]] || exit 0; $as"
  stand_in govulncheck "$as; echo 'No vulnerabilities found.'"
  stand_in gosec 'for a in "$@"; do [[ $a != -out=* ]] || report="${a#-out=}"; done
GOOS="${GOOS:-its own}"; did "gosec-$(basename "$PWD") for $GOOS"
says() { echo "{\"Golang errors\": {$1}, \"Issues\": [$2], \"Stats\": {\"files\": ${3:-1}}}" > "$report"; }
at() { echo "{\"rule_id\": \"G104\", \"file\": \"$PWD/a.go\", \"line\": \"1\", \"column\": \"$1\"}"; }
found() { says "" "$(at 1)"; exit 1; }
[[ $PWD != */backend ]] || { did gosec-backend; [[ ! -e "$TREE/gosec-backend" ]] || . "$TREE/gosec-backend"; found; }
says "" ""; '"$as"
  stand_in gitleaks 'exit 0'
}
security() { run 20 ./scripts/security-check.sh --quick --no-npm-audit; }
in_summary() { grep -qE "^$1 +$2 " "$OUT"; } # <the check, as a pattern> <its result>

security_tree; security
check "security-check.sh: nothing found ends with 0" test "$rc" = 0
for m in backend helper; do
  for what in "go vet" govulncheck gosec; do
    check "security-check.sh: $what looked at $m/" did "${what/ vet/}-$m"
    check "security-check.sh: $what has a line for $m/ in the summary" in_summary "$what \\($m\\)" PASS
  done
  security_tree; echo 'echo "a.go:1: vet says no"; exit 1' > "$TREE/go-$m"; security
  check "security-check.sh: go vet fails in $m/: it ends with 1" test "$rc" = 1
  check "security-check.sh: go vet fails in $m/: the summary says so" in_summary "go vet \\($m\\)" FAIL
  security_tree; echo 'echo "Vulnerability #1: GO-0000-0001"; exit 3' > "$TREE/govulncheck-$m"; security
  check "security-check.sh: a vulnerability in $m/: it ends with 1" test "$rc" = 1
  check "security-check.sh: a vulnerability in $m/: the summary says so" in_summary "govulncheck \\($m\\)" FAIL
  security_tree; echo 'rm -f "$report"; exit 2' > "$TREE/gosec-$m"; security
  check "security-check.sh: gosec can't run in $m/: it ends with 1" test "$rc" = 1
  check "security-check.sh: gosec can't run in $m/: the summary says so" in_summary "gosec \\($m\\)" FAIL
  [[ $m == backend ]] && other=helper || other=backend
  check "security-check.sh: gosec can't run in $m/: the summary says $other/ wasn't compared either" in_summary "gosec \\($other\\)" "NOT RUN"
  security_tree # back to nothing found, for the other module's lines
  security
done
security_tree; echo 'found' > "$TREE/gosec-helper"; security
check "security-check.sh: a new finding in the helper: it ends with 1" test "$rc" = 1
check "security-check.sh: a new finding in the helper: the summary says so" in_summary "gosec \\(helper\\)" FAIL
check "security-check.sh: a new finding in the helper: HOPS's own reviewed one still passes" in_summary "gosec \\(backend\\)" PASS

security_tree; security
for m in backend helper; do for goos in linux windows darwin; do
  check "security-check.sh: gosec read the $goos build of $m/" did "gosec-$m for $goos"
done; done
not_blamed() { grep -E "^gosec \($1\) +(NOT RUN|FAIL) " "$OUT" | grep -qv windows; }
one_line() { [[ $(grep -c "^gosec ($1) " "$OUT") == 1 ]]; }
security_tree; echo '[[ $GOOS != windows ]] || found' > "$TREE/gosec-helper"; security
check "security-check.sh: a finding only in the Windows build: it ends with 1" test "$rc" = 1
check "security-check.sh: a finding only in the Windows build: the summary counts it" in_summary "gosec \\(helper\\)" "FAIL +1"
check "security-check.sh: a finding only in the Windows build: one line for the module" one_line helper
security_tree; echo 'says "" "$(at 1), $(at 9)"; exit 1' > "$TREE/gosec-helper"; security
check "security-check.sh: 2 findings on one line, in all 3 builds, are counted once each" says "gosec: 3 findings: 1 in the baseline, 2 new;"
for m in backend helper; do
  [[ $m == backend ]] && other=helper || other=backend
  # The build can't run; part of its code can't be read; it has no code at all; its report is cut short.
  for how in 'rm -f "$report"; exit 2' 'says "\"$PWD/a.go\": [{\"error\": \"no\"}]" ""; exit 1' 'says "" "" 0; exit 0' 'echo cut-short > "$report"; exit 1'; do
    security_tree; echo "[[ \$GOOS != windows ]] || { $how; }" > "$TREE/gosec-$m"; security
    check "security-check.sh: the Windows build of $m/ can't be read ($how): it ends with 1" test "$rc" = 1
    check "security-check.sh: the Windows build of $m/ can't be read ($how): the summary says which" in_summary "gosec \\($m\\)" "FAIL +[?] +.*windows.*"
    check "security-check.sh: the Windows build of $m/ can't be read ($how): one line for the module" one_line "$m"
    check "security-check.sh: the Windows build of $m/ can't be read ($how): $other/ doesn't pass, and isn't blamed" not_blamed "$other"
  done
done

echo "== the pre-push hook reads every commit and tag it sends, and asks about the approvals in them once"
in_push() { git -C "$TREE" -c user.name=t -c user.email=t@example.invalid -c core.hooksPath=/dev/null "$@"; }
push_tree() { # a repository with the hook, and a bare one beside it as "GitHub"; the guards' own scripts stand in for them all
  new_tree scripts/hooks/pre-push scripts/lib/tenet_guards.py scripts/lib/counts_in_digits.py
  mkdir -p "$TREE/node_modules/.bin" "$TREE/.superpowers"
  printf '%s\n' /bin/ /home/ /tmp/ /did /out /node_modules/ /.superpowers/ /github.git/ __pycache__/ > "$TREE/.gitignore"
  printf '%s\n' 'zz-made-up-private-name' '#must-match: on zz-made-up-private-name' > "$TREE/.superpowers/private-patterns.txt"
  printf '#!%s\n' "$BASH_BIN" | tee "$TREE"/scripts/{run-guards,check-versions}.sh > "$TREE/node_modules/.bin/stylelint"
  chmod +x "$TREE"/scripts/*.sh "$TREE/node_modules/.bin/stylelint"
  stand_in go ''
  touch "$TREE/family-guards.toml"
  git init -q -b main "$TREE" && git init -q --bare "$TREE/github.git"
  # Stop here, loudly, if git would act on any repository but the throwaway ones.
  [[ "$(git -C "$TREE" rev-parse --absolute-git-dir 2>/dev/null)" == "$(cd "$TREE" && pwd -P)/.git" ]] ||
    { echo "FAIL: the throwaway tree is not a repository of its own; nothing was pushed"; exit 1; }
  in_push remote add origin "$TREE/github.git"
  # The release check wants the first commit of the waivers file to have had one.
  echo "one-time-zone | a.go | b | 1 | Task 1 | 2026-01-01" > "$TREE/scripts/guard-waivers.txt"
  in_push add -A && in_push commit -qm "one"
  : > "$TREE/scripts/guard-waivers.txt"; in_push commit -qam "two" && in_push push -q origin main
}
# push <what>...: with the hook, and with no terminal, so nothing waits for an answer.
push() { run 60 setsid -w git -c core.hooksPath=scripts/hooks push origin "$@"; }
on_github() { git -C "$TREE/github.git" rev-parse -q --verify "$1^{commit}" 2>/dev/null; }

push_tree; before="$(on_github main)"
mkdir -p "$TREE/docs"; touch "$TREE/TENETS.md" "$TREE/docs/zz-made-up-private-name.md"
in_push add -A && in_push commit -qm "three" && in_push rm -rq TENETS.md docs && in_push commit -qm "four"
in_push tag -a v1 -m "tried on zz-made-up-private-name"
push main v1
check "a push that must not go: it is refused" test "$rc" != 0
check "a push that must not go: nothing of it is on GitHub" test "$(on_github main) $(on_github v1)" = "$before "
check "TENETS.md, in a commit that a later one puts right: it says so" says "TENETS.md [local-file-in-history] in 1 of the 2 commits being pushed"
check "a private name in a file's name: it says which file, without the name" says "docs/….md [private-name"
in_push tag -d v1 > "$OUT"; in_push reset -q --hard HEAD~2; in_push tag -a v1 -m "tried on zz-made-up-private-name"; push v1
check "a private name in a tag's message: the push is refused" test "$rc$(on_github v1)" = 1
check "a private name in a tag's message: it says which tag" says "tag v1 [private-name"
check "a private name is never printed" says_not "zz-made-up-private-name"

push_tree
in_push commit -q --allow-empty -m "three" -m "Waiver-Approved: 2026-01-01 a made-up approval"
in_push tag -a v1 -m "the release"; new="$(in_push rev-parse HEAD)"
push main v1
check "an approval, and no terminal to ask on: the push is refused" test "$rc" != 0
check "an approval, and no terminal to ask on: it says so" says "there is no terminal to ask on"
check "main and a tag in one push: the approval in both is shown once" test "$(grep -c "${new:0:10} three" "$OUT")" = 1
echo "$new" > "$TREE/.git/hops-push-approvals"; push main v1
check "main and a tag in one push, with the file it asks for: the push goes" test "$rc" = 0
check "main and a tag in one push, with the file it asks for: both are on GitHub" test "$(on_github main) $(on_github v1)" = "$new $new"
check "the file is used once" test ! -e "$TREE/.git/hops-push-approvals"

echo
echo "$pass passed, $failn failed"
[[ $failn == 0 ]]
