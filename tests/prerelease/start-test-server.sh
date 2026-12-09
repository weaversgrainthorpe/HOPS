#!/usr/bin/env bash
# Start a fresh HOPS process for the pre-release test suite.
# Picks a clean tempdir for --data so the user's real homelab DB is never
# touched. Builds the backend on demand if frontend/build or the binary
# don't exist yet. Cleans up on exit: its data folder, its fake helper bundle folder and its two info
# files (Playwright stops it with SIGTERM, playwright.config.ts gracefulShutdown, so the trap below runs).
#
# HOPS reads its port from the app_settings table (port is a runtime
# setting, not a CLI flag). We pre-seed that table before launching so
# the test process binds the port the Playwright config expects.
#
# Playwright's webServer block in playwright.config.ts launches this and
# waits for /api/health.
set -euo pipefail

REPO_DIR="$(cd "$(dirname "$0")/../.." && pwd)"
PORT="${HOPS_TEST_PORT:-18080}"

log() { echo "[start-test-server] $*" >&2; }

RELEASE=0
[[ "${HOPS_TEST_BUILD:-dev}" == "release" ]] && RELEASE=1

if [[ $RELEASE == 1 ]]; then
  # Release mode: the real shipped artifact (scripts/build.sh: UI embedded, no -tags dev,
  # no --frontend flag). Rebuilt unless backend/hops is newer than every backend + frontend source.
  # backend/hops is also what specs that spawn their own HOPS use (hops-bin.ts).
  BIN="$REPO_DIR/backend/hops"
  if [[ ! -x "$BIN" ]] || [[ -n "$(find "$REPO_DIR/backend/cmd" "$REPO_DIR/backend/internal" "$REPO_DIR/frontend/src" "$REPO_DIR/frontend/static" -type f -newer "$BIN" -not -path '*/internal/web/build/*' -print -quit)" ]]; then
    log "Building the release binary (scripts/build.sh)"
    (cd "$REPO_DIR" && ./scripts/build.sh) >&2
  fi
  log "Release mode: UI embedded, no --frontend"
  FRONTEND_ARGS=()
else
# Ensure backend binary exists
# A separate -tags dev binary: --frontend does not exist in release builds
# (backend/hops from build.sh), so the harness never shares that binary.
BIN="$REPO_DIR/backend/hops-testdev"
if [[ ! -x "$BIN" ]] || [[ -n "$(find "$REPO_DIR/backend/cmd" "$REPO_DIR/backend/internal" -name '*.go' -newer "$BIN" -print -quit)" ]]; then
  log "Building backend (-tags dev)"
  (cd "$REPO_DIR/backend" && CGO_ENABLED=0 go build -tags dev -o hops-testdev ./cmd/hops) >&2
fi

# Ensure frontend build exists
FRONTEND_BUILD="$REPO_DIR/frontend/build"
if [[ ! -f "$FRONTEND_BUILD/index.html" ]]; then
  log "Building frontend"
  source "$REPO_DIR/scripts/lib/node.sh" || exit 1
  (cd "$REPO_DIR/frontend" && npm run build) >&2
fi
FRONTEND_ARGS=(--frontend "$FRONTEND_BUILD" --no-lan-multicast --status-loopback-only)  # dev build: Discovery sends nothing onto the real LAN; status checks look up no public site (the Sample has some)
fi

# The HOPS helper for the SSH script tile specs (e2e/ssh-script.spec.ts): always the -tags dev build
# (its run --test-hops/--test-code/--test-folder/--test-time-scale flags exist only there); the
# helper is a separate program, never part of the HOPS binary under test.
HELPER_BIN="$REPO_DIR/helper/hops-helper-testdev"
if [[ ! -x "$HELPER_BIN" ]] || [[ -n "$(find "$REPO_DIR/helper" \( -name '*.go' -o -name go.mod -o -name go.sum \) -newer "$HELPER_BIN" -print -quit)" ]]; then
  log "Building the HOPS helper (-tags dev)"
  (cd "$REPO_DIR/helper" && CGO_ENABLED=0 go build -tags dev -o hops-helper-testdev ./cmd/hops-helper) >&2
fi

