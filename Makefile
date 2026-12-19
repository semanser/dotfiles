PACKAGES := $(filter-out codex-tmux-agent/,$(wildcard */))

all:
	stow --verbose --target=$$HOME --adopt --restow -t ~ $(PACKAGES)

delete:
	stow --verbose --target=$$HOME --delete -t ~ $(PACKAGES)

agent:
	cd codex-tmux-agent && go build -o ../bin/bin/codex-tmux-agent .
