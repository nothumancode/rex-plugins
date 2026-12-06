# The Rex plugins, one folder each in plugins/; the Go ones are joined by go.work.
#
# Each plugin's Makefile has the targets build, test, vet, vet-all, dist and
# clean; these run them for every plugin, with the programs in bin/ and
# dist/ here. `make -C plugins/t-rex test` runs one plugin's.
PLUGINS := web t-rex dictation doppler
PREFIX ?= $(HOME)/.local
BINDIR := $(PREFIX)/bin
EXE := $(if $(filter Windows_NT,$(OS)),.exe,)

.PHONY: build test vet vet-all fmt dist clean install setup install-t-rex setup-t-rex uninstall

build test vet vet-all dist:
	@for p in $(PLUGINS); do \
		echo "== $$p: $@"; \
		$(MAKE) --no-print-directory -C plugins/$$p $@ BIN=$(CURDIR)/bin DIST=$(CURDIR)/dist || exit 1; \
	done

# gofmt, as CI checks it.
fmt:
	gofmt -l -w plugins

clean:
	rm -rf bin dist
	@for p in $(PLUGINS); do $(MAKE) --no-print-directory -C plugins/$$p clean; done

# t-rex and rex-dictate on this machine, or t-rex alone: build them, copy
# them into $(BINDIR), add their Rex actions and shortcuts, the shell hook,
# the pi extension and a config, and reload Rex. See install.sh. rex-web
# installs from its release: see plugins/web/README.md.
install setup:
	BIN_DIR=$(BINDIR) ./install.sh

install-t-rex setup-t-rex:
	BIN_DIR=$(BINDIR) ./install.sh t-rex

# Take t-rex and rex-dictate out again; the config, history and saved keys
# stay.
uninstall:
	-$(BINDIR)/rex-dictate$(EXE) uninstall
	-$(BINDIR)/t-rex$(EXE) uninstall
