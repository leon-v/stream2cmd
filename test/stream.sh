#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
OUT_DIR="$SCRIPT_DIR/out"
mkdir -p "$OUT_DIR"

FIFO="$OUT_DIR/stream.fifo"
OUTPUT="$OUT_DIR/output.log"
COLLECTOR="$OUT_DIR/collect.sh"

# Create collector script (simulates what the PHP forwarder does)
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

echo "=== Starting stream2cmd ==="
"$PROJECT_DIR/stream2cmd" \
  --fifo "$FIFO" \
  --cmd "$COLLECTOR" \
  --idle 10 &
DAEMON_PID=$!
sleep 0.2

echo "=== Burst 1: PHP error log ==="
cat "$SCRIPT_DIR/fixtures/php-error.log" > "$FIFO"
echo "--- sent php-error.log ---"

sleep 0.5

echo "=== Burst 2: Nginx access log ==="
cat "$SCRIPT_DIR/fixtures/nginx-access.log" > "$FIFO"
echo "--- sent nginx-access.log ---"

sleep 0.5

"$PROJECT_DIR/stream2cmd" --fifo "$FIFO" --end 2>/dev/null || true
wait "$DAEMON_PID" 2>/dev/null || true
rm -f "$FIFO" "$COLLECTOR"

echo "=== Done ==="
