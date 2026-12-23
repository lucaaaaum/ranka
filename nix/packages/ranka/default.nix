{
  buildGo127Module,
  src,
  ...
}:
buildGo127Module rec {
  pname = "ranka";
  version = "0.1.0";
  inherit src;
  vendorHash = null;
  subPackages = [ "cmd/ranka" ];
  # Static, so the binary attached to each GitHub release runs outside Nix.
  env.CGO_ENABLED = 0;
  ldflags = [ "-X main.version=${version}" ];
  meta.mainProgram = "ranka";
}
