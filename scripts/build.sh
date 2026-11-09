#!/bin/bash
set -e

source "$(dirname "$0")/lib/node.sh" || exit 1

echo "Building HOPS..."

# Build frontend
echo "Building frontend..."
cd frontend
npm install
npm run build
cd ..

# Stage the frontend build inside the backend module so go:embed can pick it
# up (//go:embed can't reach paths outside its own module). The binary ships
# with the UI embedded — there is no separate frontend/build to deploy.
echo "Embedding frontend..."
rm -rf backend/internal/web/build
mkdir -p backend/internal/web/build
cp -r frontend/build/. backend/internal/web/build/

# The HOPS helper downloads, built with this HOPS's version and embedded too
# (Settings › HOPS helpers serves them). A helper that fails to build fails
# this build: there is never a half bundle. Emptied again afterwards, so a
# later plain `go build` can't embed this one by accident.
echo "Building the HOPS helper downloads..."
trap './scripts/build-helper-bundle.sh --clean' EXIT
./scripts/build-helper-bundle.sh "$(tr -d '[:space:]' < VERSION)"

# Build backend
echo "Building backend..."
cd backend
CGO_ENABLED=0 go build -o hops ./cmd/hops
cd ..

echo "Build complete!"
echo "Backend binary (UI embedded): backend/hops"
