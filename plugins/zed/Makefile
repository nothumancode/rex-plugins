.PHONY: build test smoke
build:
	nix build 'path:.'

test:
	nix flake check 'path:.'

smoke:
	nix develop 'path:.' -c python smoke.py
