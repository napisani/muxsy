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
        bunVersion = (builtins.fromJSON (builtins.readFile ./web/package.json)).devDependencies.bun-types;
        bunSource =
          {
            aarch64-darwin = {
              asset = "darwin-aarch64";
              sha256 = "f194c2c97c18cf3b1e55b5be86bcc6f31d8fb614e196da266986df44027e6e67";
            };
            x86_64-darwin = {
              asset = "darwin-x64-baseline";
              sha256 = "4a680c67c2534ead464546ef32f541a74de6559790ff9876e029e937d0dfc4ec";
            };
            aarch64-linux = {
              asset = "linux-aarch64";
              sha256 = "24f0230bcb70747cf48920197a22ba4e057d67636381a3a764b6a77f7062f159";
            };
            x86_64-linux = {
              asset = "linux-x64-baseline";
              sha256 = "95e57eecbe15d4570b0353bad0e9eee33656c8a4e533aee867781adbe2da701d";
            };
          }
          .${system};
        bun = pkgs.bun.overrideAttrs {
          version = bunVersion;
          src = pkgs.fetchurl {
            url = "https://github.com/oven-sh/bun/releases/download/bun-v${bunVersion}/bun-${bunSource.asset}.zip";
            inherit (bunSource) sha256;
          };
        };
        webDeps = builtins.fromJSON (builtins.readFile ./web/nix-deps.json);
        web =
          assert pkgs.lib.assertMsg (
            webDeps.lockHash == builtins.hashString "sha256" (builtins.readFile ./web/bun.lock)
          ) "Muxsy web Nix dependencies are stale; run bun run nix:deps in web/.";
          pkgs.stdenv.mkDerivation {
            pname = "muxsy-web";
            inherit version;
            src = pkgs.lib.cleanSourceWith {
              src = ./web;
              filter = path: type: pkgs.lib.cleanSourceFilter path type && baseNameOf path != "node_modules";
            };
            nativeBuildInputs = [ bun ];
            buildPhase = ''
              runHook preBuild
              export HOME="$TMPDIR"
              ${pkgs.lib.concatStrings (
                pkgs.lib.mapAttrsToList (
                  name: source:
                  let
                    target = pkgs.lib.escapeShellArg "node_modules/${name}";
                  in
                  ''
                    mkdir -p ${target}
                    tar -xf ${pkgs.fetchurl source} --strip-components=1 -C ${target}
                  ''
                ) webDeps.packages
              )}
              test "$(bun --version)" = ${bunVersion}
              bun run nix:deps --check
              bun run build --outDir dist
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
          vendorHash = "sha256-VoecC3Snpk+hiMsZjn7s3fk+xbr8Qj5cThA3Xpxdo2s=";
          ldflags = [
            "-s"
            "-w"
            "-X"
            "main.Version=${version}"
          ];
        };

        devShells.default = pkgs.mkShell {
          buildInputs = with pkgs; [
            bun
            git
            go_1_26
            gnumake
            nodejs
          ];
        };
      }
    );
}
