# rex-doppler: lint it, and test install.sh.
#
# Every plugin's Makefile has the targets build, test, vet, vet-all, dist and
# clean; the repository's Makefile runs them for all plugins, with BIN and
# DIST at the top of the repository. rex-doppler is one Lua file and its
# installer, so build, dist and clean have nothing to do.
BIN ?= bin
DIST ?= dist

.PHONY: build install setup uninstall test vet vet-all dist clean

build dist clean:
	@:

# Put doppler.lua beside this host's Rex init.lua and load it. See README.md.
install setup:
	sh install.sh

# Take it out again; the token and the project choice stay.
uninstall:
	sh install.sh --uninstall

# install.sh here and on a second, throwaway Rex server (test/install-test.sh).
# It needs Linux and rex; elsewhere it says so and passes.
test:
	@if [ "$$(uname -s)" = Linux ] && command -v rex >/dev/null 2>&1; then \
		sh test/install-test.sh; \
	else \
		echo "rex-doppler: test/install-test.sh needs Linux with rex installed; skipped"; \
	fi

# shellcheck on install.sh, the part of it that runs on a host (between
# onhost() and ONHOST_END) and the test, then a parse by dash, as CI does.
# One script for every system, so vet-all is vet.
vet vet-all:
	shellcheck -s sh install.sh test/install-test.sh
	@t=$$(mktemp) && \
		sed -n '/^onhost() {/,/^ONHOST_END$$/p' install.sh | sed '1,2d;$$d' >"$$t" && \
		shellcheck -s sh "$$t"; s=$$?; rm -f "$$t"; exit $$s
	dash -n install.sh
