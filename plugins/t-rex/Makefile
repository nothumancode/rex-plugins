# t-rex: build, test and vet it, or build it for other machines.
#
# Every plugin's Makefile has the targets build, test, vet, vet-all, dist and
# clean; the repository's Makefile runs them for all plugins, with BIN and
# DIST at the top of the repository.
BIN ?= bin
DIST ?= dist
EXE := $(if $(filter Windows_NT,$(OS)),.exe,)
# The release workflow adds -X main.build=release.
LDFLAGS ?= -s -w
TARGETS := darwin/arm64 darwin/amd64 linux/amd64 linux/arm64 windows/amd64 windows/arm64

.PHONY: build install setup uninstall test vet vet-all dist clean

build:
	go build -o $(BIN)/t-rex$(EXE) ./cmd/t-rex

# Build t-rex, copy it into ~/.local/bin and add its Rex actions, the shell
# hook, the pi extension and a config. See install.sh at the top.
install setup:
	../../install.sh t-rex

uninstall:
	t-rex$(EXE) uninstall

test:
	go test ./...

vet:
	go vet ./...

# Vet for every operating system t-rex runs on.
vet-all:
	for os in darwin linux windows; do GOOS=$$os CGO_ENABLED=0 go vet ./... || exit 1; done

# t-rex for macOS, Linux and Windows, amd64 and arm64: pure Go, so no C
# compiler is needed.
dist:
	@mkdir -p $(DIST)
	@for p in $(TARGETS); do \
		os=$${p%/*}; arch=$${p#*/}; ext=; [ $$os = windows ] && ext=.exe; \
		echo "$(DIST)/t-rex-$$os-$$arch$$ext"; \
		CGO_ENABLED=0 GOOS=$$os GOARCH=$$arch \
			go build -trimpath -ldflags='$(LDFLAGS)' -o $(DIST)/t-rex-$$os-$$arch$$ext ./cmd/t-rex || exit 1; \
	done

clean:
	rm -rf bin dist
