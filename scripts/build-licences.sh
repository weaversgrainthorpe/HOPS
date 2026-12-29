#!/usr/bin/env bash
# Writes the list of the software HOPS is built from (THIRD_PARTY_NOTICES.md) and the licence texts every
# copy of HOPS and of the HOPS helper carries (backend/internal/licences/licences.txt,
# helper/internal/licences/licences.txt). Commit what it changes.
#
#   scripts/build-licences.sh            write them
#   scripts/build-licences.sh --check    write nothing: say which is out of date (or why it couldn't check), and fail
#
# Run it after adding, removing or updating anything HOPS is built from (Go, a Go module, a browser package),
# and after any change to THIRD_PARTY_NOTICES.md: the tests fail until it has been run. It needs Go, the Go
# modules (go mod download in backend/ and helper/) and frontend/node_modules (npm ci), and no network.
# Anything missing stops it, by name, before a file is written.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/../backend"
GOPROXY=off exec go run ./cmd/licencesgen "$@"