# Fresh tempdir per run — discarded on exit
DATA_DIR="$(mktemp -d -t hops-prerelease-XXXXXX)"
DB="$DATA_DIR/hops.db"
log "Data dir: $DATA_DIR"
BUNDLE_DIR=""
HOPS_PID=""
HELPER_PID=""
# What the SSH script spec needs to find the helper started below (its pid and actions folder).
HELPER_INFO="${TMPDIR:-/tmp}/hops-prerelease-helper-$PORT.json"
rm -f "$HELPER_INFO"
# Where this server's database is, for a spec that must store what no write path makes (a folder
# stored below its minimum, as an older HOPS left it: helpers.ts storeFolderBox). Synthetic data only.
DATA_INFO="${TMPDIR:-/tmp}/hops-prerelease-data-$PORT.json"
printf '{"db":"%s"}\n' "$DB" >"$DATA_INFO"
cleanup() {
  [[ -z "$HELPER_PID" ]] || kill "$HELPER_PID" 2>/dev/null || true
  [[ -z "$HOPS_PID" ]] || kill "$HOPS_PID" 2>/dev/null || true
  wait 2>/dev/null || true
  log "Cleaning up $DATA_DIR"
  rm -rf "$DATA_DIR" "$HELPER_INFO" "$DATA_INFO"
  [[ -z "$BUNDLE_DIR" ]] || rm -rf "$BUNDLE_DIR"
}
trap cleanup EXIT
trap 'exit 143' TERM INT

# Dev build: a small FAKE HOPS helper bundle (synthetic bytes, not programs) served through the real
# download path with --helper-bundle (a -tags dev flag), so the specs can download and check bytes
# (helpers/fakeBundle.ts makes the same bytes). The release binary serves the bundle built into it.
if [[ $RELEASE == 0 ]]; then
  BUNDLE_DIR="$(mktemp -d -t hops-prerelease-bundle-XXXXXX)"
  python3 - "$BUNDLE_DIR" "$(tr -d '[:space:]' < "$REPO_DIR/VERSION")" <<'PYEOF'
import gzip, hashlib, json, os, sys
out, version = sys.argv[1], sys.argv[2]
files = []
for os_, arch, ext in [("windows", "amd64", ".exe"), ("windows", "arm64", ".exe"), ("linux", "amd64", ""), ("linux", "arm64", ""), ("linux", "armv7", ""), ("darwin", "amd64", ""), ("darwin", "arm64", "")]:
    name = f"hops-helper-{version}-{os_}-{arch}{ext}"
    data = (f"synthetic HOPS helper for {os_}/{arch} (e2e test bytes, not a program)\n" * 1000).encode()
    with open(os.path.join(out, name + ".gz"), "wb") as f:
        f.write(gzip.compress(data, 9))
    files.append({"os": os_, "arch": arch, "file": name, "size": len(data), "sha256": hashlib.sha256(data).hexdigest()})
with open(os.path.join(out, "manifest.json"), "w") as f:
    json.dump({"version": version, "files": files}, f)
PYEOF
  log "Fake HOPS helper bundle: $BUNDLE_DIR"
  FRONTEND_ARGS+=(--helper-bundle "$BUNDLE_DIR")
fi

# Pre-seed app_settings.server.port so hops binds the port Playwright expects, and turn off the
# GitHub version check (Settings › Global settings › Server) so no test run ever asks GitHub.
# The HOPS time zone is set too (tenet 13), so a run on a computer set to UTC (CI) gets the same pages
# as one elsewhere, without the "choose your time zone" notice; date-style.spec.ts sets its own.
# The failed sign-in limit starts raised (1000 a minute): the specs that sign in through the page
# (some with a wrong password on purpose) need it, and their setSetting(…, '1000') then has nothing
# to change, so it sends nothing; api/boundaries.spec lowers it for its own burst and puts it back.
# The schema match must stay in sync with database.go.
log "Pre-seeding port=$PORT"
python3 - <<EOF
import sqlite3
conn = sqlite3.connect("$DB")
conn.execute("""CREATE TABLE IF NOT EXISTS app_settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
)""")
conn.execute("INSERT OR REPLACE INTO app_settings(key, value) VALUES('server.port', '$PORT')")
conn.execute("INSERT OR REPLACE INTO app_settings(key, value) VALUES('time.zone', 'Europe/London')")
conn.execute("INSERT OR REPLACE INTO app_settings(key, value) VALUES('auth.login_rate_limit_per_min', '1000')")
conn.commit()
conn.close()
EOF

# Release mode has no --status-loopback-only (a dev flag), and the status checker checks at once on
# start, so the Sample's three status-checked public sites (its Tiles tab) would be looked up. So in
# release mode this data folder starts with the Sample already in it (the shipped sample.json) with
# that tab's status checks set to Disabled, and the "sample added" record a fresh install writes.
# The schemas match database.go (CREATE TABLE IF NOT EXISTS there leaves these as they are).
if [[ $RELEASE == 1 ]]; then
  log "Release mode: seeding the Sample with its Tiles tab's status checks off (no public site is checked)"
  python3 - "$DB" "$REPO_DIR/backend/internal/database/sample.json" <<'PYEOF'
