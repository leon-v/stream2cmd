#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
OUT_DIR="$SCRIPT_DIR/out"
mkdir -p "$OUT_DIR"

FIFO="$OUT_DIR/end-test.fifo"
COLLECTOR="$OUT_DIR/end-collect.sh"
DAEMON_LOG="$OUT_DIR/end-daemon.log"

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

echo "=== Test: --end (signal running daemon) ==="

# Start daemon
"$PROJECT_DIR/stream2cmd" \
  --fifo "$FIFO" \
  --cmd "$COLLECTOR" \
  --idle 10 \
  &>"$DAEMON_LOG" &
DAEMON_PID=$!

# Open writer and send a burst
exec 9>"$FIFO"
echo "daemon PID: $DAEMON_PID"
sleep 0.2
echo "line 1" >&9
echo "line 2" >&9
sleep 0.1

# Stop via --end
echo "--- sending --end ---"
"$PROJECT_DIR/stream2cmd" --fifo "$FIFO" --end

sleep 0.5
if kill -0 "$DAEMON_PID" 2>/dev/null; then
  echo "FAIL: daemon still running"
  kill -9 "$DAEMON_PID" 2>/dev/null || true
  exit 1
else
  echo "PASS: daemon stopped"
fi

exec 9>&-

echo "--- daemon log ---"
cat "$DAEMON_LOG"

echo "=== end test done ==="
rm -f "$FIFO" "$COLLECTOR"
