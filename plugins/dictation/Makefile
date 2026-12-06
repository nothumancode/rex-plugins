# rex-dictate: build, test and vet it, or build it for other machines.
#
# Every plugin's Makefile has the targets build, test, vet, vet-all, dist and
# clean; the repository's Makefile runs them for all plugins, with BIN and
# DIST at the top of the repository. rex-dictate builds on t-rex, the module
# in ../t-rex (go.mod's replace, or the repository's go.work).
BIN ?= bin
DIST ?= dist
EXE := $(if $(filter Windows_NT,$(OS)),.exe,)

# Cross-compiling rex-dictate for Windows needs a C compiler for each
# target, for the microphone code (miniaudio, through cgo). zig provides
# them: `mise use zig`.
ZIG ?= zig
# The release workflow adds -X main.build=release.
LDFLAGS ?= -s -w
TARGETS := windows/amd64:x86_64-windows-gnu windows/arm64:aarch64-windows-gnu
LINUX := linux/amd64 linux/arm64

.PHONY: build install setup uninstall test vet vet-all dist dist-darwin clean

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

# rex-dictate for Linux and Windows, and the t-rex it installs beside it for
# every system, all in $(DIST). On Windows it has microphone support. On
# Linux it is static and has none, so it runs on any Linux, NixOS and Alpine
# included: a Linux machine is a server to Rex, reached from Rex for Mac or
# Windows (which record on that computer) or Rex for iOS (which hears you
# on the phone). install.sh, run on a Linux machine with a C compiler,
# builds it with the microphone.
dist:
	@mkdir -p $(DIST)
	@for p in $(LINUX); do \
		os=$${p%/*}; arch=$${p#*/}; \
		echo "$(DIST)/rex-dictate-$$os-$$arch"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch \
			go build -trimpath -ldflags='$(LDFLAGS)' -o $(DIST)/rex-dictate-$$os-$$arch ./cmd/rex-dictate || exit 1; \
	done
	@for t in $(TARGETS); do \
		p=$${t%%:*}; z=$${t#*:}; os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		echo "$(DIST)/rex-dictate-$$os-$$arch$$ext"; \
		CGO_ENABLED=1 GOOS=$$os GOARCH=$$arch CC="$(ZIG) cc -target $$z" CXX="$(ZIG) c++ -target $$z" \
			go build -trimpath -ldflags='$(LDFLAGS)' -o $(DIST)/rex-dictate-$$os-$$arch$$ext ./cmd/rex-dictate || exit 1; \
	done
	@$(MAKE) --no-print-directory -C ../t-rex dist DIST=$(abspath $(DIST)) LDFLAGS='$(LDFLAGS)'

# rex-dictate for macOS, arm64 and amd64, with microphone support: on a Mac,
# whose clang (Xcode's command line tools) builds both. It runs on macOS 13
# and later, as Go does.
dist-darwin:
	@mkdir -p $(DIST)
	@for arch in arm64 amd64; do \
		cc=$$arch; [ $$arch = amd64 ] && cc=x86_64; \
		echo "$(DIST)/rex-dictate-darwin-$$arch"; \
		CGO_ENABLED=1 GOOS=darwin GOARCH=$$arch CC="clang -arch $$cc" MACOSX_DEPLOYMENT_TARGET=13.0 \
			go build -trimpath -ldflags='$(LDFLAGS)' -o $(DIST)/rex-dictate-darwin-$$arch ./cmd/rex-dictate || exit 1; \
	done

clean:
	rm -rf bin dist