import json, sqlite3, sys
doc = json.load(open(sys.argv[2]))
tiles = [t for d in doc["dashboards"] for t in d["tabs"] if t["name"] == "Tiles"]
if not tiles:
    sys.exit("start-test-server: the shipped Sample has no Tiles tab; update this seeding")
for t in tiles:
    t["statusChecksEnabled"] = False
conn = sqlite3.connect(sys.argv[1])
conn.execute("""CREATE TABLE IF NOT EXISTS config (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    data TEXT NOT NULL,
    updated_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
)""")
conn.execute("""CREATE TABLE IF NOT EXISTS once_markers (
    name       TEXT PRIMARY KEY,
    state      TEXT NOT NULL,
    updated_at DATETIME DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ','now'))
)""")
conn.execute("INSERT OR REPLACE INTO config (id, data) VALUES (1, ?)", (json.dumps(doc),))
conn.execute("INSERT OR REPLACE INTO once_markers (name, state) VALUES ('sample-3.2-added', 'done')")
conn.commit()
conn.close()
PYEOF
fi

# Dev build: HOPS mints one HOPS helper pairing code at start (--test-helper-code-file, a -tags dev
# flag; a release binary mints codes only for a signed-in admin), which the helper below pairs with.
CODE_FILE="$DATA_DIR/helper-pairing-code"
if [[ $RELEASE == 0 ]]; then
  FRONTEND_ARGS+=(--test-helper-code-file "$CODE_FILE")
fi

log "Starting hops on port $PORT"
# The UI is embedded in the binary, but the harness serves it from disk via
# the --frontend dev override (-tags dev build) so the frontend can be rebuilt without rebuilding
# the Go binary. This is intentional — don't drop the flag.
"$BIN" \
  --data "$DATA_DIR" \
  "${FRONTEND_ARGS[@]}" \
  --host 127.0.0.1 &
HOPS_PID=$!

# The dev HOPS helper, paired with this HOPS for this session only (temporary settings, its own HOME,
# XDG_CONFIG_HOME and TMPDIR inside the data dir: process env for isolation, not a setting), with an
# empty actions folder the spec fills with synthetic scripts, and stop-after limits divided by 60.
# Release mode has no pairing hook: the spec says it was skipped, and why.
if [[ $RELEASE == 0 ]]; then
  for _ in $(seq 1 600); do
    [[ -s "$CODE_FILE" ]] && break
    kill -0 "$HOPS_PID" 2>/dev/null || { log "hops exited before minting the helper pairing code"; exit 1; }
    sleep 0.1
  done
  [[ -s "$CODE_FILE" ]] || { log "hops minted no helper pairing code within 60 s"; exit 1; }
  for _ in $(seq 1 600); do
    curl -fsS -o /dev/null "http://127.0.0.1:$PORT/api/health" 2>/dev/null && break
    sleep 0.1
  done
  HELPER_HOME="$DATA_DIR/helper-home"
  ACTIONS="$DATA_DIR/helper-actions"
  mkdir -p "$HELPER_HOME/.config" "$HELPER_HOME/tmp" "$ACTIONS"
  HOME="$HELPER_HOME" XDG_CONFIG_HOME="$HELPER_HOME/.config" TMPDIR="$HELPER_HOME/tmp" \
    "$HELPER_BIN" run --test-hops "http://127.0.0.1:$PORT" --test-code "$(tr -d '[:space:]' < "$CODE_FILE")" \
    --test-folder "$ACTIONS" --test-time-scale 60 >"$DATA_DIR/helper.log" 2>&1 &
  HELPER_PID=$!
  python3 - "$HELPER_INFO" "$HELPER_PID" "$ACTIONS" "$DATA_DIR/helper.log" <<'PYEOF'
import json, sys
out, pid, folder, logf = sys.argv[1:]
with open(out, "w") as f:
    json.dump({"pid": int(pid), "folder": folder, "log": logf}, f)
PYEOF
  log "HOPS helper (dev build) started, pid $HELPER_PID, actions folder $ACTIONS"
else
  printf '{"skipped":"release build: HOPS has no test pairing hook, so no HOPS helper was started"}\n' >"$HELPER_INFO"
  log "Release mode: no HOPS helper (a release build has no test pairing hook)"
fi

wait "$HOPS_PID"
