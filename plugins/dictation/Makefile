# rex-dictate: build, test and vet it, or build it for other machines.
#
# Every plugin's Makefile has the targets build, test, vet, vet-all, dist and
# clean; the repository's Makefile runs them for all plugins, with BIN and
# DIST at the top of the repository. rex-dictate builds on t-rex, the module
# in ../t-rex (go.mod's replace, or the repository's go.work).
BIN ?= bin
DIST ?= dist
EXE := $(if $(filter Windows_NT,$(OS)),.exe,)

# Cross-compiling rex-dictate needs a C compiler for each target, for the
# microphone code (miniaudio, through cgo). zig provides them all: `mise use
# zig`.
ZIG ?= zig
TARGETS := linux/amd64:x86_64-linux-gnu.2.28 linux/arm64:aarch64-linux-gnu.2.28 \
	windows/amd64:x86_64-windows-gnu windows/arm64:aarch64-windows-gnu

.PHONY: build install setup uninstall test vet vet-all dist clean

build:
	go build -o $(BIN)/rex-dictate$(EXE) ./cmd/rex-dictate

# Build rex-dictate and t-rex, copy them into ~/.local/bin and add their Rex
# actions and shortcuts, the shell hook, the pi extension and a config. See
# install.sh at the top.
install setup:
	../../install.sh

# Take rex-dictate out again; t-rex, the config and the history stay.
uninstall:
	rex-dictate$(EXE) uninstall

test:
	go test ./...

vet:
	go vet ./...

# Vet for every operating system rex-dictate runs on.
vet-all:
	for os in darwin linux windows; do GOOS=$$os CGO_ENABLED=0 go vet ./... || exit 1; done

# rex-dictate (with microphone support) for Linux and Windows, and the t-rex
# it installs beside it for every system, all in $(DIST).
dist:
	@mkdir -p $(DIST)
	@for t in $(TARGETS); do \
		p=$${t%%:*}; z=$${t#*:}; os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		echo "$(DIST)/rex-dictate-$$os-$$arch$$ext"; \
		CGO_ENABLED=1 GOOS=$$os GOARCH=$$arch CC="$(ZIG) cc -target $$z" CXX="$(ZIG) c++ -target $$z" \
			go build -trimpath -ldflags='-s -w' -o $(DIST)/rex-dictate-$$os-$$arch$$ext ./cmd/rex-dictate || exit 1; \
	done
	@$(MAKE) --no-print-directory -C ../t-rex dist DIST=$(abspath $(DIST))

clean:
	rm -rf bin dist
