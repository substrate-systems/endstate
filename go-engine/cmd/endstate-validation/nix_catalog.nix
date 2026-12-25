{ system, inputJSON, catalogJSON, installsJSON }:
{
  result =
  let
    input = builtins.fromJSON inputJSON;
    source = builtins.getFlake input.flakeRef;
    pkgs = import source.outPath {
      inherit system;
      overlays = [];
      # Evaluate advertised unfree targets without installing or weakening validity checks.
      config.allowUnfree = true;
    };
    # What a profile takes from a package, as `nix profile add` reads it.
    selected = pkg:
      if pkg.outputSpecified or false then {
        priority = 5;
        outPaths = [ pkg.outPath ];
      } else {
        priority = pkg.meta.priority or 5;
        outPaths = map (name: pkg.${name}.outPath) (pkg.meta.outputsToInstall or [ pkg.outputName or "out" ]);
      };
    evaluate = entry:
      let
        pkg = pkgs.lib.attrByPath
          (pkgs.lib.splitString "." entry.nix.attribute)
          (throw "missing catalog attribute: ${entry.nix.attribute}")
          pkgs;
        identity = { inherit (entry) id; attribute = entry.nix.attribute; };
      in
      if pkgs.lib.meta.availableOn pkgs.stdenv.hostPlatform pkg then
        identity // selected pkg // {
          status = "available";
          drvPath = pkg.drvPath;
          # The public cache holds free packages only.
          free = !(pkg.meta.unfree or false);
        }
      else
        identity // { status = "unavailable"; reason = "declared-platform"; };
    # A module's install. Every answer is a row, so that one run names them all.
    evaluateInstall = install:
      let
        pkg = pkgs.lib.attrByPath (pkgs.lib.splitString "." install.attribute) null pkgs;
        meta = pkg.meta or { };
        identity = { inherit (install) id attribute; };
        known = identity // { unfree = meta.unfree or false; };
      in
      if pkg == null then identity // { status = "missing"; }
      else if !(pkgs.lib.meta.availableOn pkgs.stdenv.hostPlatform pkg) then known // { status = "unavailable"; }
      else if meta.broken or false then known // { status = "broken"; }
      else if (meta.knownVulnerabilities or [ ]) != [ ] then known // { status = "insecure"; }
      else known // selected pkg // {
        status = "available";
        drvPath = pkg.drvPath;
      };
  in
  assert source.rev == input.revision;
  assert source.narHash == input.narHash;
  {
    schemaVersion = 1;
    status = "passed";
    inherit system;
    nixpkgs = { inherit (input) revision flakeRef narHash; };
    # JSON evaluation forces available drvPaths. Errors never become unavailable rows.
    mappings = map evaluate (builtins.fromJSON catalogJSON);
    installs = map evaluateInstall (builtins.fromJSON installsJSON);
  };
}
