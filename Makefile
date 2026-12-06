PREFIX ?= $(HOME)/.local
EXE := $(if $(filter Windows_NT,$(OS)),.exe,)
BINDIR := $(PREFIX)/bin

# Cross-compiling rex-dictate needs a C compiler for each target, for the
# microphone code (miniaudio, through cgo). zig provides them all: `mise use
# zig`. t-rex is pure Go and needs none.
ZIG ?= zig
DICTATE_TARGETS := linux/amd64:x86_64-linux-gnu.2.28 linux/arm64:aarch64-linux-gnu.2.28 \
	windows/amd64:x86_64-windows-gnu windows/arm64:aarch64-windows-gnu
TREX_TARGETS := darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64

.PHONY: build install install-t-rex setup setup-t-rex uninstall test vet vet-all dist clean

build:
	go build -o bin/t-rex$(EXE) ./t-rex/cmd/t-rex
	go build -o bin/rex-dictate$(EXE) ./dictation/cmd/rex-dictate

# Install both on this machine, or t-rex alone: build, copy into $(BINDIR),
# add the Rex actions and shortcuts, the shell hook, the pi extension and a
# config, and reload Rex. See install.sh.
install setup:
	BIN_DIR=$(BINDIR) ./install.sh

install-t-rex setup-t-rex:
	BIN_DIR=$(BINDIR) ./install.sh t-rex

# Take both out again; the config, history and saved keys stay.
uninstall:
	-$(BINDIR)/rex-dictate$(EXE) uninstall
	-$(BINDIR)/t-rex$(EXE) uninstall

test:
	go test ./...

vet:
	go vet ./...

# Vet for every operating system the plugins run on.
vet-all:
	for os in darwin linux windows; do GOOS=$$os CGO_ENABLED=0 go vet ./... || exit 1; done

# Binaries for other systems in dist/: t-rex for all of them, rex-dictate
# (with microphone support) for Linux and Windows.
dist:
	@mkdir -p dist
	@for p in $(TREX_TARGETS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		echo "dist/t-rex-$$os-$$arch$$ext"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch \
			go build -trimpath -ldflags='-s -w' -o dist/t-rex-$$os-$$arch$$ext ./t-rex/cmd/t-rex || exit 1; \
	done
	@for t in $(DICTATE_TARGETS); do \
		p=$${t%%:*}; z=$${t#*:}; os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		echo "dist/rex-dictate-$$os-$$arch$$ext"; \
		CGO_ENABLED=1 GOOS=$$os GOARCH=$$arch CC="$(ZIG) cc -target $$z" CXX="$(ZIG) c++ -target $$z" \
			go build -trimpath -ldflags='-s -w' -o dist/rex-dictate-$$os-$$arch$$ext ./dictation/cmd/rex-dictate || exit 1; \
	done

clean:
	rm -rf bin dist
