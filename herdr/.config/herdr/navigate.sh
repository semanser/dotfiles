#!/bin/sh
set -eu

case "$1" in
    h) direction=left ;;
    j) direction=down ;;
    k) direction=up ;;
    l) direction=right ;;
    *) exit 2 ;;
esac

if [ -n "${HERDR_PANE_ID:-}" ]; then
    info=$(herdr pane process-info --pane "$HERDR_PANE_ID")
else
    info=$(herdr pane process-info --current)
fi
pane=$(printf '%s' "$info" | jq -er '.result.process_info.pane_id')
if printf '%s' "$info" | jq -e 'any(.result.process_info.foreground_processes[]?; .name == "nvim" or .name == "nvimdiff")' >/dev/null; then
    exec herdr pane send-keys "$pane" "ctrl+$1"
fi
exec herdr pane focus --pane "$pane" --direction "$direction"
