{
  description = "Rex plugins: rex-web, web pages and HTML in Rex panes";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    # kb's source, at the commit rex-web's patches are made for (kbCommit in
    # plugins/web/cmd/rex-web/kbbuild.go).
    kittybrowser = {
      url = "github:graiz/KittyBrowser/3e850d440df76afb804d0d20acbe8e5fa16dedee";
      flake = false;
    };
  };

  outputs = { self, nixpkgs, kittybrowser }:
    let
      lib = nixpkgs.lib;
      systems = [ "x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin" ];
      forAll = f: lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
      version = lib.removeSuffix "\n" (builtins.readFile ./plugins/web/VERSION);
      packagesFor = pkgs: rec {
        # kb (KittyBrowser) with rex-web's patches: the ⋮ menu items.
        kb = pkgs.rustPlatform.buildRustPackage {
          pname = "kb";
          version = "0.3.0-rex-web";
          src = kittybrowser;
          # In name order, as rex-web build-kb applies them.
          patches = map (n: ./plugins/web/kb-patches + "/${n}")
            (builtins.filter (lib.hasSuffix ".patch")
              (builtins.attrNames (builtins.readDir ./plugins/web/kb-patches)));
          cargoLock.lockFile = "${kittybrowser}/Cargo.lock";
          doCheck = false; # its tests drive Chrome
          meta = {
            description = "KittyBrowser with rex-web's patches";
            homepage = "https://github.com/graiz/KittyBrowser";
            license = lib.licenses.mit;
            mainProgram = "kb";
          };
        };

        # rex-web, which uses the kb above (engine.BundledKB) and, on Linux,
        # nixpkgs' Chromium.
        rex-web = pkgs.buildGoModule {
          pname = "rex-web";
          inherit version;
          src = ./plugins/web; # its own Go module: the go.work above is not part of the build
          vendorHash = null; # no dependencies
          subPackages = [ "cmd/rex-web" ];
          env.CGO_ENABLED = "0";
          ldflags = [
            "-s"
            "-w"
            "-X main.build=nix"
            "-X rex-plugins/web/internal/engine.BundledKB=${kb}/bin/kb"
          ]
          # kb draws nothing without a browser, and NixOS has one only if its
          # configuration adds one: on Linux rex-web brings Chromium, used when
          # no other browser is on PATH (browser.NixChromium).
          ++ pkgs.lib.optional pkgs.stdenv.hostPlatform.isLinux
            "-X rex-plugins/web/internal/browser.NixChromium=${pkgs.chromium}/bin/chromium";
          doCheck = false; # CI runs the tests (.github/workflows/rex-web.yml)
          meta = {
            description = "Web pages and HTML in Rex panes";
            homepage = "https://github.com/nothumancode/rex-plugins/tree/main/plugins/web";
            mainProgram = "rex-web";
          };
        };

        default = rex-web;
      };
    in
    {
      packages = forAll packagesFor;

      # For a NixOS or Home Manager configuration: pkgs.rex-web.
      overlays.default = final: prev: {
        inherit (packagesFor final) rex-web;
      };
    };
}
