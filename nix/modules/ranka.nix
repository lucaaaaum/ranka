self:
{
  config,
  lib,
  pkgs,
  ...
}:

let
  inherit (lib)
    mkEnableOption
    mkIf
    mkOption
    types
    ;

  cfg = config.services.ranka;
  description = "ranka, the cascading NixOS fleet updater";
  port = lib.toInt (lib.last (lib.splitString ":" cfg.listen));

  builders = lib.attrNames (lib.filterAttrs (_: node: lib.elem "builder" node.roles) cfg.nodes);

  scheduled = cfg.systemd.enable && cfg.updateSchedule != null && lib.elem cfg.node builders;

  configFile = (pkgs.formats.toml { }).generate "ranka.toml" (
    {
      inherit (cfg) node listen socket;
      state_dir = cfg.stateDir;
      status_socket = cfg.statusSocket;
      push_lock = cfg.pushLock;
      key_file = if cfg.systemd.enable then "/run/credentials/ranka.service/key" else cfg.keyFile;
      heartbeat_interval = cfg.heartbeatInterval;
      nodes = lib.mapAttrsToList (name: node: {
        inherit name;
        inherit (node) address roles;
        public_key = node.publicKey;
      }) cfg.nodes;
    }
    // lib.optionalAttrs (cfg.flake != null) { inherit (cfg) flake; }
    // lib.optionalAttrs (cfg.statusGroup != null) { status_group = cfg.statusGroup; }
    // lib.optionalAttrs (cfg.repository != null) { inherit (cfg) repository; }
  );
