# Nix environment and package

The dev environment is a Nix flake (`flake.nix`, loaded through direnv `use flake`). Its `default` shell provides `go_1_27`, `gopls`, `gotools`, `go-tools` and `nixfmt`; the `ci` shell brings only Go, what `go test` needs in CI. The package lives in `nix/packages/ranka` (`.#ranka`, also the default): a static binary (`CGO_ENABLED=0`) built with `buildGo127Module`, whose `version` attribute reaches `main.version` through `-ldflags`. It is `dev` everywhere but on release tags (see the `release` skill, `.agents/skills/release/SKILL.md`), which rewrite that exact line; keep it as `  version = "dev";`. `vendorHash` is `null` because the dependencies are committed in `vendor/`, as in lum; run `go mod tidy && go mod vendor` after changing one.

`flake.lock` pins `nixpkgs` (unstable) and `flake-utils`. Update it with `nix flake update`, and check `nix build .#ranka` and `nix flake check` before committing it. Format every Nix file with `nixfmt`.
