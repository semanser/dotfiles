if status is-interactive; and test -n "$REX_BLOCK"; and not set -q CODEX_THREAD_ID; and not set -q CODEX_SESSION_ID; and not set -q FISH_STARTED_CODEX
    function __start_codex_once --on-event fish_prompt
        functions --erase __start_codex_once
        if command -q codex
            # Rex needs the pane environment when Codex runs its session-start hook.
            FISH_STARTED_CODEX=1 command codex --no-daemon
        end
    end
end

alias n "nvim"
alias c="clear"
alias tp="~/Programming/tmux-fzf.sh"
set -U fish_greeting

zoxide init fish | source

# Added by OrbStack: command-line tools and integration
# This won't be added again if you remove it.
source ~/.orbstack/shell/init2.fish 2>/dev/null || :
fish_add_path -g ~/.local/bin
if test -r ~/.config/op/plugins.sh
    source ~/.config/op/plugins.sh
end

if status is-interactive
    if test -n "$HERDR_WORKSPACE_ID"
        if test -n "$herdr_machine_label"
            command herdr workspace report-metadata "$HERDR_WORKSPACE_ID" --source fish --token "machine=$herdr_machine_label" >/dev/null 2>&1
        end
    else if isatty stdin; and isatty stdout; and command -q herdr
        if set -q TMUX; or set -q REX_BLOCK; or set -q HERDR_PANE_ID; or set -q VSCODE_INJECTION; or set -q CODEX_THREAD_ID
            return
        end
        exec herdr
    end
end
