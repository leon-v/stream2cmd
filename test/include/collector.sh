#!/usr/bin/env bash
MAGENTA=$(printf '\e[0;35m')
CLEAR=$(printf '\e[0m')

COLLECTOR_COUNTER_FILE="$1"

c=0
if [ -f "$COLLECTOR_COUNTER_FILE" ]; then
  c=$(cat "$COLLECTOR_COUNTER_FILE")
fi
c=$((c + 1))
echo "$c" > "$COLLECTOR_COUNTER_FILE"

echo "${MAGENTA}Collector $c started${CLEAR}"

n=0
while IFS= read -r line; do
  n=$((n + 1))
  echo "${MAGENTA}[$n] ${line}${CLEAR}"
done

echo "${MAGENTA}Collector $c ended${CLEAR}"
