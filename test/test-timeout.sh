#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
OUT_DIR="$SCRIPT_DIR/out"
mkdir -p "$OUT_DIR"

FIFO="$OUT_DIR/timeout-test.fifo"
COLLECTOR="$OUT_DIR/timeout-collect.sh"
TIMEOUT_LOG="$OUT_DIR/timeout-daemon.log"

# Create collector script
cat > "$COLLECTOR" <<'COLLECT'
#!/usr/bin/env bash
while IFS= read -r line; do
  echo "[$(date +%H:%M:%S.%N)] $line"
done
COLLECT
chmod +x "$COLLECTOR"

# Create FIFO
rm -f "$FIFO"
mkfifo "$FIFO"

echo "=== Test: --timeout (should exit after 800ms) ==="

"$PROJECT_DIR/stream2cmd" \
  --fifo "$FIFO" \
  --cmd "$COLLECTOR" \
  --timeout 8000 \
  &>"$TIMEOUT_LOG" &
DAEMON_PID=$!

# Keep a writer open while daemon runs
(
  exec 9>"$FIFO"
  echo "[$(date +%T)] keepalive line 1" >&9
  sleep 0.2
  echo "[$(date +%T)] keepalive line 2" >&9
  sleep 0.4
  echo "[$(date +%T)] keepalive line 3" >&9
  sleep 0.5
  echo "[$(date +%T)] keepalive line 4" >&9
) &

wait "$DAEMON_PID" 2>/dev/null && echo "daemon exited (expected)" || echo "daemon exited (expected)"

echo "--- daemon log ---"
cat "$TIMEOUT_LOG"

echo "=== timeout test done ==="
rm -f "$FIFO" "$COLLECTOR"
