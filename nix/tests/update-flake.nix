{
  inputs.motto.url = "path:/root/motto";

  outputs =
    { motto, ... }:
    let
      system =
        host:
        derivation {
          name = "nixos-system-${host}";
          system = "@system@";
          builder = "${./tools}/busybox";
          args = [
            "sh"
            "-c"
            ''
              ${./tools}/busybox mkdir -p $out/bin
              ${./tools}/busybox cp ${./switch.sh} $out/bin/switch-to-configuration
              ${./tools}/busybox chmod +x $out/bin/switch-to-configuration
              # Keeps the machine's programs in reach once this is its system.
              ${./tools}/busybox ln -s /run/booted-system/sw $out/sw
              echo "${host} ${motto.text}" > $out/motto
            ''
          ];
        };
    in
    {
      nixosConfigurations = {
        ada.config.system.build.toplevel = system "ada";
        machado.config.system.build.toplevel = system "machado";
        grace.config.system.build.toplevel = system "grace";
      };
    };
}
