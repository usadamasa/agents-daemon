{
  description = "agents-daemon の開発環境 (Go と lint・テストのツール)";

  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";
    # flake.lock は go-arch-metrics plugin の版の tag の commit に固定する (nix flake update で最新を取らない)
    go-arch-metrics.url = "github:usadamasa/go-arch-metrics";
    go-arch-metrics.inputs.nixpkgs.follows = "nixpkgs";
    # Go を脆弱性の修正版へ差し替える関数。差し替える版と sha256 は gh-manage に書いてある
    patch-go.url = "github:usadamasa/gh-manage?dir=nix/patch-go";
  };

  outputs =
    {
      nixpkgs,
      go-arch-metrics,
      patch-go,
      ...
    }:
    let
      systems = [
        "aarch64-darwin"
        "aarch64-linux"
        "x86_64-linux"
      ];
      forAllSystems = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
      # nixpkgs の go_1_27 が修正版より古い間は、patch-go が go.dev の配布バイナリに差し替える。
      # 追いつけば go_1_27 がそのまま使われる
      devGo = pkgs: patch-go.lib.patchGo pkgs pkgs.go_1_27;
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
