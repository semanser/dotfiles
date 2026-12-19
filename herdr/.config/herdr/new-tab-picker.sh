#!/bin/sh
set -eu

choice=$(printf '%s\n' '1  Codex' '2  Claude' '3  Empty terminal' |
    fzf --no-multi --layout=reverse --no-info --prompt='> ' \
        --bind='tab:replace-query,1:become(echo 1),2:become(echo 2),3:become(echo 3)') || exit 0

case "$choice" in
    1|'1  Codex') executable=codex ;;
    2|'2  Claude') executable=claude ;;
    3|'3  Empty terminal') executable='' ;;
    *) exit 0 ;;
esac

set -- tab create --focus --cwd "$PWD"
if [ -n "${HERDR_WORKSPACE_ID:-}" ]; then
    set -- "$@" --workspace "$HERDR_WORKSPACE_ID"
fi
if [ -n "$executable" ]; then
    # Herdr 0.9.5 uses SHELL as the initial executable for each tab.
    set -- "$@" --env "SHELL=$HERDR_PLUGIN_ROOT/launch-agent.sh" \
        --env "HERDR_PICKER_SHELL=${SHELL:-/bin/sh}" --env "HERDR_PICKER_AGENT=$executable"
fi
exec herdr "$@" >/dev/null
