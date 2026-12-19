#!/bin/sh
set -eu

export SHELL="$HERDR_PICKER_SHELL"
agent=$HERDR_PICKER_AGENT
unset HERDR_PICKER_SHELL HERDR_PICKER_AGENT
# Fish normally adds this directory during interactive startup.
export PATH="$HOME/.local/bin:$PATH"
exec "$agent"
