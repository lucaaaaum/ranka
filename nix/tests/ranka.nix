self:
{ pkgs, ... }:

let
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
    services.ranka = {
      enable = true;
      keyFile = "/etc/ranka-key";
      openFirewall = true;
      heartbeatInterval = "1s";
      nodes = {
        ada = {
          address = "ada:7265";
          publicKey = "jJZs/lEciyDu3AZKiQZmlRlzbkGWTlSAQr6dADaTZn8=";
        };
        machado = {
          address = "machado:7265";
          publicKey = "ursgmCnjVTB3iR62TFYVH58ZrHsbYIXjB5brRSkugwU=";
        };
        grace = {
          address = "grace:7265";
          publicKey = "HvNRW9R17X3hb2ZFdbf8qRZkIPVP/wjX2swHD5ngETQ=";
        };
      };
    };
  };
in
pkgs.testers.runNixOSTest {
  name = "ranka";

  nodes = {
    ada = machine "MC4CAQAwBQYDK2VwBCIEIGk+yGtFx5Be7ft5Abxe8cS32nGB09e+fXTrt5gVLZ/j";
    machado = machine "MC4CAQAwBQYDK2VwBCIEIKmx8UumoyTvQZ5vw6LRWD602NG1Iqx26K2oyyxBfwsa";
    grace = {
      imports = [ (machine "MC4CAQAwBQYDK2VwBCIEIGf+AsiX4T1MEtJVHQkOBFa+lykXRf9zXJKD4ISF0AQ9") ];
      services.ranka.systemd.enable = false;
    };
  };

  testScript = ''
    def logs(machine, text, times=1):
        machine.wait_until_succeeds(
            f"test $(journalctl --unit ranka --output cat | grep --count '{text}') -ge {times}", timeout=60
        )

    start_all()
    for machine in (ada, machado):
        machine.wait_for_unit("ranka.service")
        logs(machine, "A node joined")

    ada.succeed("ranka status | grep 'machado .* connected'")
    ada.succeed("ranka status | sed --quiet 7p | tee /dev/stderr | grep 'ada .* this node'")
    ada.fail("su nobody -s /bin/sh -c 'ranka status'")

    machado.systemctl("stop ranka.service")
    logs(ada, "A node left")
    ada.succeed("ranka status | grep 'machado .* disconnected'")
    machado.fail("ranka status")

    machado.systemctl("start ranka.service")
    logs(ada, "A node joined", times=2)

    machado.crash()
    logs(ada, "A node left", times=2)

    grace.wait_for_unit("multi-user.target")
    grace.fail("systemctl cat ranka.service")
    grace.execute("ranka node >&2 &")
    logs(ada, "A node joined node=grace")
    print(ada.succeed("ranka status"))
    ada.succeed("ranka status | grep 'Connected to 1 other node, 1 disconnected'")
    grace.succeed("ranka status | grep 'ada .* connected'")

    ada.wait_until_succeeds("ranka nodes grace list | grep 'ada .*ada:7265'", timeout=60)
    ada.succeed("ranka nodes list | grep 'grace .*1 node .*machado'")
    ada.succeed("ranka nodes list | grep 'machado .*unknown'")
    ada.fail("ranka nodes capitu list")
    print(ada.succeed("ranka nodes list; ranka nodes grace list"))
  '';
}
