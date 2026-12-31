#!/bin/bash
set -e

source "$(dirname "$0")/lib/node.sh" || exit 1
source "$(dirname "$0")/lib/ui-build.sh" || exit 1

# --offline: build with no network (the upgrade proof uses it: tests/prerelease/upgrade/README.md › Run).
# npm install is skipped and the frontend's node_modules must already match package-lock.json exactly (it stops,
# saying so, if they don't); Go uses only its local module cache (GOPROXY=off: a missing module stops the build).
# Without it, npm install runs first. (The release workflow and the Dockerfile build with steps of their own, and npm ci.)
OFFLINE=0
case "${1:-}" in
  "") ;;
  --offline) OFFLINE=1 ;;
  *) echo "usage: $0 [--offline]" >&2; exit 2 ;;
esac

echo "Building HOPS..."

# Build frontend
echo "Building frontend..."
ui_build_lock
cd frontend
if [[ $OFFLINE == 1 ]]; then
  export GOPROXY=off
  echo "Offline: using the node_modules already in frontend/ (no npm install)"
  node -e '
const fs = require("fs");
const need = JSON.parse(fs.readFileSync("package-lock.json", "utf8")).packages;
let have;
try { have = JSON.parse(fs.readFileSync("node_modules/.package-lock.json", "utf8")).packages; }
catch (e) { console.error("✗ frontend/node_modules is missing or was never installed (" + e.message + "). Run npm ci in frontend/ (it needs the network), then build again."); process.exit(1); }
const bad = [];
for (const [k, v] of Object.entries(need)) {
  if (!k) continue;
  if (!have[k]) { if (!v.optional) bad.push(k + " is not installed"); continue; }
  if (have[k].version !== v.version) bad.push(k + " is " + have[k].version + ", package-lock.json wants " + v.version);
}
for (const k of Object.keys(have)) if (!need[k]) bad.push(k + " is installed but not in package-lock.json");
if (bad.length) { console.error("✗ frontend/node_modules does not match package-lock.json (" + bad.length + "):\n  " + bad.slice(0, 20).join("\n  ") + "\nRun npm ci in frontend/ (it needs the network), then build again."); process.exit(1); }
' || exit 1
else
  npm install
fi
npm run build
cd ..

# Stage the frontend build inside the backend module so go:embed can pick it
# up (//go:embed can't reach paths outside its own module). The binary ships
# with the UI embedded — there is no separate frontend/build to deploy.
echo "Embedding frontend..."
# When this script ends, however it ends: the placeholder that git tracks in that folder is there again (it is removed
# here and not kept, so it is never inside the program), and the HOPS helper downloads below are emptied.
top="$PWD"
put_back() {
  cd "$top"
  mkdir -p backend/internal/web/build
  cat > backend/internal/web/build/.gitkeep <<'EOT'
# This placeholder keeps the embedded-frontend package compiling on a fresh
# checkout, before `npm run build` + copy populates this directory with the
# real SvelteKit output. Do not delete. See backend/internal/web/web.go.
EOT
  ./scripts/build-helper-bundle.sh --clean
}
trap put_back EXIT
rm -rf backend/internal/web/build
mkdir -p backend/internal/web/build
cp -r frontend/build/. backend/internal/web/build/
ui_build_matches backend/internal/web/build

# The HOPS helper downloads, built with this HOPS's version and embedded too
# (Settings › HOPS helpers serves them). A helper that fails to build fails
# this build: there is never a half bundle. Emptied again afterwards (put_back),
# so a later plain `go build` can't embed this one by accident.
echo "Building the HOPS helper downloads..."
./scripts/build-helper-bundle.sh "$(tr -d '[:space:]' < VERSION)"

# Build backend
echo "Building backend..."
cd backend
CGO_ENABLED=0 go build -o hops ./cmd/hops
cd ..

echo "Build complete!"
echo "Backend binary (UI embedded): backend/hops"
