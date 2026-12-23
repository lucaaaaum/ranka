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

  configFile = (pkgs.formats.toml { }).generate "ranka.toml" {
    inherit (cfg) node listen;
    key_file = if cfg.systemd.enable then "/run/credentials/ranka.service/key" else cfg.keyFile;
    heartbeat_interval = cfg.heartbeatInterval;
    nodes = lib.mapAttrsToList (name: node: {
      inherit name;
      inherit (node) address;
      public_key = node.publicKey;
    }) cfg.nodes;
  };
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
          };
        }
      );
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
        {option}`services.ranka.systemd.enable`, the user that runs ranka must
        be able to read it. It can't be in the Nix store, which anyone on the
        machine can read.
      '';
    };

    systemd.enable = mkOption {
      type = types.bool;
      default = true;
      description = ''
        Whether to run `ranka node` as a systemd service. Without it, the
        module only installs ranka and writes its configuration, and running
        `ranka node` is up to you.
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
    ];

    environment.systemPackages = [ cfg.package ];
    environment.etc."ranka/ranka.toml".source = configFile;

    networking.firewall.allowedTCPPorts = mkIf cfg.openFirewall [ port ];

    systemd.services.ranka = mkIf cfg.systemd.enable {
      inherit description;
      wantedBy = [ "multi-user.target" ];
      wants = [ "network-online.target" ];
      after = [ "network-online.target" ];
      restartTriggers = [ configFile ];

      serviceConfig = {
        ExecStart = "${lib.getExe cfg.package} node";
        LoadCredential = "key:${cfg.keyFile}";
        Restart = "on-failure";
        RestartSec = 5;

        DynamicUser = true;
        UMask = "0077";
        AmbientCapabilities = lib.optional (port < 1024) "CAP_NET_BIND_SERVICE";
        CapabilityBoundingSet = lib.optional (port < 1024) "CAP_NET_BIND_SERVICE";
        PrivateDevices = true;
        PrivateUsers = port >= 1024;
        ProtectHome = true;
        ProtectClock = true;
        ProtectHostname = true;
        ProtectKernelLogs = true;
        ProtectKernelModules = true;
        ProtectKernelTunables = true;
        ProtectControlGroups = true;
        ProtectProc = "invisible";
        ProcSubset = "pid";
        RestrictAddressFamilies = [
          "AF_INET"
          "AF_INET6"
          "AF_UNIX"
        ];
        RestrictNamespaces = true;
        RestrictRealtime = true;
        LockPersonality = true;
        MemoryDenyWriteExecute = true;
        SystemCallArchitectures = "native";
        SystemCallFilter = [
          "@system-service"
          "~@privileged"
        ];
      };
    };
  };
}
