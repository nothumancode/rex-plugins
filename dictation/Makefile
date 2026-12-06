# rex-dictate is built from the repository's Go module, together with t-rex,
# which it builds on: these targets run the Makefile one folder up.
.PHONY: build install setup test vet vet-all dist clean
build install setup test vet vet-all dist clean:
	$(MAKE) -C .. $@
