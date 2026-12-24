{
  description = "Fast, cross-Unix tmux session picker";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs =
    {
      self,
      nixpkgs,
      flake-utils,
    }:
    flake-utils.lib.eachDefaultSystem (
      system:
      let
        pkgs = nixpkgs.legacyPackages.${system};
        # The date alone repeats within a day; muxsy doctor compares builds by
        # this, so it also names the source tree.
        version = "${builtins.substring 0 8 self.lastModifiedDate}-${
          builtins.substring 0 8 (builtins.hashString "sha256" self.narHash)
        }";
        # The browser client, which the binary embeds and the daemon serves.
        web = pkgs.buildNpmPackage {
          pname = "muxsy-web";
          inherit version;
          src = ./web;
          npmDepsHash = "sha256-FiXH7B+3vNSYkUu0KhpEFyXB5G/TimDZtpbPmPKIgU8=";
          # npm run build writes into the Go tree beside web/, outside this src.
          buildPhase = ''
            runHook preBuild
            npx vite build --outDir dist --emptyOutDir
            runHook postBuild
          '';
          installPhase = ''
            mkdir -p $out
            cp -r dist/. $out/
          '';
        };
      in
      {
        packages.web = web;
        packages.default = pkgs.buildGo126Module {
          pname = "muxsy";
          inherit version;
          meta.license = pkgs.lib.licenses.mit;
          # Go considers every directory beneath a module when vendoring. Agent
          # skill fixtures are documentation, not Go packages for this binary.
          src = pkgs.lib.cleanSourceWith {
            src = ./.;
            filter =
              path: type:
              let
                name = builtins.baseNameOf path;
              in
              name != "agent" && name != ".claude" && name != "web";
          };
          preBuild = ''
            cp -r ${web}/. internal/webui/dist/
          '';
          subPackages = [ "cmd/muxsy" ];
          vendorHash = "sha256-6K/FnPKRyvUB9MOdxXA/mqRRaH5NOGGJ7dIJLqI2joQ=";
          ldflags = [
            "-s"
            "-w"
            "-X"
            "main.Version=${version}"
          ];
        };

        devShells.default = pkgs.mkShell {
          buildInputs = with pkgs; [
            git
            go_1_26
            gnumake
            nodejs
          ];
        };
      }
    );
}
