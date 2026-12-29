#!/bin/bash

# Start development servers
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
HOPS_DIR="$(dirname "$SCRIPT_DIR")"
source "$SCRIPT_DIR/lib/node.sh" || exit 1

echo "Starting HOPS development servers..."
echo "Directory: $HOPS_DIR"

# Ensure data directory exists
mkdir -p "$HOPS_DIR/data"

# Cleanup function: stops both servers and ends this script, with 0 or the exit code it is given
cleanup() {
    echo ""
    echo "Shutting down..."
    if [ ! -z "$BACKEND_PID" ]; then
        kill $BACKEND_PID 2>/dev/null
    fi
    if [ ! -z "$FRONTEND_PID" ]; then
        kill $FRONTEND_PID 2>/dev/null
    fi
    # Also kill orphaned processes of THIS script only (its own binary path).
    # Never a broad pattern: it once matched the dev box's own service too.
    pkill -f "^\./hops --data $HOPS_DIR/data " 2>/dev/null
    exit "${1:-0}"
}

trap cleanup SIGINT SIGTERM

# Build and start backend
echo "Building and starting backend on :8080..."
cd "$HOPS_DIR/backend"
go build -tags dev -o hops ./cmd/hops   # -tags dev: --frontend exists only in dev builds
./hops --data "$HOPS_DIR/data" --frontend "$HOPS_DIR/frontend/build" &
BACKEND_PID=$!

# Wait for backend to start
sleep 2

# Check if backend started successfully
if ! kill -0 $BACKEND_PID 2>/dev/null; then
    echo "ERROR: Backend failed to start!"
    exit 1
fi

# Start frontend dev server
echo "Starting frontend on :5173..."
cd "$HOPS_DIR/frontend"
npm run dev -- --host --port 5173 &
FRONTEND_PID=$!

# Wait until it answers on its port, up to this many seconds. If its process ends first, it failed.
WEB_WAIT=30
WEB_ANSWERS=0
for _ in $(seq "$WEB_WAIT"); do
    kill -0 $FRONTEND_PID 2>/dev/null || break
    if (exec 3<>/dev/tcp/localhost/5173) 2>/dev/null; then
        WEB_ANSWERS=1
        break
    fi
    sleep 1
done
if [ "$WEB_ANSWERS" != 1 ]; then
    echo "ERROR: the web page server (frontend) failed to start; its output is above."
    cleanup 1
fi

echo ""
echo "=========================================="
echo "  HOPS Development Servers Running"
echo "=========================================="
echo ""
echo "  Frontend (dev):  http://localhost:5173"
echo "  Backend API:     http://localhost:8080"
echo "  Admin Panel:     http://localhost:5173/"
echo "  Dashboard:       http://localhost:5173/home"
echo ""
echo "  Press Ctrl+C to stop all servers"
echo "=========================================="
echo ""

# Wait for both processes
wait $BACKEND_PID $FRONTEND_PID
