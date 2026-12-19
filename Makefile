PACKAGES := $(wildcard */)

all:
	stow --verbose --target=$$HOME --adopt --restow -t ~ $(PACKAGES)

delete:
	stow --verbose --target=$$HOME --delete -t ~ $(PACKAGES)
