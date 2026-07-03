#!/usr/bin/env bash

source "$(cd "$(dirname "$0")" && pwd)/include/common.sh"

log "${CYAN}slow-stream test${CLEAR}"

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

log "sending 10 lines, 100ms apart (all within idle window)"
for i in $(seq 1 10); do
  send "line $i"
  sleep 0.1
done

log "idle gap (500ms > 200ms idle timeout)"
sleep 0.5

log "closing FIFO writer"
exec 9>&-

log "sending --end"
"$PROJECT_DIR/stream2cmd" --fifo "$FIFO" --end

ok "done"
