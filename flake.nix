{
  description = "owl: control WiZ smart lights from the command line";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
  };

  outputs =
    { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin" ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
      version = "0.1.0";
    in
    {
      packages = forAllSystems (pkgs: {
        default = pkgs.buildGoModule {
          pname = "owl";
          inherit version;
          src = self;
          subPackages = [ "cmd/owl" ];
          # The module has no third-party dependencies to vendor.
          vendorHash = null;
          ldflags = [ "-s" "-w" "-X main.version=${version}" ];
          meta = {
            description = "Control WiZ smart lights over the local network";
            license = pkgs.lib.licenses.gpl3Only;
            mainProgram = "owl";
          };
        };
      });

      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShell {
          packages = [
            pkgs.go
            pkgs.gopls
            pkgs.go-tools # staticcheck
            pkgs.gnumake
          ];
        };
      });
    };
}
