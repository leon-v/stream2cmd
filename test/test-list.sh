#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
OUT_DIR="$SCRIPT_DIR/out"
mkdir -p "$OUT_DIR"

echo "=== Test: --list (show running instances) ==="

# First show current state (should be none or existing)
echo "--- current instances ---"
"$PROJECT_DIR/stream2cmd" --list 2>&1 || true

# Start two daemons with different FIFOs
FIFO1="$OUT_DIR/list-test-1.fifo"
FIFO2="$OUT_DIR/list-test-2.fifo"

rm -f "$FIFO1" "$FIFO2"
mkfifo "$FIFO1"
mkfifo "$FIFO2"

COLLECTOR1="$OUT_DIR/list-collect-1.sh"
COLLECTOR2="$OUT_DIR/list-collect-2.sh"

for f in "$COLLECTOR1" "$COLLECTOR2"; do
  cat > "$f" <<'COLLECT'
#!/usr/bin/env bash
while IFS= read -r line; do
  echo "[$(date +%H:%M:%S.%N)] $line"
done
COLLECT
  chmod +x "$f"
done

# Start daemon 1
"$PROJECT_DIR/stream2cmd" \
  --fifo "$FIFO1" \
  --cmd "$COLLECTOR1" \
  --idle 10 \
  &>/dev/null &
PID1=$!

# Start daemon 2
"$PROJECT_DIR/stream2cmd" \
  --fifo "$FIFO2" \
  --cmd "$COLLECTOR2" \
  --idle 10 \
  &>/dev/null &
PID2=$!

sleep 0.3

# Open writers so daemons don't block on FIFO open
exec 9>"$FIFO1"
exec 8>"$FIFO2"

echo "--- running daemons: $PID1 $PID2 ---"

# List running instances
echo "--- --list output ---"
"$PROJECT_DIR/stream2cmd" --list 2>&1 || true

# Clean up
kill "$PID1" "$PID2" 2>/dev/null || true
wait "$PID1" "$PID2" 2>/dev/null || true
exec 9>&-
exec 8>&-

rm -f "$FIFO1" "$FIFO2" "$COLLECTOR1" "$COLLECTOR2"

echo "=== list test done ==="
