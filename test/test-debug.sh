#!/usr/bin/env bash

if [ -n "${1:-}" ]; then
  FIFO="$1"
  FIFO_EXTERNAL=1
fi

source "$(cd "$(dirname "$0")" && pwd)/common.sh"

log "${CYAN}--debug test${CLEAR}"

log "starting daemon (--idle 200 --debug)"

"$PROJECT_DIR/stream2cmd" \
  --fifo "$FIFO" \
  --cmd "$COLLECTOR" \
  --idle 200 \
  --prefix "$PREFIX" \
  --debug \
  -d
sleep 0.3

log "opening FIFO writer"
exec 9>"$FIFO"

log "same burst — 4 lines 100ms apart (within idle window)"
send "line 1"
sleep 0.1
send "line 2"
sleep 0.1
send "line 3"
sleep 0.1
send "line 4"

log "idle gap (500ms > 200ms idle timeout)"
sleep 0.5

log "second burst — 2 lines"
send "line 5"
send "line 6"

log "idle gap"
sleep 0.5

log "third burst — 1 line"
send "line 7"

log "idle gap"
sleep 0.5

log "closing FIFO writer"
exec 9>&-

if [ -z "${FIFO_EXTERNAL:-}" ]; then
  log "sending --end"
  "$PROJECT_DIR/stream2cmd" --fifo "$FIFO" --end
fi

ok "done"
