{
  description = "mugicrew - local-first agentic software engineering interface";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    flake-utils.url = "github:numtide/flake-utils";
  };

  outputs = { self, nixpkgs, flake-utils }:
    flake-utils.lib.eachDefaultSystem (system:
      let
        pkgs = nixpkgs.legacyPackages.${system};

        # mugicrew CLI. CGO_ENABLED=0 per OE ADR 0007 (portable static binary; CGO
        # is only needed for embedded-Dolt, which is deferred). The binary
        # invokes itself by bare name — the TUI spawns `mugicrew signal triage`
        # and Nami's charting session runs `mugicrew reconcile` — so it must be
        # on PATH. A host OE consumes this flake with its nixpkgs/flake-utils
        # `follows`, so this flake.lock only pins a standalone build (ADR 0120).
        mugicrew = pkgs.buildGoModule {
          pname = "mugicrew";
          version = "0.0.0";
          # Exclude files the binary never reads, so a doc-only land keeps the
          # outPath and the pinned loop doesn't restart onto an identical
          # binary (ADR 0062). Exclusion, not an allowlist: missing a non-build
          # file costs one harmless restart; missing a go:embed input breaks
          # the build. New non-build files join this list; flake.nix and
          # flake.lock are here so editing them keeps the outPath too.
          src = pkgs.lib.fileset.toSource {
            root = ./.;
            fileset = pkgs.lib.fileset.difference ./. (pkgs.lib.fileset.unions [
              ./GLOSSARY.md
              ./README.md
              # bead_lifecycle_test.go reads docs/bead-lifecycle.md and
              # install_pins_test.go reads docs/install.md, so those files
              # stay in the source (editing one rebuilds, as it must).
              (pkgs.lib.fileset.difference ./docs (pkgs.lib.fileset.unions [
                ./docs/bead-lifecycle.md
                ./docs/install.md
              ]))
              ./package.json
              ./flake.nix
              ./flake.lock
              (pkgs.lib.fileset.maybeMissing ./npm)
              (pkgs.lib.fileset.maybeMissing ./.github)
              (pkgs.lib.fileset.maybeMissing ./site)
            ]);
          };
          # Bump flake.lock by hand when this changes; no guard keeps it in
          # step with a host OE's lock.
          # proxyVendor vendors whole modules, so vendorHash depends only on
          # go.mod/go.sum, not on which packages are imported. The stamp is the
          # sha256 of the go.sum vendorHash was computed against; they move
          # together, and vendorstamp_test.go fails when go.sum drifts from it.
          proxyVendor = true;
          vendorHash = "sha256-6PZHhNNckmEalm3g6Siwb/2UHlAvPftmCWsZX0nJsQI=";
          # go.sum sha256: a158ff554dbbdc32f845de83cb1b5f98d4903946e0207b2df3fe66deb76ecc40
          env.CGO_ENABLED = "0";
          # The git package's tests shell out to a real `git`; without it in the
          # check sandbox `go test ./...` fails and the build never produces a
          # binary. forge's process-group test reads its pgid with `ps`.
          nativeCheckInputs = [ pkgs.git pkgs.procps ];
          # contract.NewInvocation materializes the Crew docs under
          # os.UserCacheDir(); the sandbox HOME (/homeless-shelter) is unwritable.
          # The tui test binary's instruction guard is armed here; its rules are
          # ADR 0448 (mugicrew-the-tui-test-binary-fails-over-a-cpu-budget...) and
          # ADR 0472 (mugicrew-the-tui-cpu-guard-reads-user-space-instructions...).
          # MUGICREW_TUI_CPU_LOG makes every gate run log its reading.
          preCheck = ''
            export HOME="$TMPDIR"
            export MUGICREW_TUI_CPU_GUARD=1
            # go test drops a passing package's stderr; the guard also appends its reading here.
            export MUGICREW_TUI_CPU_LOG="$TMPDIR/tui-cpu.log"
          '';
          postCheck = ''
            cat "$MUGICREW_TUI_CPU_LOG" || true
            # Darwin cross-compile vet: a Linux-only test file with no build
            # constraint fails here, not first in the publish workflow's
            # macos-latest job. Needs no macOS host and no network.
            GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go vet ./...
          '';
        };

        # The site's unit suite (`npm run unit`), hermetic: Nix node, no npm ci,
        # no network. Its source is a fileset rooted at the app so the suite's
        # relative reads (the bead-glossary test reads GLOSSARY.md three levels
        # up) resolve; the binary's src above stays without the site.
        site-unit = pkgs.runCommand "mugicrew-site-unit"
          {
            nativeBuildInputs = [ pkgs.nodejs_22 ];
            src = pkgs.lib.fileset.toSource {
              root = ./.;
              fileset = pkgs.lib.fileset.unions [
                (pkgs.lib.fileset.difference ./site (pkgs.lib.fileset.unions [
                  (pkgs.lib.fileset.maybeMissing ./site/node_modules)
                  (pkgs.lib.fileset.maybeMissing ./site/build)
                  (pkgs.lib.fileset.maybeMissing ./site/.docusaurus)
                ]))
                ./GLOSSARY.md
              ];
            };
          }
          ''
            cd $src/site
            node --test "src/plugins/*.test.mjs" "scripts/*.test.mjs"
            touch $out
          '';
      in
      {
        checks.site-unit = site-unit;
        packages.mugicrew = mugicrew;
        packages.default = mugicrew;
      }
    );
}
