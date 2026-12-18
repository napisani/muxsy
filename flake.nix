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
          npmDepsHash = "sha256-NgSDrI6Iq4QrG5C8daQTYjBKDJ68QKcvQdR6TGCnIvA=";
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
        packages.default = pkgs.buildGoModule {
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
          vendorHash = "sha256-n4mC7VIJxkjmjM9ore9gF2RNnt3qvLhZ/TZ7c6d0rtE=";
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
            go
            gnumake
            nodejs
          ];
        };
      }
    );
}