in
{
  options.services.ranka = {
    enable = mkEnableOption description;

    package = mkOption {
      type = types.package;
      default = self.packages.${pkgs.stdenv.hostPlatform.system}.ranka;
      defaultText = lib.literalExpression "ranka.packages.\${pkgs.stdenv.hostPlatform.system}.ranka";
      description = ''
        The ranka package to run. The default is built with the nixpkgs ranka's
        flake pins, the one its CI tests, rather than the system's.
      '';
    };

    nodes = mkOption {
      default = { };
      description = ''
        Every node of the fleet, this machine included, each named after its
        host in `nixosConfigurations`. Declare it once, in a module every host
        imports: a node only accepts connections from the nodes it knows.
      '';
      example = {
        ada = {
          address = "ada.example.org:7265";
          publicKey = "jJZs/lEciyDu3AZKiQZmlRlzbkGWTlSAQr6dADaTZn8=";
        };
      };
      type = types.attrsOf (
        types.submodule {
          options = {
            address = mkOption {
              type = types.str;
              example = "ada.example.org:7265";
              description = "Host and port where the other nodes reach this one.";
            };
            publicKey = mkOption {
              type = types.strMatching "[A-Za-z0-9+/]{43}=";
              example = "jJZs/lEciyDu3AZKiQZmlRlzbkGWTlSAQr6dADaTZn8=";
              description = "The public key `ranka keygen` printed when it created the node's private key.";
            };
            roles = mkOption {
              type = types.listOf (
                types.enum [
                  "builder"
                  "depot"
                ]
              );
              default = [ ];
              description = ''
                What the node does besides receiving updates. The `builder`, one
                per fleet, builds every system and sends each node its own. A
                `depot`, such as a server that is always on, also gets and keeps
                the system of every node, and sends it to a node that comes back
                while the builder is off.
              '';
            };
          };
        }
      );
    };

    flake = mkOption {
      type = types.nullOr types.str;
      default = null;
      example = "github:machado/fleet";
      description = ''
        The fleet's flake, which the builder needs. It must be on a branch of a
        Git repository, which the builder fetches before every update or
        publication.
      '';
    };

    pushLock = mkOption {
      type = types.bool;
      default = true;
      description = ''
        Whether the builder commits the updated `flake.lock` and pushes it to
        the flake's repository, once every system is built. root on the builder
        must be able to push to it. Without it, the updated lock stays in
        {option}`services.ranka.stateDir`.
      '';
    };

    repository = mkOption {
      type = types.nullOr types.str;
      default = null;
      example = "https://example.org/machado/fleet.git";
      description = ''
        Another Git URL for the repository of {option}`services.ranka.flake`, to
        fetch it and push its lock. By default it comes from the flake:
        `github:machado/fleet` gives `git@github.com:machado/fleet.git`.
      '';
    };

    node = mkOption {
      type = types.str;
      default = config.networking.hostName;
      defaultText = lib.literalExpression "config.networking.hostName";
      description = "Which of {option}`services.ranka.nodes` this machine is.";
    };

    keyFile = mkOption {
      type = types.externalPath;
      example = lib.literalExpression "config.sops.secrets.ranka.path";
      description = ''
        File holding this node's private key, as `ranka keygen` writes it, such
        as a sops-nix secret. systemd hands it to ranka as a credential, so it
        may stay readable by root alone; without
        {option}`services.ranka.systemd.enable`, ranka reads it
        itself. It can't be in the Nix store, which anyone on the
        machine can read.
      '';
    };

    systemd.enable = mkOption {
      type = types.bool;
      default = true;
      description = ''
        Whether to run `ranka node` as a systemd service. Without it, the
        module only installs ranka and writes its configuration, with no update on
        a schedule, and running
        `ranka node`, as root, is up to you. It needs Nix and Git in
        its PATH.
      '';
    };

    listen = mkOption {
      type = types.strMatching ".*:[0-9]+";
      default = ":7265";
      description = "Address and port ranka listens on.";
    };

    openFirewall = mkOption {
      type = types.bool;
      default = false;
      description = ''
        Whether to open the port ranka listens on. Of two nodes, only one
        connects to the other, so every node must be reachable.
      '';
    };

    updateSchedule = mkOption {
      type = types.nullOr types.str;
      default = "daily";
      example = "Mon 04:00";
      description = ''
        When the fleet updates on its own, as a systemd calendar event (see
        {manpage}`systemd.time(7)`), or `null` for never. Only the builder's
        timer starts updates, so the fleet gets one each time. A time missed
        while the builder was off is made up for when it boots.
      '';
    };

    stateDir = mkOption {
      type = types.str;
      default = "/var/lib/ranka";
      description = "Directory where the builder keeps the updated lock and a clone of the flake's repository.";
    };

    socket = mkOption {
      type = types.str;
      default = "/run/ranka/ranka.sock";
      description = "Socket through which `ranka update` and `ranka publish` reach this machine's node.";
    };

    statusSocket = mkOption {
      type = types.str;
      default = "/run/ranka-status.sock";
      description = ''
        Socket that gives the state of the fleet to any program of this machine
        that connects, as a line of JSON, at once and at every change. It takes
        no orders.
      '';
    };

    statusGroup = mkOption {
      type = types.nullOr types.str;
      default = null;
      example = "wheel";
      description = "Group whose users may read {option}`services.ranka.statusSocket`, or `null` for root alone.";
    };

    heartbeatInterval = mkOption {
      type = types.str;
      default = "15s";
      description = ''
        How often the nodes tell each other they are there, as a Go duration of
        at least `1s`. It must be the same in the whole fleet.
      '';
    };
  };

  config = mkIf cfg.enable {
    assertions = [
      {
        assertion = cfg.nodes ? ${cfg.node};
        message = "services.ranka.nodes does not declare this machine, ${cfg.node}.";
      }
      {
        assertion = lib.length builders <= 1;
        message = "services.ranka.nodes declares more than one builder: ${lib.concatStringsSep ", " builders}.";
      }
      {
        assertion = lib.elem cfg.node builders -> cfg.flake != null;
        message = "services.ranka.flake is missing, and this machine is the builder.";
      }
      {
        assertion = config.nix.settings.require-sigs or true;
        message = "ranka needs nix.settings.require-sigs, since a node takes only systems that a builder of the fleet signed.";
      }
      {
        assertion =
          let
            allowed = config.nix.settings.allowed-users or [ "*" ];
          in
          lib.elem "*" allowed || lib.elem "nobody" allowed;
        message = "ranka needs nobody in nix.settings.allowed-users, since it receives systems through the Nix daemon as that user.";
      }
      {
        assertion = cfg.statusGroup == null || config.users.groups ? ${cfg.statusGroup};
        message = "services.ranka.statusGroup is not a group of this machine: ${toString cfg.statusGroup}.";
      }
    ];

    environment.systemPackages = [ cfg.package ];

    # The builder signs with its node key, which Nix reads as one of its own.
    nix.settings.extra-trusted-public-keys = map (
      name: "ranka-${name}:${cfg.nodes.${name}.publicKey}"
    ) builders;
    environment.etc."ranka/ranka.toml".source = configFile;

    networking.firewall.allowedTCPPorts = mkIf cfg.openFirewall [ port ];

    systemd.services.ranka = mkIf cfg.systemd.enable {
      inherit description;
      wantedBy = [ "multi-user.target" ];
      wants = [ "network-online.target" ];
      after = [ "network-online.target" ];
      restartTriggers = [ configFile ];
      path = [
        config.nix.package
        config.programs.ssh.package
        config.systemd.package
        pkgs.gitMinimal
      ];
      environment = {
        HOME = "/root";
        # Nobody can answer a question from a service, so Git fails at once
        # instead of waiting for a password or a host key.
        GIT_TERMINAL_PROMPT = "0";
        GIT_SSH_COMMAND = "ssh -o BatchMode=yes";
      };

      serviceConfig = {
        ExecStart = "${lib.getExe cfg.package} node";
        LoadCredential = "key:${cfg.keyFile}";
        Restart = "on-failure";
        RestartSec = 5;
      }
      // lib.optionalAttrs (cfg.stateDir == "/var/lib/ranka") {
        StateDirectory = "ranka";
        StateDirectoryMode = "0700";
      };
    };

    systemd.services.ranka-update = mkIf scheduled {
      description = "Update of the whole fleet by ranka";
      after = [ "ranka.service" ];
      serviceConfig = {
        Type = "oneshot";
        ExecStart = "${lib.getExe cfg.package} update";
      };
    };

    systemd.timers.ranka-update = mkIf scheduled {
      description = "Schedule of the fleet's updates";
      wantedBy = [ "timers.target" ];
      timerConfig = {
        OnCalendar = cfg.updateSchedule;
        Persistent = true;
      };
    };
  };
}
