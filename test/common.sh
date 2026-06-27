set -euo pipefail

CLEAR=$(printf '\e[0m')
BLUE=$(printf '\e[0;34m')
GREEN=$(printf '\e[0;32m')
YELLOW=$(printf '\e[0;33m')
CYAN=$(printf '\e[0;36m')
MAGENTA=$(printf '\e[0;35m')

log()   { printf '%s[test]%s %s\n' "$BLUE" "$CLEAR" "$*"; }
ok()    { printf '%s[test]%s %s\n' "$GREEN" "$CLEAR" "$*"; }
send()  {
  local msg="$1"
  printf '%s[test]%s --> %s\n' "$YELLOW" "$CLEAR" "$msg"
  echo "$msg" >&9
}

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
PROJECT_DIR="$(cd "$SCRIPT_DIR/.." && pwd)"
OUT_DIR="$SCRIPT_DIR/out"
mkdir -p "$OUT_DIR"

FIFO="$OUT_DIR/$(basename "$0" .sh).fifo"

SEED=$(date +%s%N | cksum | cut -d' ' -f1)
COLLECTOR_COUNTER_FILE="$OUT_DIR/$(basename "$0" .sh).counter.$SEED"
echo 0 > "$COLLECTOR_COUNTER_FILE"

cleanup() {
  rm -f "$FIFO" "$COLLECTOR_COUNTER_FILE"
}
trap cleanup EXIT

COLLECTOR="$SCRIPT_DIR/$(basename "$0" .sh).collector.sh $COLLECTOR_COUNTER_FILE"

PREFIX="${MAGENTA}[stream] <--- "

rm -f "$FIFO"
mkfifo "$FIFO"
