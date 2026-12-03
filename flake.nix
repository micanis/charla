{
  description = "charla: chat with Paseo agents from the terminal";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  # Packaging only; the development environment is devbox (devbox.json).
  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = nixpkgs.legacyPackages.${system};
        version = self.shortRev or self.dirtyShortRev or "dev";
      in {
        packages.default = pkgs.buildGoModule {
          pname = "charla";
          inherit version;
          src = self;
          vendorHash = "sha256-xmKXW07UpyVMC3BzSiXYieldu8pir5Yo2AoS3irHTMU=";
          subPackages = [ "cmd/charla" ];
          env.CGO_ENABLED = 0;
          ldflags = [ "-s" "-w" "-X main.version=${version}" ];
          meta = {
            description = "Chat with Paseo agents from the terminal";
            license = pkgs.lib.licenses.mit;
            mainProgram = "charla";
          };
        };
      });
}
