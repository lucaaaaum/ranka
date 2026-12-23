self:
{ pkgs, ... }:

let
  sshKeys = import "${pkgs.path}/nixos/tests/ssh-keys.nix" pkgs;

  # Its systems only pretend to be NixOS ones, since a real one is too much to
  # build without a network. They restart ranka, as a real switch may.
  fleet = pkgs.runCommand "fleet" { } ''
    mkdir --parents $out/tools
    cp ${pkgs.pkgsStatic.busybox}/bin/busybox $out/tools/busybox
    substitute ${./update-flake.nix} $out/flake.nix --subst-var-by system ${pkgs.stdenv.hostPlatform.system}
    cp ${./update-switch.sh} $out/switch.sh
  '';

  machine = privateKey: {
    imports = [ self.nixosModules.ranka ];
    # Only a test may keep a private key in the Nix store.
    environment.etc."ranka-key" = {
      mode = "0400";
      text = ''
        -----BEGIN PRIVATE KEY-----
        ${privateKey}
        -----END PRIVATE KEY-----
      '';
    };
    # There is no network to wait for a cache on.
    nix.settings.substituters = pkgs.lib.mkForce [ ];
    services.openssh.enable = true;
    users.users.root.openssh.authorizedKeys.keys = [ sshKeys.snakeOilPublicKey ];
    programs.ssh.extraConfig = "StrictHostKeyChecking accept-new";
    services.ranka = {
      enable = true;
      keyFile = "/etc/ranka-key";
      openFirewall = true;
      heartbeatInterval = "1s";
      flake = "path:/root/fleet";
      nodes = {
        ada = {
          address = "ada:7265";
          publicKey = "jJZs/lEciyDu3AZKiQZmlRlzbkGWTlSAQr6dADaTZn8=";
          roles = [ "builder" ];
        };
        machado = {
          address = "machado:7265";
          publicKey = "ursgmCnjVTB3iR62TFYVH58ZrHsbYIXjB5brRSkugwU=";
        };
      };
    };
  };
in
pkgs.testers.runNixOSTest {
  name = "ranka-update";

  nodes = {
    ada = {
      imports = [ (machine "MC4CAQAwBQYDK2VwBCIEIGk+yGtFx5Be7ft5Abxe8cS32nGB09e+fXTrt5gVLZ/j") ];
      virtualisation.writableStore = true;
    };
    machado = {
      imports = [ (machine "MC4CAQAwBQYDK2VwBCIEIKmx8UumoyTvQZ5vw6LRWD602NG1Iqx26K2oyyxBfwsa") ];
      virtualisation.writableStore = true;
    };
  };

  testScript = ''
    start_all()
    ada.succeed(
        "mkdir --parents /root/.ssh /root/motto",
        "install --mode 600 ${sshKeys.snakeOilPrivateKey} /root/.ssh/id_ecdsa",
        "cp --recursive --no-preserve=mode ${fleet} /root/fleet",
        "chmod +x /root/fleet/tools/busybox",
        "echo '{ outputs = _: { text = \"one\"; }; }' > /root/motto/flake.nix",
    )
    for machine in (ada, machado):
        machine.wait_for_unit("sshd.service")
        machine.wait_until_succeeds("journalctl --unit ranka | grep 'A node joined'", timeout=60)

    machado.fail("runuser --user nobody -- ranka update")
    machado.succeed("ranka update")

    for name, machine in (("ada", ada), ("machado", machado)):
        machine.wait_until_succeeds("test -e /switched", timeout=120)
        machine.succeed(f"grep '^{name} one$' /nix/var/nix/profiles/system/motto")
        machine.wait_for_unit("ranka.service")
    ada.succeed("test -e /var/lib/ranka/flake.lock")
    ada.fail("test -e /root/fleet/flake.lock")

    ada.succeed("echo '{ outputs = _: { text = \"two\"; }; }' > /root/motto/flake.nix")
    ada.wait_until_succeeds(
        "test $(journalctl --unit ranka --output cat | grep --count 'A node joined') -ge 2", timeout=60
    )
    ada.succeed("systemctl show --property TimersCalendar ranka-update.timer | grep '\\*-\\*-\\* 00:00:00'")
    machado.fail("systemctl cat ranka-update.timer")
    ada.succeed("systemctl start ranka-update.service")
    for name, machine in (("ada", ada), ("machado", machado)):
        machine.wait_until_succeeds(f"grep '^{name} two$' /nix/var/nix/profiles/system/motto", timeout=120)
  '';
}
