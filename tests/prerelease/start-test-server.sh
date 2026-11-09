#!/usr/bin/env bash
# Start a fresh HOPS process for the pre-release test suite.
# Picks a clean tempdir for --data so the user's real homelab DB is never
# touched. Builds the backend on demand if frontend/build or the binary
# don't exist yet. Cleans up the tempdir on exit.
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
FRONTEND_ARGS=(--frontend "$FRONTEND_BUILD" --no-lan-multicast)  # dev build: Discovery sends nothing onto the real LAN
fi

# The HOPS helper for specs that need one (tests/prerelease/helpers/fakeHelper.ts): always the
# -tags dev build (its --test-auto-allow and --folder flags exist only there), in either mode;
# the helper is a separate program, never part of the HOPS binary under test.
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
trap 'log "Cleaning up $DATA_DIR"; rm -rf "$DATA_DIR"; [[ -z "$BUNDLE_DIR" ]] || rm -rf "$BUNDLE_DIR"' EXIT

# Dev build: a small FAKE HOPS helper bundle (synthetic bytes, not programs) served through the real
# download path with --helper-bundle (a -tags dev flag), so the specs can download and check bytes
# (helpers/fakeBundle.ts makes the same bytes). The release binary serves the bundle built into it.
if [[ $RELEASE == 0 ]]; then
  BUNDLE_DIR="$(mktemp -d -t hops-prerelease-bundle-XXXXXX)"
  python3 - "$BUNDLE_DIR" "$(tr -d '[:space:]' < "$REPO_DIR/VERSION")" <<'PYEOF'
import gzip, hashlib, json, os, sys
out, version = sys.argv[1], sys.argv[2]
files = []
for os_, arch, ext in [("windows", "amd64", ".exe"), ("windows", "arm64", ".exe"), ("linux", "amd64", ""), ("linux", "arm64", ""), ("linux", "armv7", "")]:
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

# Pre-seed app_settings.server.port so hops binds the port Playwright expects.
# The schema match must stay in sync with database.go.
log "Pre-seeding port=$PORT"
python3 - <<EOF
import sqlite3
conn = sqlite3.connect("$DB")
conn.execute("""CREATE TABLE IF NOT EXISTS app_settings (
    key TEXT PRIMARY KEY,
    value TEXT NOT NULL,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
)""")
conn.execute("INSERT OR REPLACE INTO app_settings(key, value) VALUES('server.port', '$PORT')")
conn.commit()
conn.close()
EOF

log "Starting hops on port $PORT"
# The UI is embedded in the binary, but the harness serves it from disk via
# the --frontend dev override (-tags dev build) so the frontend can be rebuilt without rebuilding
# the Go binary. This is intentional — don't drop the flag.
exec "$BIN" \
  --data "$DATA_DIR" \
  "${FRONTEND_ARGS[@]}" \
  --host 127.0.0.1
