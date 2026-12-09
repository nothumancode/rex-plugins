{
  description = "Zed in a Kitty-graphics Rex terminal pane";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  inputs.desktui = {
    url = "github:mishushakov/desktui/29b4d26a6d240494041a240f5069175a4c0eaa42";
    flake = false;
  };

  outputs = { nixpkgs, desktui, ... }:
    let
      eachSystem = nixpkgs.lib.genAttrs [ "x86_64-linux" "aarch64-linux" ];
      build = system:
        let
          pkgs = nixpkgs.legacyPackages.${system};
          viewer = pkgs.rustPlatform.buildRustPackage {
            pname = "rex-zed-desktui";
            version = "0.4.0";
            src = desktui;
            cargoLock.lockFile = "${desktui}/Cargo.lock";
            patches = [ ./desktui.patch ./rendering.patch ./cell-size.patch ];
            postPatch = ''
              cp ${./scroll_plane.rs} src/render/scroll_plane.rs
              cd "$cargoDepsCopy/crossterm-0.29.0"
              sed -i 's/\r$//' src/event.rs src/event/sys/unix/parse.rs
              patch -p1 < ${./crossterm-resize.patch}
              cd -
            '';
            cargoTestFlags = [ "--bin" "desktui" ];
          };
          plugins = pkgs.runCommand "rex-zed-portals" {} ''
            mkdir -p "$out/share/xdg-desktop-portal" "$out/share/dbus-1/services"
            # A private bus needs its own Secret Service and unlock dialog.
            cat > "$out/share/dbus-1/services/org.freedesktop.secrets.service" <<'SERVICE'
            [D-BUS Service]
            Name=org.freedesktop.secrets
            Exec=${pkgs.writeShellScript "rex-zed-keyring" ''
              export XDG_DATA_HOME="$REX_ZED_KEYRING_DATA"
              exec ${pkgs.gnome-keyring}/bin/gnome-keyring-daemon --foreground --components=secrets
            ''}
            SERVICE
            ln -s ${pkgs.gcr_3}/share/dbus-1/services/org.gnome.keyring.* "$out/share/dbus-1/services/"

            ln -s ${pkgs.xdg-desktop-portal-gtk}/share/xdg-desktop-portal/portals "$out/share/xdg-desktop-portal/portals"
            printf '[preferred]\ndefault=gtk\n' > "$out/share/xdg-desktop-portal/rex-zed-portals.conf"
          '';
          rex-zed = pkgs.stdenvNoCC.mkDerivation {
            pname = "rex-zed";
            version = "0.2.1";
            src = pkgs.lib.fileset.toSource {
              root = ./.;
              fileset = pkgs.lib.fileset.unions [ ./launcher.py ./openbox.xml ./rex-zed.lua ];
            };
            nativeBuildInputs = [ pkgs.makeWrapper ];
            dontBuild = true;
            installPhase = ''
              install -Dm644 launcher.py "$out/libexec/rex-zed/launcher.py"
              install -Dm644 openbox.xml "$out/libexec/rex-zed/openbox.xml"
              install -Dm644 rex-zed.lua "$out/share/rex/rex-zed.lua"
              makeWrapper ${pkgs.python3}/bin/python "$out/bin/rex-zed" \
                --add-flags "$out/libexec/rex-zed/launcher.py" \
                --set REX_ZED_VERSION "$version" \
                --set REX_ZED_EDITOR ${pkgs.zed-editor}/libexec/zed-editor \
                --set REX_ZED_LAVAPIPE ${pkgs.mesa}/share/vulkan/icd.d/lvp_icd.${pkgs.stdenv.hostPlatform.uname.processor}.json \
                --set REX_ZED_DATA_DIRS ${plugins}/share:${pkgs.xdg-desktop-portal-gtk}/share:${pkgs.xdg-desktop-portal}/share:${pkgs.dconf}/share:${pkgs.gsettings-desktop-schemas}/share/gsettings-schemas/${pkgs.gsettings-desktop-schemas.name} \
                --prefix PATH : ${pkgs.lib.makeBinPath [ viewer pkgs.tigervnc pkgs.openbox pkgs.dbus pkgs.xprop pkgs.xdg-utils pkgs.zed-editor ]}
            '';
            meta.mainProgram = "rex-zed";
          };
        in { inherit pkgs viewer rex-zed; };
    in {
      packages = eachSystem (s: let b = build s; in { inherit (b) rex-zed; default = b.rex-zed; });
      devShells = eachSystem (s: let b = build s; in {
        default = b.pkgs.mkShell {
          packages = [ b.rex-zed b.viewer ] ++ (with b.pkgs; [
            python3 xdotool xwininfo xprop xrandr wmctrl xclip lua5_1
          ]);
        };
      });
      checks = eachSystem (s: { package = (build s).rex-zed; viewer = (build s).viewer; });
    };
}
