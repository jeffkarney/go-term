{
  description = "go-term — Cross-platform Go serial port terminal, binary inspector, and real-time data plotter";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs = { self, nixpkgs }:
    let
      supportedSystems = [
        "x86_64-linux"
        "aarch64-linux"
        "x86_64-darwin"
        "aarch64-darwin"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs supportedSystems (system:
        f {
          pkgs = import nixpkgs { inherit system; };
        });
    in
    {
      devShells = forAllSystems ({ pkgs }:
        let
          basePackages = with pkgs; [
            go
            wails
            nodejs
            pkg-config
          ] ++ pkgs.lib.optionals pkgs.stdenv.hostPlatform.isLinux [
            gtk3
            webkitgtk_4_1
            glib
            libsoup_3
          ];
          baseHook = pkgs.lib.optionalString pkgs.stdenv.hostPlatform.isLinux ''
            export GDK_BACKEND="''${GDK_BACKEND:-wayland,x11}"
            export WEBKIT_DISABLE_DMABUF_RENDERER="''${WEBKIT_DISABLE_DMABUF_RENDERER:-1}"
          '';
        in
        {
          default = pkgs.mkShell {
            packages = basePackages;
            shellHook = baseHook;
          };

          flashers = pkgs.mkShell {
            packages = basePackages ++ (with pkgs; [
              esptool
              picotool
              stm32flash
              dfu-util
              avrdude
              bossa
              stlink
              teensy-loader-cli
            ]);
            shellHook = baseHook;
          };
        });
    };
}
