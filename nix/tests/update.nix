self:
{ pkgs, ... }:

let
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
    environment.systemPackages = [ pkgs.gitMinimal ];
    services.ranka = {
      enable = true;
      keyFile = "/etc/ranka-key";
      heartbeatInterval = "1s";
      flake = "git+file:///root/fleet.git?ref=main";
      nodes = {
        ada = {
          address = "ada:7265";
          publicKey = "ursgmCnjVTB3iR62TFYVH58ZrHsbYIXjB5brRSkugwU=";
          roles = [ "builder" ];
        };
        machado = {
          address = "machado:7265";
          publicKey = "jJZs/lEciyDu3AZKiQZmlRlzbkGWTlSAQr6dADaTZn8=";
          roles = [ "depot" ];
        };
        grace = {
          address = "grace:7265";
          publicKey = "8wlBR0QDJ0X4ymTprF7VhTrmw/efMU2w7TxBsSEBj+E=";
        };
      };
    };
  };
in
pkgs.testers.runNixOSTest {
  name = "ranka-update";

  nodes = {
    ada = {
      imports = [ (machine "MC4CAQAwBQYDK2VwBCIEIKmx8UumoyTvQZ5vw6LRWD602NG1Iqx26K2oyyxBfwsa") ];
      services.ranka.openFirewall = true;
      virtualisation.writableStore = true;
    };
    # Its firewall stays closed, so the builder can only reach it because
    # machado, whose id is the lowest, is the one that dials.
    machado = {
      imports = [ (machine "MC4CAQAwBQYDK2VwBCIEIGk+yGtFx5Be7ft5Abxe8cS32nGB09e+fXTrt5gVLZ/j") ];
      virtualisation.writableStore = true;
      # Stands for the password someone would type in polkit's window.
      security.polkit = {
        enable = true;
        enablePkexecWrapper = true;
        extraConfig = ''
          polkit.addRule(function(action, subject) {
            if (action.id == "org.freedesktop.policykit.exec" && subject.user == "capitu") {
              return polkit.Result.YES;
            }
          });
        '';
      };
      users.users.capitu.isNormalUser = true;
    };
    # Is off while the builder is on, and on while it is off, as a laptop may
    # be, so it gets its systems from machado, the depot.
    grace = {
      imports = [ (machine "MC4CAQAwBQYDK2VwBCIEIALkIychEGVjD/qc/ZFmkd69IxC4COz/sqUWLSMs88++") ];
      services.ranka.openFirewall = true;
      virtualisation.writableStore = true;
    };
  };

  testScript = ''
    start_all()
    ada.succeed(
        "mkdir --parents /root/motto",
        "cp --recursive --no-preserve=mode ${fleet} /root/fleet",
        "chmod +x /root/fleet/tools/busybox",
        "git -C /root/fleet init --quiet --initial-branch main",
        "git -C /root/fleet add .",
        "git -C /root/fleet -c user.name=Machado -c user.email=machado@localhost commit --quiet --message Fleet",
        "git clone --quiet --bare /root/fleet /root/fleet.git",
        "echo '{ outputs = _: { text = \"one\"; }; }' > /root/motto/flake.nix",
    )
    for machine in (ada, machado, grace):
        machine.wait_until_succeeds("journalctl --unit ranka | grep 'A node joined'", timeout=60)

    ada.succeed("ranka status | grep 'machado .* unknown'")
    ada.fail("timeout 3 bash -c '< /dev/tcp/machado/7265'")
    machado.fail("runuser --user nobody -- ranka update")
    machado.fail("runuser --user nobody -- /run/wrappers/bin/pkexec --disable-internal-agent ranka update")
    machado.succeed("runuser --user capitu -- /run/wrappers/bin/pkexec ranka update")

    for name, machine in (("ada", ada), ("machado", machado), ("grace", grace)):
        machine.wait_until_succeeds("test -e /switched", timeout=120)
        machine.succeed(f"grep '^{name} one$' /nix/var/nix/profiles/system/motto")
        machine.wait_for_unit("ranka.service")
    ada.succeed("test ! -e /var/lib/ranka/flake.lock")
    ada.succeed("test $(git -C /root/fleet.git rev-list --count main) = 2")
    for machine in (machado, grace):
        machine.succeed("nix --extra-experimental-features nix-command path-info --sigs $(readlink -f /nix/var/nix/profiles/system) | grep ranka-ada:")
    for machine in (ada, machado, grace):
        machine.wait_until_succeeds("test $(ranka status | grep --count '✓ updated') = 3", timeout=60)

    ada.succeed("echo '{ outputs = _: { text = \"two\"; }; }' > /root/motto/flake.nix")
    ada.wait_until_succeeds(
        "test $(journalctl --unit ranka --output cat | grep --count 'A node joined') -ge 4", timeout=60
    )
    ada.succeed("systemctl show --property TimersCalendar ranka-update.timer | grep '\\*-\\*-\\* 00:00:00'")
    machado.fail("systemctl cat ranka-update.timer")
    ada.succeed("systemctl start ranka-update.service")
    for name, machine in (("ada", ada), ("machado", machado), ("grace", grace)):
        machine.wait_until_succeeds(f"grep '^{name} two$' /nix/var/nix/profiles/system/motto", timeout=120)
    ada.succeed("test ! -e /var/lib/ranka/flake.lock")
    ada.succeed("test \"$(git -C /root/fleet.git log --format=%an main)\" = \"$(printf 'ranka\\nranka\\nMachado')\"")

    for machine in (ada, machado, grace):
        machine.wait_until_succeeds("test $(ranka status | grep --count '✓ updated') = 3", timeout=60)
        machine.wait_until_fails("systemctl is-active ranka-switch.service", timeout=60)
    ada.succeed(
        "echo '{ outputs = _: { text = \"unlocked\"; }; }' > /root/motto/flake.nix",
        "git -C /root/fleet pull --quiet /root/fleet.git main",
        "sed --in-place 's/motto.text}/& published/' /root/fleet/flake.nix",
        "git -C /root/fleet -c user.name=Machado -c user.email=machado@localhost commit --quiet --all --message Publish",
        "git -C /root/fleet push --quiet /root/fleet.git HEAD:main",
    )
    ada.succeed("git -C /root/fleet.git show main~2:flake.lock > /var/lib/ranka/flake.lock")
    machado.succeed("ranka publish")
    for name, machine in (("ada", ada), ("machado", machado), ("grace", grace)):
        machine.wait_until_succeeds(f"grep '^{name} two published$' /nix/var/nix/profiles/system/motto", timeout=120)
    ada.succeed("journalctl --unit ranka | grep 'Ignored the lock of the last update'")
    ada.succeed("test \"$(git -C /root/fleet.git log -1 --format=%s main)\" = Publish")
    for machine in (ada, machado, grace):
        machine.wait_until_succeeds("test $(ranka status | grep --count '✓ updated') = 3", timeout=60)
        machine.wait_until_fails("systemctl is-active ranka-switch.service", timeout=60)

    grace.systemctl("stop ranka.service")
    ada.succeed("echo '{ outputs = _: { text = \"three\"; }; }' > /root/motto/flake.nix")
    ada.wait_until_succeeds("ranka update", timeout=60)
    for name, machine in (("ada", ada), ("machado", machado)):
        machine.wait_until_succeeds(f"grep '^{name} three' /nix/var/nix/profiles/system/motto", timeout=120)
    machado.wait_until_succeeds("test -L /nix/var/nix/gcroots/ranka/grace", timeout=60)

    ada.systemctl("stop ranka.service")
    grace.systemctl("start ranka.service")
    grace.wait_until_succeeds("grep '^grace three' /nix/var/nix/profiles/system/motto", timeout=120)
    machado.succeed("journalctl --unit ranka | grep 'A node is behind'")
  '';
}
