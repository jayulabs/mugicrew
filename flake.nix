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
          # tmux (nixpkgs' current) lets the real-tmux tests run here instead of
          # skipping; the 3.4 floor runs in checks.tmux-floor. less is the pager
          # the F1 menu's bead pane pipes into, which keeps that pane alive.
          # Check inputs are part of the derivation, so adding tmux and less
          # changed the outPath once. A doc-only land keeps it, because the
          # source fileset excludes docs.
          nativeCheckInputs = [ pkgs.git pkgs.procps pkgs.tmux pkgs.less ];
          # contract.NewInvocation materializes the Crew docs under
          # os.UserCacheDir(); the sandbox HOME (/homeless-shelter) is unwritable.
          # The tui test binary's instruction guard is armed here; its rules are
          # ADR 0448 (mugicrew-the-tui-test-binary-fails-over-a-cpu-budget...) and
          # ADR 0472 (mugicrew-the-tui-cpu-guard-reads-user-space-instructions...).
          # MUGICREW_TUI_CPU_LOG makes every gate run log its reading.
          preCheck = ''
            export HOME="$TMPDIR"
            # tmux replaces non-ASCII with "_" without a UTF-8 locale, and the
            # real-tmux tests read non-ASCII separators and borders.
            export LANG=C.UTF-8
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

        # The tmux floor (ADR 0303), defined once: nixpkgs' tmux on the 3.4
        # release source. Moving the floor is this one definition (version and
        # hash). The override builds against current nixpkgs dependencies, so
        # no second nixpkgs input is needed.
        tmuxFloor = pkgs.tmux.overrideAttrs (_: rec {
          version = "3.4";
          src = pkgs.fetchurl {
            url = "https://github.com/tmux/tmux/releases/download/${version}/tmux-${version}.tar.gz";
            hash = "sha256-VRq43qC/UFwK1re7Ne9WfN3gzLhDV98ULCVPNaI+Gao=";
          };
        });

        # Real-tmux tests on the floor tmux. Reuses the mugicrew package's
        # source and vendored modules (overrideAttrs on it: no re-vendoring),
        # builds nothing, and only runs `go test -v` on the packages found at
        # run time whose tests use the shared `exec.LookPath("tmux")` lookup, so a
        # new real-tmux package needs no list edit. The TUI CPU guard is not armed.
        tmuxFloorCheck = mugicrew.overrideAttrs (old: {
          pname = "mugicrew-tmux-floor";
          nativeCheckInputs = [ tmuxFloor pkgs.git pkgs.procps pkgs.less ];
          doCheck = true;
          dontBuild = true;
          # No binary: the check just records success.
          installPhase = "touch $out";
          checkPhase = ''
            runHook preCheck
            v=$(tmux -V)
            echo "$v"
            [ "$v" = "tmux ${tmuxFloor.version}" ] || { echo "floor tmux is not ${tmuxFloor.version}" >&2; exit 1; }
            pkgs=$(grep -rl --include='*_test.go' 'exec.LookPath("tmux")' . \
              | xargs -r -n1 dirname | sort -u)
            [ -n "$pkgs" ] || { echo "no real-tmux test packages found" >&2; exit 1; }
            echo "real-tmux packages:" $pkgs
            go test -v $pkgs
            runHook postCheck
          '';
          preCheck = ''
            export HOME="$TMPDIR"
            export LANG=C.UTF-8 # as the main build: tmux needs a UTF-8 locale
          '';
          postCheck = "";
        });

        # The site's whole `npm test` (unit suite, docusaurus build, every
        # check-* guard and the denylist), hermetic: Nix node, node_modules from
        # site/package-lock.json via importNpmLock (per-package fixed-output
        # fetches keyed by the lockfile's integrity hashes, so no npmDepsHash to
        # bump), no network in the build itself. package.json's test script is
        # the one list of what runs; nothing here re-lists the guards. The
        # source is a fileset rooted at the app so the site's reads outside
        # site/ resolve (GLOSSARY.md; the docs it renders, docs/install.md,
        # configuration.md, gitlab.md, jira.md, and the docs they link, upgrading.md,
        # landing.md); the binary's src above stays
        # without the site. A missing input fails the check rather than weakening it.
        siteNodeModules = pkgs.importNpmLock.buildNodeModules {
          nodejs = pkgs.nodejs_22;
          npmRoot = pkgs.lib.fileset.toSource {
            root = ./site;
            fileset = pkgs.lib.fileset.unions [
              ./site/package.json
              ./site/package-lock.json
            ];
          };
        };
        site = pkgs.runCommand "mugicrew-site"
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
                ./docs/install.md
                ./docs/configuration.md
                ./docs/gitlab.md
                ./docs/jira.md
                ./docs/upgrading.md
                ./docs/landing.md
              ];
            };
          }
          ''
            # Docusaurus writes .docusaurus/, build/, learn/ copies and caches,
            # so run in a writable copy of the app tree.
            cp -r $src app
            chmod -R u+w app
            ln -s ${siteNodeModules}/node_modules app/site/node_modules
            export HOME="$TMPDIR/home"
            mkdir -p "$HOME"
            export XDG_CACHE_HOME="$HOME/.cache" npm_config_cache="$HOME/.npm"
            export DOCUSAURUS_TELEMETRY_DISABLED=1 DO_NOT_TRACK=1 CI=true
            export npm_config_update_notifier=false npm_config_fund=false npm_config_audit=false
            cd app/site
            npm test
            touch $out
          '';
      in
      {
        checks.site = site;
        checks.tmux-floor = tmuxFloorCheck;
        packages.mugicrew = mugicrew;
        packages.default = mugicrew;
      }
    );
}
