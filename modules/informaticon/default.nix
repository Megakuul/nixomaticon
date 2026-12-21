# informaticon specific software that is not particularly stable and may change in the future
{
  config,
  lib,
  pkgs,
  inputs,
  ...
}: let
  system = pkgs.stdenv.hostPlatform.system;
in {
  config = lib.mkIf config.beast.nixomaticon {
    home.packages = [
      inputs.xyws.packages.${system}.default # softphone
      # developed in-house under ./custom
      inputs.vibebender.packages.${system}.default # replaces nxbender
    ];

    # start the softphone with the desktop so calls come in right away
    wayland.windowManager.hyprland.settings.exec-once = ["xyws &"];

    # teleport_18 (tsh, tctl, tbot) itself is installed in packages/cli.nix
    home.sessionVariables = lib.mkIf (config.beast.teleport.proxy != null) {
      TELEPORT_PROXY = config.beast.teleport.proxy;
    };
  };
}
