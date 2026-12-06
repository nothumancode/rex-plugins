# rex-web: build, test and vet it, or build it for other machines.
#
# Every plugin's Makefile has the targets build, test, vet, vet-all, dist and
# clean; the repository's Makefile runs them for all plugins, with BIN and
# DIST at the top of the repository. Releases are built by CI
# (.github/workflows/rex-web.yml), which also builds kb; `rex-web build-kb`
# builds kb here, with Rust.
BIN ?= bin
DIST ?= dist
TARGETS := Darwin-arm64:darwin/arm64 Darwin-x86_64:darwin/amd64 Linux-x86_64:linux/amd64 Linux-aarch64:linux/arm64

.PHONY: build install uninstall test vet vet-all dist clean

build:
	go build -o $(BIN)/rex-web ./cmd/rex-web

# rex-web from this source, on this machine: see README.md, From source.
install:
	go run ./cmd/rex-web install

uninstall:
	rex-web uninstall

test:
	go test ./...

vet:
	go vet ./...

# Vet for every operating system rex-web runs on (not Windows: there it
# runs in WSL).
vet-all:
	for os in darwin linux; do GOOS=$$os CGO_ENABLED=0 go vet ./... || exit 1; done

# rex-web for each kind of machine, named as the releases name them.
dist:
	@mkdir -p $(DIST)
	@for p in $(TARGETS); do \
		name=$${p%%:*}; target=$${p#*:}; \
		echo "$(DIST)/rex-web-$$name"; \
		CGO_ENABLED=0 GOOS=$${target%/*} GOARCH=$${target#*/} \
			go build -trimpath -ldflags='-s -w' -o $(DIST)/rex-web-$$name ./cmd/rex-web || exit 1; \
	done

clean:
	rm -rf bin dist
