{
  description = "agents-daemon の開発環境 (Go と lint・テストのツール)";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    # flake.lock は go-arch-metrics plugin の版の tag の commit に固定する (nix flake update で最新を取らない)
    go-arch-metrics.url = "github:usadamasa/go-arch-metrics";
    go-arch-metrics.inputs.nixpkgs.follows = "nixpkgs";
  };

  outputs =
    { nixpkgs, go-arch-metrics, ... }:
    let
      systems = [
        "aarch64-darwin"
        "aarch64-linux"
        "x86_64-linux"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
      # nixos-unstable の go_1_27 は 1.27.4 以前で、1.27.5 で修正された net/http と encoding/json の脆弱性
      # (GO-2026-7038、GO-2026-7049、GO-2026-7051、GO-2026-7052) が残る。channel の go_1_27 が 1.27.5 より古いときだけ
      # go.dev の配布バイナリに差し替える。Dependabot の nix PR が 1.27.5 以上の nixpkgs を取り込んだ時点で
      # channel の go_1_27 に戻り、以後のパッチ更新は flake.lock と一緒に上がる。戻った後の差し替えの分岐は
      # 使われないので、そのとき消す
      devGo =
        pkgs:
        if pkgs.lib.versionOlder pkgs.go_1_27.version "1.27.5" then
          pkgs.stdenvNoCC.mkDerivation rec {
            pname = "go-bin";
            version = "1.27.5";
            src =
              let
                platform = with pkgs.stdenvNoCC.hostPlatform.go; "${GOOS}-${GOARCH}";
              in
              pkgs.fetchurl {
                url = "https://go.dev/dl/go${version}.${platform}.tar.gz";
                # https://go.dev/dl/?mode=json&include=all の sha256
                sha256 =
                  {
                    darwin-arm64 = "fc3e42ad253316ca380b8c79650e5949a2070035240bcba14020400eef19d2b0";
                    linux-amd64 = "174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91";
                    linux-arm64 = "6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb";
                  }
                  .${platform};
              };
            # strip は darwin の署名を壊す。配布物をそのまま置く
            dontFixup = true;
            installPhase = ''
              mkdir -p $out/share $out/bin
              cp -r . $out/share/go
              ln -s $out/share/go/bin/go $out/share/go/bin/gofmt $out/bin/
            '';
          }
        else
          pkgs.go_1_27;
      basePackages =
        pkgs: with pkgs; [
          # go.mod の go 行と同じ系列。ずれたら GOTOOLCHAIN=local で即座に失敗させる
          (devGo pkgs)
          go-task
          golangci-lint
          go-arch-lint
          gosec
          bats
          shellcheck
          # hook と bats のテストが呼ぶ
          jq
          # models/ の TLA+ のモデル検査 (tlc)
          tlaplus
          # mod (hooks/*.ts、*.tsx) の型検査 (tsc)。nixpkgs の typescript は 7 系 (Go 実装、旧 typescript-go)。
          # 型は Claude Code が .claude-plugin/types/ に置く
          typescript
          # gui/frontend の npm (task gui:frontend)。配置の library を取るだけで bundler は使わない
          nodejs
        ];
    in
    {
      devShells = forAllSystems (pkgs: {
        default = pkgs.mkShellNoCC {
          packages = basePackages pkgs ++ [
            # analyze-arch-lint、analyze-modularity、vulncheck、arch-baseline。Taskfile と CI は PATH から呼ぶ。
            # 実行時に PATH の go、git、golangci-lint、go-arch-lint を呼ぶ
            go-arch-metrics.packages.${pkgs.stdenv.hostPlatform.system}.default
            # bats の --jobs (task test:bats) が呼ぶ。CI の bats は並列にしないので base には入れない
            pkgs.parallel
          ];
          env.GOTOOLCHAIN = "local";
        };
        # default から go-arch-metrics を除いたもの。binary cache に無くジョブごとにビルドされるので、
        # それを呼ばない CI のジョブ (task lint と task vulncheck 以外) はこちらを使う
        base = pkgs.mkShellNoCC {
          packages = basePackages pkgs;
          env.GOTOOLCHAIN = "local";
        };
        # task gui:test が使うものだけ。CI の macOS の job は nix の取得が遅いので、default の closure を引かない
        gui = pkgs.mkShellNoCC {
          packages = with pkgs; [
            (devGo pkgs)
            go-task
            gosec
            nodejs
          ];
          env.GOTOOLCHAIN = "local";
        };
      });
    };
}
