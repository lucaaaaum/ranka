{
  description = "ranka, the cascading NixOS fleet updater";

  inputs = {
    nixpkgs.url = "github:nixos/nixpkgs?ref=nixpkgs-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs =
    {
      self,
      nixpkgs,
      flake-utils,
    }:
    flake-utils.lib.eachDefaultSystem (
      system:
      let
        pkgs = import nixpkgs {
          inherit system;
        };
        shellPackages = with pkgs; [
          go_1_27
          gopls
          gotools
          go-tools
          golangci-lint
          nixfmt
        ];
      in
      {
        packages = rec {
          ranka = pkgs.callPackage ./nix/packages/ranka/default.nix { src = self; };
          default = ranka;
        };
        checks = pkgs.lib.optionalAttrs pkgs.stdenv.hostPlatform.isLinux {
          nixos-module = import ./nix/tests/ranka.nix self { inherit pkgs; };
          update = import ./nix/tests/update.nix self { inherit pkgs; };
        };
        devShells = {
          default = pkgs.mkShell {
            buildInputs = shellPackages;
          };
          # Only what `go test` needs, so CI doesn't build or fetch the rest.
          ci = pkgs.mkShell {
            buildInputs = [ pkgs.go_1_27 ];
          };
          # What .github/scripts/lint.sh runs, and nothing else.
          lint = pkgs.mkShell {
            buildInputs = with pkgs; [
              go_1_27
              golangci-lint
              nixfmt
            ];
          };
        };
      }
    )
    // {
      nixosModules = rec {
        ranka = import ./nix/modules/ranka.nix self;
        default = ranka;
      };
    };
}
