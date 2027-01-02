# Changelog

## [2027.0102.0](https://github.com/usadamasa/agents-daemon/compare/2026.1231.0...2027.0102.0) - 2027-01-02

### Bug Fixes
- fix: doctor が使い回された pid から前の process の session を引かない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/917
### Documentation
- docs: buildlock の対応表に wait_lock を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/916
### Dependencies
- build(deps): Bump patch-go from `e555d0d` to `ecaca13` by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/921
- build(deps): Bump nixpkgs from `cdaea04` to `c4761e9` by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/923
- build(deps): Bump usadamasa/gh-manage from 2026.1228.19 to 2027.0102.0 in the gh-manage group by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/922
### Other
- ci: gh-manage の固定先を v2027.0102.0 へ進める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/919
- ci: gh-manage をタグで参照し、Dependabot に毎日上げさせる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/920

## [2026.1231.0](https://github.com/usadamasa/agents-daemon/compare/2026.1229.0...2026.1231.0) - 2026-12-31

### Bug Fixes
- ci: gh-manage の固定先を v2026.1231.0 へ進める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/914

## [2026.1229.0](https://github.com/usadamasa/agents-daemon/compare/2026.1228.1...2026.1229.0) - 2026-12-29

### Features
- feat: daemon のバイナリを GitHub Release から取る by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/908
- ci: 共有の action の固定先を gh-manage v2026.1229.2 へ進める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/910
- ci: gh-manage の固定先を v2026.1229.4 へ進める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/911
- ci: gh-manage の固定先を v2026.1229.6 へ進める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/912

## [2026.1228.1](https://github.com/usadamasa/agents-daemon/compare/2026.1228.0...2026.1228.1) - 2026-12-28

### Features
- chore(models): RexWatchLossyStall.cfg の block を 1 つにして model-check を縮める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/898
- 渡した先の様子を handoffs の 1 回で読めるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/903
- 渡す操作と系譜を TLA+ に写し、渡し返した先に印を付ける by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/906
### Bug Fixes
- test(parking): DiscardBefore と取る操作の順をテストの乱数で決める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/891
- fix(worklog): Ingest の Written を実際に書いたかどうかで決める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/892
- test(worklog): Prune と同時に書き直された記録が消えないことを確かめる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/897
- fix(dream): harvest が上限を超える行を飛ばして transcript の残りを読む by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/902
- feat(parking): メモを handed にするときの宛先に issue を書けるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/905
### Refactoring
- setup skill の description を引くきっかけだけに縮める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/889
- このリポジトリで plugin-dev を有効にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/890
- refactor(dream): テストに残る半角カナの句読点を全角にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/893
- refactor(statefile): parking・edge・worklog の同じ lock の処理を statefile.Locked へ寄せる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/896
### Documentation
- docs: skill の文書の「版」を「バージョン」に揃える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/886
### Dependencies
- chore(nix): go-arch-metrics を 2026.1220.0 の commit へ上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/894
- chore(deps): gui の依存を Dependabot の対象に足し、dagre の写しの上げ忘れを検査する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/895
- build(deps): Bump nixpkgs from `23bf328` to `cdaea04` by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/901
- build(deps): @dagrejs/dagre を 3.1.5 へ上げ、src/vendor の写しを上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/904
- build(deps): Bump github.com/wailsapp/wails/v3 from 3.1.0 to 3.2.0 in /gui by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/900
- ci(vulncheck): 週次の検査に gui の module と npm の結果を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/907

## [2026.1228.0](https://github.com/usadamasa/agents-daemon/compare/2026.1226.0...2026.1228.0) - 2026-12-28

### Features
- claude-review のリスクを変更の内容で決める gh-manage の版へ上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/879
- claude-review を上限の回数で止める gh-manage の版へ上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/882
- claude-review が 110,000 bytes までの差分を読む gh-manage へ上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/884
- ci: 低リスクの PR を自動でマージする workflow を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/885
- feat: plugin 共通の名前でビルドを呼び、成否を終了コードで知れるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/887
### Dependencies
- Go の差し替えを gh-manage の共有の定義に切り替える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/883

## [2026.1226.0](https://github.com/usadamasa/agents-daemon/compare/2026.1220.3...2026.1226.0) - 2026-12-26

### Features
- feat: TLA+ で証明した性質が実装で担保されているかを CI で確かめられるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/864
- test: 辺の note の #N が、アプリと daemon で同じ repo を指すことを確かめられるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/868
### Bug Fixes
- fix: owner/repo の大文字小文字が違っても、依存図の #N が正しいページへリンクされるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/869
- fix: 完了したタスクが、並列の TaskList で未完了へ戻らないようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/870
### Dependencies
- build(deps): Bump github.com/coder/websocket from 1.8.16 to 1.8.17 by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/876
- build(deps): Bump actions/create-github-app-token from 3.4.0 to 3.5.0 by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/875
- build(deps): Bump nixpkgs from `39b5f66` to `23bf328` by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/878
- build(deps): Bump Songmu/tagpr from 1.22.0 to 1.22.1 by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/877

## [2026.1220.3](https://github.com/usadamasa/agents-daemon/compare/2026.1220.2...2026.1220.3) - 2026-12-20

### Features
- 同じリポジトリで動くほかのセッションに、model が自分で気付けるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/862
- 同じパーキングのメモを 2 つのセッションが直さないようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/863
### Refactoring
- docs: README を入口に絞り、詳細の実体を 1 箇所ずつに定める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/859
- docs: 保守用の skill を解体し、ほかに無い説明だけを場面ごとに引けるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/860

## [2026.1220.2](https://github.com/usadamasa/agents-daemon/compare/2026.1220.1...2026.1220.2) - 2026-12-20

### Refactoring
- 依存図から longest chain を消し、緑を「動いている」だけの色にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/855
- パーキングロットのメモを 1 種類にし、作業の終わりに置いたメモへ気付けるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/856
- 利用上限からの再開を Claude Code 本体に任せ、daemon の自動再開を消す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/858

## [2026.1220.1](https://github.com/usadamasa/agents-daemon/compare/2026.1220.0...2026.1220.1) - 2026-12-20

### Features
- 依存図で線の無いカードを複数の列に並べ、縦長の図を大きく、速く描く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/845
- ファイルのメモの通知を動きにつなげ、反応したかをログで確かめられるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/848
- 依存図のアプリで、メモの一覧の高さを変えられるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/854
### Refactoring
- 使われていない desktop コマンドを消し、daemon の機能を絞る by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/844
- 読み手の無い利用上限の記録 rate-limits/ を消し、statusline の書き込みを減らす by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/847
### Documentation
- skill に残る太字と「必ず」を平叙文にし、書き方を揃える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/853

## [2026.1220.0](https://github.com/usadamasa/agents-daemon/compare/2026.1214.0...2026.1220.0) - 2026-12-20

### Features
- 依存図をウィンドウの縦横比に合わせて折り返し、横長の図を大きく見せる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/842
- 依存図で線の集まるカードを縦に積み、横長の図を大きく見せる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/843
### Documentation
- skill の太字と「必ず」を平叙文にし、dream のトリガー条件の節を外す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/841
### Dependencies
- Bump nixpkgs from `c555305` to `39b5f66` by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/839

## [2026.1214.0](https://github.com/usadamasa/agents-daemon/compare/2026.1205.0...2026.1214.0) - 2026-12-14

### Features
- ラベル claude-review で Claude のレビューを動かす workflow を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/838
### Documentation
- rex 1.0 で確かめ直した rex-premise marker を 1.0.0 へ上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/832
- dream・setup・peer-sessions の skill から、強調・重複・根拠の無い構造を外す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/837
### Dependencies
- go.mod の afero を direct の require へ移す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/830
- build: Go を 1.27.5 に上げ、共有 action の lock を進める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/836
- Bump github.com/coder/websocket from 1.8.15 to 1.8.16 by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/834
- Bump nixpkgs from `e713fda` to `c555305` by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/835
- Bump github.com/google/jsonschema-go from 0.4.3 to 0.4.4 by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/833

## [2026.1205.0](https://github.com/usadamasa/agents-daemon/compare/2026.1204.1...2026.1205.0) - 2026-12-05

### Features
- CI の go test ジョブを速くする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/817
- task test を Go と bats に分け、bats の並列と -trimpath で手元の待ち時間を縮める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/818
- go vet を lint の側へ移す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/821
### Bug Fixes
- 導いた PR の辺を、タスクがすべて完了したセッションのカードへつなぐ by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/828
### Refactoring
- prune-worktrees を消す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/824
- パーキングのメモの伝え直しを、SessionStart の compact の回数で決める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/829
### Dependencies
- Bump nixpkgs from `2786a2a` to `e713fda` by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/823
### Other
- state のファイル操作を statefs 経由にし、テストをメモリ上の FS で回す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/825

## [2026.1204.1](https://github.com/usadamasa/agents-daemon/compare/2026.1204.0...2026.1204.1) - 2026-12-04

### Features
- statusline の 1 行目の右端を ListAgents の名前にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/815

## [2026.1204.0](https://github.com/usadamasa/agents-daemon/compare/2026.1129.3...2026.1204.0) - 2026-12-04

### Features
- task model-check の cfg を並列に回す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/809
- statusline の 1 行目の右端にセッション名と rex のタブ名を出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/814
### Documentation
- peer-sessions skill の 120 桁を超える本文行を折り返す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/813

## [2026.1129.3](https://github.com/usadamasa/agents-daemon/compare/2026.1129.2...2026.1129.3) - 2026-11-29

### Features
- 依存図: Draft の PR でも CI が走っている間は印を跳ねさせる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/806

## [2026.1129.2](https://github.com/usadamasa/agents-daemon/compare/2026.1129.1...2026.1129.2) - 2026-11-29

### Bug Fixes
- 題のプロンプトの言語を Claude Code の language 設定から決める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/799
- applog の並行の退避のテストで Logger の時計をシステム時刻に揃える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/802
- 依存図: PR を出したセッションへの導いた辺を pr → sid の向きにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/804
### Documentation
- peer-sessions skill の「それ以外のファイル出力」の指す先を名指す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/797
- peer-sessions skill の既存行に残る textlint の指摘を直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/801

## [2026.1129.1](https://github.com/usadamasa/agents-daemon/compare/2026.1129.0...2026.1129.1) - 2026-11-29

### Bug Fixes
- 過去のバグと不変条件を性質のテストとモデルにし、示された反例を直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/779

## [2026.1129.0](https://github.com/usadamasa/agents-daemon/compare/2026.1128.6...2026.1129.0) - 2026-11-29

### Features
- 依存図の配置を指標と人の目隠しの判定で評価する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/771
- 依存図で、どの辺ともつながらない区切りを右端へ寄せる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/775
- 依存図で、辺のある箱に挟まれた辺の無い箱を区切りの下の段へ沈める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/776
- 配置の評価で、つながらない箱の挟まれを同じ段の最も近いもので数える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/777
### Documentation
- verifying-agent-tasks-gui の cleanshot-capture を plugin の名前で指す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/768
- PR の作り方の写しを AGENTS.md と peer-sessions から消す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/770

## [2026.1128.6](https://github.com/usadamasa/agents-daemon/compare/2026.1128.5...2026.1128.6) - 2026-11-28

### Features
- 依存図の Tell の文面に出どころと対象を前置きする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/764
- 依存図: 枠をまたぐ辺を枠の線から真っすぐ伸ばしてから曲げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/767
### Bug Fixes
- 依存図で辺でつながる区切りどうしを寄せて並べる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/766

## [2026.1128.5](https://github.com/usadamasa/agents-daemon/compare/2026.1128.4...2026.1128.5) - 2026-11-28

### Features
- 依存図: 済んだ issue / PR のカードを外せるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/762

## [2026.1128.4](https://github.com/usadamasa/agents-daemon/compare/2026.1128.3...2026.1128.4) - 2026-11-28

### Bug Fixes
- 依存図で隣どうしの箱を入れ替えて辺の交差を減らす by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/760

## [2026.1128.3](https://github.com/usadamasa/agents-daemon/compare/2026.1128.2...2026.1128.3) - 2026-11-28

### Features
- agent-tasks からセッションの pane を Rex.app で開けるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/757
### Bug Fixes
- 依存図: 同じノードから行き先と逆の順に中の点が並ぶ辺を、ノードの下で交わらせない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/758

## [2026.1128.2](https://github.com/usadamasa/agents-daemon/compare/2026.1128.1...2026.1128.2) - 2026-11-28

### Bug Fixes
- 「導かない」の記録を PR の参照の大文字小文字で区別しない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/747
- dream stage と adopt の --project で絶対パスを受ける by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/749
- 依存図: 辺の note の #N を端点の参照の種類でリンクする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/750
- 依存図: 辺の端点だけのセッションのノードの種類を Session と出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/751
- 依存図: タスクの説明とメモの本文の #N を同じ文の参照の種類でリンクする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/752
- 依存図: 題の欄で日本語の変換を確定する Enter を題の確定にしない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/753
- 依存図の題の欄に指示の欄と別の下書きを持たせ、閉じたら捨てる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/754
- 依存図の辺の port を交差しない順に割り当て、端の区間を真っすぐにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/755

## [2026.1128.1](https://github.com/usadamasa/agents-daemon/compare/2026.1128.0...2026.1128.1) - 2026-11-28

### Features
- Desktop で始めたセッションを rex で続ける desktop コマンドを足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/619
- gh stack link が作った PR も作業の記録に残す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/745
- 依存図の参照を関係するセッションの window の枠に置き、孤立した参照を示す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/746
### Refactoring
- rex の場所の読み方を rexplace の 1 箇所に集める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/744
### Documentation
- docs: README の導入手順から agents-marketplace へのリンクを消す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/742

## [2026.1128.0](https://github.com/usadamasa/agents-daemon/compare/2026.1122.0...2026.1128.0) - 2026-11-28

### Bug Fixes
- rex が REX_SESSION を入れなくなったのに追従し、REX_BLOCK から session を引く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/736
### Documentation
- docs: plugin から marketplace の名前とリポジトリを名指す箇所を無くす by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/741
### Dependencies
- Bump actions/create-github-app-token from 3.3.0 to 3.4.0 by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/737
- Bump nixpkgs from `d5cc683` to `2786a2a` by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/738

## [2026.1122.0](https://github.com/usadamasa/agents-daemon/compare/2026.1121.1...2026.1122.0) - 2026-11-22

### Features
- 共有 rex session のタブの名前を作業の内容に合わせて付け直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/723
- リリースの前に、隔離した環境で実データの複製に当てる検証を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/724
### Bug Fixes
- dream check の missing_path が落とす別 skill と repo 直下への参照を ../ のリンクへ直し、指す先を点検する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/725

## [2026.1121.1](https://github.com/usadamasa/agents-daemon/compare/2026.1121.0...2026.1121.1) - 2026-11-21

### Features
- セッションを rex の新しいタブへ起こし直す restarting-session skill を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/719

## [2026.1121.0](https://github.com/usadamasa/agents-daemon/compare/2026.1120.2...2026.1121.0) - 2026-11-21

### Features
- 依存図で終わったノードも rex の枠に入れ、枠を session ごとの色で描く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/667
- rex の置き場を読めない理由をログに出し、置き場の分からない枠を「Outside rex」と呼ばない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/671
- 依存図の枠の並びに辺のあるノードを数えてよい理由を書く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/672
- 依存図: PR / issue のノードの単体ビューから Open で直接開く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/675
- 根拠が 1 セッションだけの dream の候補の confidence を low に落とす by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/676
- 依存図: メモの単体ビューの既定とファイルをリンクにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/677
- dream check を足し、auto memory の [[name]] のリンク切れを拾う by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/679
- dream check に警告と行数の上限を足し、forget がリンク元を列挙する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/680
- 依存図: 作業の題をその場で直す欄を題の表示のまま編集する形にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/681
- dream check に相対パス・相対日付・skill 名の点検を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/683
- 依存図: 単体ビューの危ない動詞を右端に離し、動詞が 1 行に収まることをテストで守る by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/684
- rate-limits の state と doctor を seven_day だけのプラン (Ultra) に対応させる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/686
- dream の文章の規範へ回す指摘の行き先を、他の plugin を名指しせずに決める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/685
- dream の既定の置き場を CLAUDE_CONFIG_DIR から導き、読む env と置き場を README で宣言する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/687
- statusline の effort を stdin の effort.level から出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/688
- 依存図でタスクの題と辺の note の #番号 を解き、issue / PR の題を出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/690
- 依存図: セッションが出した PR を、待つ辺が無くても図に出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/692
- 依存図の pane に渡したメモの宛先を出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/693
- 依存図: 単体ビューのセッション名を押してそのセッションへ移れるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/695
- gh stack submit が作った PR も出したセッションの作業の記録に残す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/698
### Bug Fixes
- タスクの記録に repo の鍵を残し、依存図と Adopt で使う by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/670
- rex の購読で Fill の後に古い状態が見える窓を閉じる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/678
- rex の切断直後に送れなかった request を張り直した接続で打ち直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/694
- 依存図の辺の端点の完了タスクを残し、辺の書き方の案内を宛先ごとに 1 度にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/696
### Refactoring
- park list からタスクで絞るキーを外す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/674
- rex に peer を起こす経路ごとの挙動の一覧を spawn の package doc に寄せる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/691
### Documentation
- 依存の辺の形の説明を operations.md へ寄せる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/669
- パッケージ構造の lint と改名の手順を保守用 skill へ移す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/673
- dream の CLI リファレンスの既定の置き場を Claude Code の設定ディレクトリの下に揃える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/689
- 上限まわりの内部 skill の references をコードの置き場へ移す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/697
- 依存図とパーキングロットの内部 skill の references を消す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/699
- 全体構成の内部 skill の reference を索引に縮める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/700
- 多重化ツールの内部 skill の reference を rex の package doc へ移す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/701
### Other
- Notification hook の quota_auto_resume_stale を Enter だけを送る根拠に足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/682

## [2026.1120.2](https://github.com/usadamasa/agents-daemon/compare/2026.1120.1...2026.1120.2) - 2026-11-20

### Features
- 依存図で辺のあるノードも rex の枠の中に描く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/666
### Bug Fixes
- 依存図のセッションの題が貼り付けの開きのタグになるのを直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/664

## [2026.1120.1](https://github.com/usadamasa/agents-daemon/compare/2026.1120.0...2026.1120.1) - 2026-11-20

### Features
- パーキングロットの Task でもほかの repo の生きているセッションを宛先に出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/658
- 依存図で rex の session と window ごとにセッションをまとめる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/660
### Bug Fixes
- 渡したメモの文面に片付け方を書き、受け手に unpark を促さない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/657

## [2026.1120.0](https://github.com/usadamasa/agents-daemon/compare/2026.1117.2...2026.1120.0) - 2026-11-20

### Refactoring
- go-arch-metrics を flake input で入れ、tool directive と baseline.json を外す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/653
### Documentation
- peer-sessions の受領の返事から完了の見込みを外す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/652
### Dependencies
- Bump nixpkgs from `f4a03c0` to `d5cc683` by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/655
### Other
- peer-sessions skill の起動手順を agents-daemon spawn に寄せ、足し先の既定をコードで決める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/656

## [2026.1117.2](https://github.com/usadamasa/agents-daemon/compare/2026.1117.1...2026.1117.2) - 2026-11-17

### Refactoring
- rex の CLI 層を消した後に残った testdata と baseline.json の旧パスを片付ける by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/649
### Documentation
- operations.md の既知の制約から「rex の送信は実機で測っていない」を消す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/651

## [2026.1117.1](https://github.com/usadamasa/agents-daemon/compare/2026.1117.0...2026.1117.1) - 2026-11-17

### Refactoring
- rex の control API の client を足し、読み取り系を CLI の fork から API の呼び出しへ置き換える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/639
- rex の書き込み系と spawn を CLI の fork から control API の呼び出しへ置き換える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/640
- rex の購読と前提点検を control API へ移し、rex の CLI を起こす層を消す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/641

## [2026.1117.0](https://github.com/usadamasa/agents-daemon/compare/2026.1116.0...2026.1117.0) - 2026-11-17

### Features
- dream skill を skillGuides が空なら止める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/630
### Bug Fixes
- peer を起こす既定を起こす側の session のタブにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/637

## [2026.1116.0](https://github.com/usadamasa/agents-daemon/compare/2026.1115.4...2026.1116.0) - 2026-11-16

### Features
- peer を作業のまとまりごとの rex session にタブとして立てる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/631

## [2026.1115.4](https://github.com/usadamasa/agents-daemon/compare/2026.1115.3...2026.1115.4) - 2026-11-15

### Documentation
- README の古い記述と利用者固有の名前を直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/625

## [2026.1115.3](https://github.com/usadamasa/agents-daemon/compare/2026.1115.2...2026.1115.3) - 2026-11-15

### Features
- dream の利用者固有の値を規約のファイルから受ける by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/624

## [2026.1115.2](https://github.com/usadamasa/agents-daemon/compare/2026.1115.1...2026.1115.2) - 2026-11-15

### Refactoring
- rex の PATH の前提を Versions/Current の 1 項に直し、PATH の build から引き直す経路を消す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/622

## [2026.1115.1](https://github.com/usadamasa/agents-daemon/compare/2026.1115.0...2026.1115.1) - 2026-11-15

### Bug Fixes
- PATH に rex が無いときは既定の置き場から rex を引く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/620

## [2026.1115.0](https://github.com/usadamasa/agents-daemon/compare/2026.1114.4...2026.1115.0) - 2026-11-15

### Features
- gui test の job を gui 用の devShell と Go の cache で縮める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/614
### Bug Fixes
- 作業の記録に repo の鍵を残し、worktree の消えたセッションからも本来の repo で辺を導く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/616
- 終了セッションの作業のメモと依存図のノードを作業の記録の repo の鍵で置く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/617
### Refactoring
- deps の出力から読み手の無い graph.rows と rows_with_completed を外す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/608
### Documentation
- rex preview.30 で確かめ直した rex-premise marker を上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/611
- rex の changelog の版の決め方を Server & CLI の投稿に合わせる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/613

## [2026.1114.4](https://github.com/usadamasa/agents-daemon/compare/2026.1114.3...2026.1114.4) - 2026-11-14

### Features
- 人が外した sid → pr の辺を daemon が導き直さないようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/599
- PR を出した記録で、終了・移動したセッションにも sid → pr の辺を導く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/603
### Bug Fixes
- 辺の案内の printf 例で cwd の ' を引用する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/593
- spawned-session close で既に畳まれた session を一貫して成功にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/597
- 済んだ PR を照合するときはセッションの branch を引き直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/598
### Refactoring
- PR のラベル同期を gh-manage の reusable workflow へ寄せる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/595
- CI で task model-check を回す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/602

## [2026.1114.3](https://github.com/usadamasa/agents-daemon/compare/2026.1114.2...2026.1114.3) - 2026-11-14

### Features
- 辺の案内で peer を名前でなく sid:<session_id> で示す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/591

## [2026.1114.2](https://github.com/usadamasa/agents-daemon/compare/2026.1114.1...2026.1114.2) - 2026-11-14

### Documentation
- peer-sessions skill で peer を名前でなく session_id で指し、--name を外す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/589

## [2026.1114.1](https://github.com/usadamasa/agents-daemon/compare/2026.1114.0...2026.1114.1) - 2026-11-14

### Features
- 依存図: 単体ビューの Blocks / Blocked by を直近とその先のグループに分ける by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/588
- 起こした peer の rex session を session_id で畳む spawned-session close を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/587
### Bug Fixes
- 依存図: 説明文とメモの #N を同じ文の参照の repo で補う by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/583

## [2026.1114.0](https://github.com/usadamasa/agents-daemon/compare/2026.1113.1...2026.1114.0) - 2026-11-14

### Bug Fixes
- SessionStart のビルドで GOTOOLCHAIN=auto を go build にだけ渡し、失敗と建て直す手順を伝える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/580
### Dependencies
- build(deps): Bump nixpkgs from `f9a75f4` to `f4a03c0` by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/581

## [2026.1113.1](https://github.com/usadamasa/agents-daemon/compare/2026.1113.0...2026.1113.1) - 2026-11-13

### Features
- 依存図: PR を出したセッションから PR への辺を daemon が導く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/574

## [2026.1113.0](https://github.com/usadamasa/agents-daemon/compare/2026.1111.1...2026.1113.0) - 2026-11-13

### Features
- 振り返りから、park の説明・lint の出力・検証手順を直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/563
### Bug Fixes
- spawn の包みで起こす claude を端末の前景にし、rex のサイドバーに題を出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/572
### Documentation
- peer-sessions の notify_when_idle を報告と重ならない形に絞る by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/571
### Dependencies
- go-arch-metrics を 2026.1111.0 に上げ、analyze-modularity を --quiet で回す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/565
- devShell の go 1.27.4 を go.dev の配布バイナリに差し替える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/566
- CI の nix store の cache を止め、setup-nix を進める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/569

## [2026.1111.1](https://github.com/usadamasa/agents-daemon/compare/2026.1111.0...2026.1111.1) - 2026-11-11

### Features
- pane が無くなった起こした rex session を daemon が閉じる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/560

## [2026.1111.0](https://github.com/usadamasa/agents-daemon/compare/2026.1110.0...2026.1111.0) - 2026-11-11

### Features
- dependabot-auto-merge を依存ファイルの変更でだけ起動する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/549
- claude の終了で spawn と peer の rex session を閉じる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/556
### Bug Fixes
- park から拾ってタスクにするときは着手を既定にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/554
- 依存図: 辺の note の #N を番号の合う端点の参照の repo で補う by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/555
### Documentation
- docs: update のコマンドを置き場のパスから書く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/552
### Dependencies
- build: Go を 1.27.4 に上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/553

## [2026.1110.0](https://github.com/usadamasa/agents-daemon/compare/2026.1109.3...2026.1110.0) - 2026-11-10

### Features
- ci: 低リスクの Dependabot PR に auto-merge を予約する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/545
- feat(gui): agent-tasks を GitHub Primer の作法へ移し、画面の語を英語にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/548
### Bug Fixes
- task model-check の TLC の metadir を cfg ごとに分ける by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/542
### Documentation
- docs: auto memory の知見を AGENTS.md と skill へ移す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/546
### Dependencies
- build(deps): Bump nixpkgs from `0bb2eed` to `f9a75f4` by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/547

## [2026.1109.3](https://github.com/usadamasa/agents-daemon/compare/2026.1109.2...2026.1109.3) - 2026-11-09

### Features
- feat: 週の上限は解除が 24 時間以内なら待ち、stale-turn の基準を解除時刻に移す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/531
- 依存図: open の PR のノードに Draft・CI・レビュー・マージ可否の段を出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/541
### Documentation
- docs: 利用上限の references を transcript の判定と週の上限の待機に合わせる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/532

## [2026.1109.2](https://github.com/usadamasa/agents-daemon/compare/2026.1109.1...2026.1109.2) - 2026-11-09

### Bug Fixes
- 依存図のアプリの右の列に横のスクロールバーが出ないようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/538

## [2026.1109.1](https://github.com/usadamasa/agents-daemon/compare/2026.1109.0...2026.1109.1) - 2026-11-09

### Bug Fixes
- 依存図をホイールでスクロールでき、全体表示で図全体を見える領域に収める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/536

## [2026.1109.0](https://github.com/usadamasa/agents-daemon/compare/2026.1108.4...2026.1109.0) - 2026-11-09

### Features
- feat!: 上限の判定を画面の文字列から transcript の末尾の entry に切り替える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/528
### Bug Fixes
- 待ちの輪のある依存図で agent-tasks が固まらないようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/533

## [2026.1108.4](https://github.com/usadamasa/agents-daemon/compare/2026.1108.3...2026.1108.4) - 2026-11-08

### Features
- 依存図: カードの tooltip に description の受け入れ条件を出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/526

## [2026.1108.3](https://github.com/usadamasa/agents-daemon/compare/2026.1108.2...2026.1108.3) - 2026-11-08

### Features
- 依存図: 終了したセッションを外すとき端点の辺もまとめて消す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/521
### Bug Fixes
- 依存図: 全部終えて終了したセッションが終了のカードで戻らないようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/523
- 依存図: 生きているセッションの辺と未完了タスク、open の PR の辺を保持期間で消さない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/524

## [2026.1108.2](https://github.com/usadamasa/agents-daemon/compare/2026.1108.1...2026.1108.2) - 2026-11-08

### Features
- 依存図の拡大縮小の操作を図の領域の右上へ移す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/517
### Bug Fixes
- statusline の effort を CLAUDE_CONFIG_DIR の settings.json から読む by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/507
- 全列挙の途中で閉じた session の block ls の exit 3 を読み飛ばす by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/508
- 依存図: 進行中の作業が無い生きているセッションをノードで出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/509
- macOS の deployment target を 13.0 に上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/511
- 生きているセッションの作業の記録を保持期間で消さない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/514
- peer の起動手順を rex session new に揃える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/513
- fix: .envrc から PATH_add bin を外す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/515
- 依存図: 線の無い終了したセッションの置き場を載せない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/516
### Refactoring
- docs: mod が無くなったと読める表現を今の主体に直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/519
### Other
- [from now] 2026/11/08 20:02:43 by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/504

## [2026.1108.1](https://github.com/usadamasa/agents-daemon/compare/2026.1108.0...2026.1108.1) - 2026-11-08

### Features
- TaskCreate と TaskUpdate を prompt の tool 一覧へ置く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/500
### Bug Fixes
- 依存図のアプリのスワイプで余白が見えないようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/501

## [2026.1108.0](https://github.com/usadamasa/agents-daemon/compare/2026.1107.6...2026.1108.0) - 2026-11-08

### Features
- 依存図の右の列で終了したセッションを一番下に並べる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/493
- 依存図の領域にセッションの枠で動いている作業を並べる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/495
- 依存図: 単体ビューの本文の URL、issue / PR、ファイルパスを押して開けるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/497
### Bug Fixes
- fix: 依存図のポップアップの「セッション終了」の丸を灰で出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/496
### Refactoring
- 依存図: 使えない「一覧」の切り替えを header から消す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/492

## [2026.1107.6](https://github.com/usadamasa/agents-daemon/compare/2026.1107.5...2026.1107.6) - 2026-11-07

### Features
- 依存図アプリ: 単体ビューの見出しと関係の行、右の列の高さを直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/485

## [2026.1107.5](https://github.com/usadamasa/agents-daemon/compare/2026.1107.4...2026.1107.5) - 2026-11-07

### Features
- plugin の listing 用アイコンを足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/466
- peer-sessions の「依存の辺を書く」に after の選び方と PR の鎖の形を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/470
- 依存図: open と分かった参照を待ち (waiting) にして blocked_by に入れる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/476
- 依存図: issue / PR の題を引いて参照のノードと空の note に出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/479
### Bug Fixes
- 依頼を受けた直後のセッションを依存図で done に見せない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/473

## [2026.1107.4](https://github.com/usadamasa/agents-daemon/compare/2026.1107.3...2026.1107.4) - 2026-11-07

### Features
- 依存図: マージせずに閉じた PR と not planned の issue を「取りやめ」にし、完了にしない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/454
- agent-tasks にアプリアイコンを付ける by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/461
- 依存図: セッションの作業を hook で記録し、タスクの無いセッションも作業のノードにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/459

## [2026.1107.3](https://github.com/usadamasa/agents-daemon/compare/2026.1107.2...2026.1107.3) - 2026-11-07

### Features
- CI: gui/ に関係しない PR では gui test を走らせない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/444
- 依存図: 外部参照 (issue / PR) の状態を daemon が引き、merged / closed を完了にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/449
- 依存図: マージ済み / close 済みの issue / PR を before に持つ辺を daemon が消す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/451
- 依存図: 全体を表示をトグルにし、既定で図を領域の中心に写す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/452
### Dependencies
- chore(deps): Bump Songmu/tagpr from 1.21.4 to 1.22.0 by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/427
- chore(deps): Bump nixpkgs from `3ec6363` to `0bb2eed` by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/428

## [2026.1107.2](https://github.com/usadamasa/agents-daemon/compare/2026.1107.1...2026.1107.2) - 2026-11-07

### Features
- 依存図: 作業中のノードを縮小しても見分けられるよう強調する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/430
- 依存図: 依存の無いノードを右の列に縦 1 列で、作業の都合の順に並べる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/434
- 依存図: 進行中のタスクに今の作業 (msg) を補足として出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/436
- 依存図: 辺どうしの交点に飛び越し線を描く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/439
- 依存図の描画を fixture で確かめる UI テストとスナップショットを足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/440
### Bug Fixes
- 依存図: セッションの末端を 1 つのノードに集めて辺の複製をなくす by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/433

## [2026.1107.1](https://github.com/usadamasa/agents-daemon/compare/2026.1107.0...2026.1107.1) - 2026-11-07

### Features
- CI: gui/ のテスト (task gui:test) を macOS の runner で回す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/402
- セッションの開始と /agent-tasks で依存図アプリを開く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/410
- 依存図を拡大縮小でき、全体表示のボタンを付ける by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/406
- issue のラベルを PR と release note の分類へ通し、付け方を skill にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/412
- agent-tasks を開いたままボタンで新しいバージョンへ切り替える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/408
- 依存図で辺の note、渡した peer の名前と今の作業、手の空いた peer を読めるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/417
- agent-tasks で英数キーの長押しを繰り返しにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/414
### Bug Fixes
- 依存図の issue / PR の端点を外部の参照として、番号と repo の題で出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/415
- 依存図: スクロールの途中で修飾キーが入っても拡大率を 200% へ跳ねさせない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/423
### Documentation
- triaging-issues を agents-daemon の area の表に絞る by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/418
### Other
- agent-tasks の窓の title と About に plugin のバージョンを出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/403
- 依存図で完了したタスクを隠しても、通り抜けていた辺を畳んで残す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/407
- build-gui.sh の codesign が出す上書きの案内行を build.log に残さない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/411
- 依存図で完了を隠した図の段を数え直し、矢じりをノードの辺に散らす by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/413

## [2026.1107.0](https://github.com/usadamasa/agents-daemon/compare/2026.1106.0...2026.1107.0) - 2026-11-07

- fix: アプリから新しいセッションを起こせない不具合と、送れないときの文面・「メモにする」の戻りを直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/383
- tell が Enter の直前に prompt を確かめ、開いていれば Enter を送らない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/388
- fix(hooks): update 後も起動中のセッションのタスク記録を止めない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/389
- spawn で起こしたセッションを専用の rex session に置き、起こした側の名前を書き換えないようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/387

## [2026.1106.0](https://github.com/usadamasa/agents-daemon/compare/2026.1102.1...2026.1106.0) - 2026-11-06

- rex preview.25 で前提を確かめ直して marker を上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/359
- rex の点検レポートを main の checkout の tmp に置く手順を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/361
- peer-sessions skill のモデルの指定に既定と /model を使わない理由を書く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/362
- feat(gui): 依存図を描く macOS のアプリ agent-tasks を足す (#364 第 1 段) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/369
- 依存図アプリの第 2 段: tell と park hand で送達を伴う操作をアプリへ移し、/deps の mod を外す (#364) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/370
- fix(tell): 文面の制御文字を落とし、入力欄の提案を打ちかけの文と取り違えない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/371
- SessionStart hook で依存図のアプリ (agent-tasks) を建てて ~/Applications に置く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/378

## [2026.1102.1](https://github.com/usadamasa/agents-daemon/compare/2026.1102.0...2026.1102.1) - 2026-11-02

- 依存図の pane で選んだ時点で操作のメニューを開く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/357

## [2026.1102.0](https://github.com/usadamasa/agents-daemon/compare/2026.1101.3...2026.1102.0) - 2026-11-02

- lower-priority mode で作業中の pane を上限として扱わない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/352
- Claude Code が request の中でリトライ中なら手を出さない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/355
- ci: actions-lock の検証を gh-manage の共有 composite に任せる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/354
- 依存図のセッション名を ListAgents の名前で埋める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/356

## [2026.1101.3](https://github.com/usadamasa/agents-daemon/compare/2026.1101.2...2026.1101.3) - 2026-11-01

- dream skill の参照を改名した agents-config-management へ直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/350

## [2026.1101.2](https://github.com/usadamasa/agents-daemon/compare/2026.1101.1...2026.1101.2) - 2026-11-01

- パーキングロットのメモを渡す文面で、先に前提を確かめさせる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/347
- 置いたセッションが前提の消えたパーキングロットのメモを unpark で取り下げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/348

## [2026.1101.1](https://github.com/usadamasa/agents-daemon/compare/2026.1101.0...2026.1101.1) - 2026-11-01

- build(deps): bump nixpkgs from `02c087f` to `3ec6363` by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/334
- build(deps): bump Songmu/tagpr from 1.21.3 to 1.21.4 by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/333
- Fable の週次上限では待機に入らず手を引く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/342
- StopFailure の error を記録し、上限の出来事に OSC 7501 の record と並べて残す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/343
- 依存図で終了したセッションのタスクを一覧から外せるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/344

## [2026.1101.0](https://github.com/usadamasa/agents-daemon/compare/2026.1031.1...2026.1101.0) - 2026-11-01

- statusline: five_hour が無いプランでも 7d の使用率を出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/339

## [2026.1031.1](https://github.com/usadamasa/agents-daemon/compare/2026.1031.0...2026.1031.1) - 2026-10-31

- --json を全コマンドに効かせ、非対応だけを宣言する形にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/335

## [2026.1031.0](https://github.com/usadamasa/agents-daemon/compare/2026.1030.1...2026.1031.0) - 2026-10-31

- 新しいセッションを起こす repo を最近動かした repo から選べるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/330
- edge add で自分のセッションのタスクを id だけで指せるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/332

## [2026.1030.1](https://github.com/usadamasa/agents-daemon/compare/2026.1030.0...2026.1030.1) - 2026-10-30

- refactor(tasklog): タスクの記録の書式を tasklog/record に分ける by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/327
- mod とバイナリの約束を JSON Schema で定義して型を生成し、AGENTS.md から実装の詳細を外す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/329

## [2026.1030.0](https://github.com/usadamasa/agents-daemon/compare/2026.1029.0...2026.1030.0) - 2026-10-30

- go-arch-metrics の CLI を plugin の版 2026.1028.0 にそろえる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/315
- verify.SessionExited を internal/daemon/state へ移す (#300 ステップ 2) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/317
- .go-arch-lint.yml を家族 + 共有層の component に切り直す (#300 ステップ 1) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/318
- internal/deps/dag を internal/deps/graph/dag へ入れ子にする (#300 ステップ 3) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/319
- JSONL の走査を internal/dream から internal/dream/harvest へ移す (#300 ステップ 4) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/320
- multiplexer.Client を呼び手ごとの小さな interface で受ける (#301) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/321
- rex の実装を internal/backend/rexcli へ入れ子にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/322
- 入れ子の規則が internal/ の中で閉じることを AGENTS.md に書く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/323
- internal/daemon/state を internal/daemonstate へ出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/324
- runtime の家族を internal/runtime/ の下へ寄せる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/325
- 実装のパッケージをパスではなく名前で指す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/326

## [2026.1029.0](https://github.com/usadamasa/agents-daemon/compare/2026.1028.0...2026.1029.0) - 2026-10-29

- peer-sessions: 処理済みの報告と重なる idle 通知への空振りのターンを避ける規範を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/312
- 依存図の pane の操作を ▾ のメニューにまとめ、任意の補足を添えられるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/314

## [2026.1028.0](https://github.com/usadamasa/agents-daemon/compare/2026.1027.0...2026.1028.0) - 2026-10-28

- rex preview.22 で確かめ直した rex-premise の版を上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/304
- 依存図の pane から自分のセッションのタスクを動かせるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/306
- 購読の cache で child_exited を受けたら前景を空にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/311

## [2026.1027.0](https://github.com/usadamasa/agents-daemon/compare/2026.1025.4...2026.1027.0) - 2026-10-27

- rex preview.21 で前提を確かめ直し、rex-premise の版を上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/297
- rex の events を購読し、tick の pane の一覧を fork せずに取る by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/299

## [2026.1025.4](https://github.com/usadamasa/agents-daemon/compare/2026.1025.3...2026.1025.4) - 2026-10-25

- CI で mod の型検査を回す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/274
- docs: agents-daemon skill を利用者向けに絞り、実装の仕組みを保守用 skill へ移す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/276
- refactor: internal/ のパッケージを入れ子にして責務の置き場を見直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/277
- mod の型検査を ci/mod-types/ の写しを使う task typecheck に一本化する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/279
- refactor: dream の共通部を internal/dream に統合し、mine の出力の書式を入れ子にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/280
- ci: pull_request の edited でも CI を走らせる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/281
- build: go-arch-metrics を上げ、analyze-modularity を base と比べて判定する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/282
- ボード再設計 1: 私用と業務の区分を外す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/283
- ボード再設計 2: band をやめ、辺の書き忘れを model へ伝える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/284
- ボード再設計 3: ボードの傘を外し、依存図とパーキングロットに分ける by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/285
- ボード再設計 4: Ref を作業の唯一の識別子にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/286
- ボード再設計 5: 活動と状態を 1 か所で決め、止まっているかを JSON で渡す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/287
- ボード再設計 6: セッション台帳と session:<名前> の 1 回の結びつけ by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/288
- ボード再設計 7: メモの種類と出自を分け、渡した宛先を記録する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/289
- ボード再設計 8: 保持期間を 1 つの表にし、関係をテストで固定する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/290

## [2026.1025.3](https://github.com/usadamasa/agents-daemon/compare/2026.1025.2...2026.1025.3) - 2026-10-25

- fix(parking): Prune も Set と同じロックの中でメモを消す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/265
- ボードのメモをタスクの description で照合し、To task の文面で着手の時期を指示しない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/268
- パーキングのメモを、そのファイルを触った agent に伝える (#89) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/269

## [2026.1025.2](https://github.com/usadamasa/agents-daemon/compare/2026.1025.1...2026.1025.2) - 2026-10-25

- plugin の更新と daemon の建て直しを 1 回で行う update を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/263

## [2026.1025.1](https://github.com/usadamasa/agents-daemon/compare/2026.1025.0...2026.1025.1) - 2026-10-25

- バイナリに plugin の version を埋め込み、version で名乗らせる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/260
- ボードの Show completed を枠なしで凡例の枠の中へ移す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/262

## [2026.1025.0](https://github.com/usadamasa/agents-daemon/compare/2026.1024.4...2026.1025.0) - 2026-10-25

- rex preview.20 の前提を点検し marker を上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/249
- Claude Code 2.1.310 の点検で references を直し cc-premise を上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/253
- lower-priority mode の画面を上限と判定したら記録に印を残す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/255
- auto-continue の通知欄の 2 行を予約中と Enter 待ちとして扱う by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/256
- ボードの表示を直す (詳細の名前の重なり、止まったノードの色、送り先の補足) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/258
- ボードのレーンを左へ詰め、longest chain の辺に色を付ける by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/259

## [2026.1024.4](https://github.com/usadamasa/agents-daemon/compare/2026.1024.3...2026.1024.4) - 2026-10-24

- 形式手法の評価と、不変条件を乱択と fuzz で確かめる実行できる仕様の導入 by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/240
- Phase 1: ボードの受け渡しとタスクの記録を TLA+ に写し、TLC で #242 の交錯を反例として出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/246
- ボードの受け渡しの直しをモデルで確かめてから実装する (Phase 2) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/247
- test: 受け渡しの不変条件を実物の Store の交錯で確かめる乱択テストにする (#245) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/248

## [2026.1024.3](https://github.com/usadamasa/agents-daemon/compare/2026.1024.2...2026.1024.3) - 2026-10-24

- prompt の hint 行に出すパーキングのメモの数を消す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/235
- go-arch-metrics を 2026.1024.0 へ上げ、外から参照されない exported を unexport する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/238
- mtime で消す掃除を statefile.PruneDir に集める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/239

## [2026.1024.2](https://github.com/usadamasa/agents-daemon/compare/2026.1024.1...2026.1024.2) - 2026-10-24

- fix: CLI の error を main が agents-daemon: 付きで 1 行だけ stderr に出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/233

## [2026.1024.1](https://github.com/usadamasa/agents-daemon/compare/2026.1024.0...2026.1024.1) - 2026-10-24

- docs: rex の changelog の platform 別投稿に合わせて rex-premise の <version> の規則を決める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/228
- fix(rexcli): rex の binary の置き場 (Versions/Current/) に locate の前提と doctor の出力を合わせる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/230
- ボードの凡例の ↵ の語を done から idle にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/231
- fix(daemon): 起動の排他を daemon.lock の flock で取り、バイナリ差し替え時に 2 つ起きないようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/232

## [2026.1024.0](https://github.com/usadamasa/agents-daemon/compare/2026.1021.1...2026.1024.0) - 2026-10-24

- build(deps): Bump actions/create-github-app-token from 3.2.0 to 3.3.0 by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/210
- build(deps): Bump actions/checkout from 6.0.3 to 7.0.1 by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/208
- build(deps): Bump actions/upload-artifact from 7.0.1 to 7.0.2 by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/209
- build(deps): Bump Songmu/tagpr from 1.20.3 to 1.21.3 by @dependabot[bot] in https://github.com/usadamasa/agents-daemon/pull/207
- refactor: ファイルの原子的な書き込みと JSON の読み込みを statefile に寄せる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/217
- go.mod に toolchain go1.26.10 を足し、利用者の手元のビルドを crypto/x509 の修正版にそろえる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/218
- build(go): x509roots/fallback を 2026-10-20 版へ上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/219
- docs: statusline の stdin にモデル単位の週次ウィンドウが来ない前提を置く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/220
- ci: setup-nix を gh-manage の共有 composite action へ移す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/222
- docs: rex preview.19 (CLI bd45734) の点検で rex-premise の marker を上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/225

## [2026.1021.1](https://github.com/usadamasa/agents-daemon/compare/2026.1021.0...2026.1021.1) - 2026-10-21

- ci: govulncheck を週次で定期実行する (合否は symbol、module は表示) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/212

## [2026.1021.0](https://github.com/usadamasa/agents-daemon/compare/2026.1020.2...2026.1021.0) - 2026-10-21

- build: nixpkgs の rev を 2026-10-20 の nixos-unstable へ上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/199
- docs: rex preview.17 の点検で rex-premise marker を上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/201
- board: 自セッションで置いたメモを自セッションへ To task / Ask for issue で回す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/202
- board: メモを渡す先に、新しいセッションを起こす経路を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/204
- devShell の Go を 1.26.10 に差し替えて GO-2026-6809 を解消する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/205
- Dependabot で go.mod・GitHub Actions・flake.lock を週次で上げる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/206
- feat: SendMessage で渡したのに辺の無いセッションを band に出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/211

## [2026.1020.2](https://github.com/usadamasa/agents-daemon/compare/2026.1020.1...2026.1020.2) - 2026-10-20

- ボードの pane の底に記号の凡例を置く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/197

## [2026.1020.1](https://github.com/usadamasa/agents-daemon/compare/2026.1020.0...2026.1020.1) - 2026-10-20

- go-arch-lint の走査から .claude/ を外し、別セッションの worktree があっても task lint が通るようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/188
- 依存の DAG を pane にレーンで描き、band から図を外す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/192

## [2026.1020.0](https://github.com/usadamasa/agents-daemon/compare/2026.1019.1...2026.1020.0) - 2026-10-20

- ratelimit の fresh で書き込みとの競合による数秒の負の age を許容する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/174
- chore(rexcli): rex preview.16 に追従し marker を確かめ直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/178
- doctor に rex の api_revision を取り込み、--json のグローバルオプションを足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/183
- 上限の出来事を limit-events/ に残し、modes / size で block の高さと screen を doctor に出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/185
- パーキングのメモを見せる面に溜まったものを刈り込めるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/186

## [2026.1019.1](https://github.com/usadamasa/agents-daemon/compare/2026.1019.0...2026.1019.1) - 2026-10-19

- /board の行を枠なしにし、選んだ項目の詳細と操作を枠で囲む by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/168
- 待っているノードを idle の節に分け、要約の無いセッションに名前を出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/170

## [2026.1019.0](https://github.com/usadamasa/agents-daemon/compare/2026.1018.11...2026.1019.0) - 2026-10-19

- feat(board): status --board の JSON に依存の DAG を載せる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/163
- feat(board): 止まっているノードを根にした依存の木を dock の pane に描く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/164
- feat(band): 入力欄の上の band に依存の DAG とパーキングのメモの 1 行を出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/165

## [2026.1018.11](https://github.com/usadamasa/agents-daemon/compare/2026.1018.10...2026.1018.11) - 2026-10-18

- lint で gofmt のずれを拾い、housekeeping_test.go を整形する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/149
- domain から config への依存を外し、Classifier の組み立てを呼び出し側へ戻す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/150
- リポジトリの外なら cwd を鍵にする規則を Place.Key の 1 箇所にまとめる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/151
- パーキングのメモを入力欄の上の band に出し、時刻を JST で見せる (#121 段 7) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/153
- セッションをまたぐ辺を書く・消す・一覧する CLI (edge add|rm|list) を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/154
- ボードのカードに branch ではなくセッション名を出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/155
- タスクの無いセッションのカードに今の作業を出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/156
- cmd/agents-daemon を root の登録だけにし、コマンドの組み立てを機能ごとの cli パッケージへ移す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/158
- タスクのボードの経路の出来事を domain ごとのログに出す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/159
- パーキングのものを docs と CLI で「件」から「メモ」と呼び直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/160

## [2026.1018.10](https://github.com/usadamasa/agents-daemon/compare/2026.1018.9...2026.1018.10) - 2026-10-18

- ボードにパーキングの列と操作を足す (#121 段 6) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/147

## [2026.1018.9](https://github.com/usadamasa/agents-daemon/compare/2026.1018.8...2026.1018.9) - 2026-10-18

- パーキングロットにメモを置く park tool と status 行のメモの数を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/143

## [2026.1018.8](https://github.com/usadamasa/agents-daemon/compare/2026.1018.7...2026.1018.8) - 2026-10-18

- chore: Claude Code が生成する tsconfig.json を ignore する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/131
- パーキングの件を park add / set / list で保存する (#121 段 4) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/135
- cmd/agents-daemon の責務の置き場を見直す (#121) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/136

## [2026.1018.7](https://github.com/usadamasa/agents-daemon/compare/2026.1018.6...2026.1018.7) - 2026-10-18

- feat(board): タスクのボードを repo の行と状態の列で mod に描く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/128

## [2026.1018.6](https://github.com/usadamasa/agents-daemon/compare/2026.1018.5...2026.1018.6) - 2026-10-18

- feat(domain): cwd から私用と業務を判定する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/123
- refactor(cmd): status と statusline の本体を internal へ移す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/125
- feat(tasklog): PostToolUse hook でセッションのタスクを記録する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/126

## [2026.1018.5](https://github.com/usadamasa/agents-daemon/compare/2026.1018.4...2026.1018.5) - 2026-10-18

- refactor: sessionstate を rate-limits と context の書式ごとに分ける by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/117
- chore(metrics): go-arch-metrics を 2026.1018.3 に上げ、spm-go を外して測り直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/119
- chore(deps): go mod tidy で go.sum の使わない go-arch-metrics の行を消す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/120

## [2026.1018.4](https://github.com/usadamasa/agents-daemon/compare/2026.1018.3...2026.1018.4) - 2026-10-18

- fix(rexcli): rex の自動更新で旧 build が消えても rex を引き直して続ける by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/110
- feat(doctor): rex CLI の応答の形の点検を自分の block で行う節を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/111
- feat(monitor): record の kind / msg を出し、利用者が答える prompt が開いた pane へは再開を送らない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/113

## [2026.1018.3](https://github.com/usadamasa/agents-daemon/compare/2026.1018.2...2026.1018.3) - 2026-10-18

- docs(skills): agents-daemon skill の SKILL.md を症状表と references の表に絞る by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/105
- fix(hooks): prune-worktrees.sh に実行ビットを付ける by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/109

## [2026.1018.2](https://github.com/usadamasa/agents-daemon/compare/2026.1018.1...2026.1018.2) - 2026-10-18

- feat: 放置された Claude Code の worktree の回収を plugin へ移す (prune-worktrees) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/103

## [2026.1018.1](https://github.com/usadamasa/agents-daemon/compare/2026.1018.0...2026.1018.1) - 2026-10-18

- docs(setup): dream forget の excludedCommands の行を先頭固定の形にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/100
- chore: 旧 cc-dream の state の移行スクリプトと bats を消す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/102

## [2026.1018.0](https://github.com/usadamasa/agents-daemon/compare/2026.1017.0...2026.1018.0) - 2026-10-18

- docs: daemon の役割を「セッションの中からはできないことを担う土台」に書き直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/85
- docs: md の句読点を全角の「。、」へ揃える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/92
- style: Go・sh・設定ファイルの句読点を全角の「。、」へ揃える by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/93
- rexcli のテストを振る舞い単位に畳み、配線と写像でファイルを分ける by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/94
- Pane.TerminalID を PaneID に統合する (#73) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/95
- capture の読み取り範囲と block の高さの下限を実測に合わせる (#73) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/96
- feat: cc-dream (harvest / mine / stage / adopt / forget) と dream skill を plugin に取り込む by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/98

## [2026.1017.0](https://github.com/usadamasa/agents-daemon/compare/2026.1016.0...2026.1017.0) - 2026-10-17

- ci: GitHub Actions の固定を pinact から gh-actions-lock へ移行する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/67
- docs: rex の症状表に server の資源上限の行を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/70
- herdr のサポートを廃止して rex 専用にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/71
- 開発ツールの管理を aqua から nix の devShell へ移す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/72
- docs: multiplexer.Client を残す理由を doc comment に書く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/74
- rex preview.15 の program_status の自己申告に合わせ、前景にいない process の record を使わない by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/76
- rex の更新に追従する maintainer 用 skill (changelog と rex-premise marker の突き合わせ) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/81
- daemon から compact の自動化と prompt cache の追跡を外し、利用上限からの再開だけにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/83

## [2026.1016.0](https://github.com/usadamasa/agents-daemon/compare/2026.1011.1...2026.1016.0) - 2026-10-16

- ci: 全ジョブ成功時に ci-status-check を success にする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/57
- docs: Claude Code 2.1.290〜2.1.299 の点検に沿って references を直す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/61
- feat: Claude Code の更新に追従する skill と cc-premise marker を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/63
- docs: rex の情報源に superlogical の MCP を足す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/65

## [2026.1011.1](https://github.com/usadamasa/agents-daemon/compare/2026.1011.0...2026.1011.1) - 2026-10-11

- idle compact が送らなかった理由を inspect とログで追えるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/55

## [2026.1011.0](https://github.com/usadamasa/agents-daemon/compare/2026.1010.3...2026.1011.0) - 2026-10-11

- feat: peer-sessions skill を plugin に移し、peer messaging の診断を doctor と setup に持たせる (#35 フェーズ 3) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/53

## [2026.1010.3](https://github.com/usadamasa/agents-daemon/compare/2026.1010.2...2026.1010.3) - 2026-10-10

- feat: herdr-claude-title.sh を plugin の herdr-title hook に移す (#35 フェーズ 2 の前半) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/48
- feat: herdr の session_id を agent_session ではなく statusline の sidecar から引く (#35 フェーズ 2 の後半) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/51

## [2026.1010.2](https://github.com/usadamasa/agents-daemon/compare/2026.1010.1...2026.1010.2) - 2026-10-10

- docs: plugin 更新後にセッションを開き直さず daemon を入れ替える手順を書く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/43
- simulate を rex でも使えるようにする by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/45
- feat: statusline を agents-daemon statusline サブコマンドに移す (#35 フェーズ 4) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/47

## [2026.1010.1](https://github.com/usadamasa/agents-daemon/compare/2026.1010.0...2026.1010.1) - 2026-10-10

- fix(detect): transient の判定を Claude Code の API Error 行に限る by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/41

## [2026.1010.0](https://github.com/usadamasa/agents-daemon/compare/2026.0930.0...2026.1010.0) - 2026-10-10

- docs: dream で AGENTS.md の重複を削り、リリース後の plugin 更新を書く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/32
- rex に対応する: 多重化ツールを抽象化し herdr と rex の backend を置く by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/36

## [2026.0930.0](https://github.com/usadamasa/agents-daemon/compare/2026.0929.0...2026.0930.0) - 2026-09-30

- fix: idle compact と cache の状態を daemon が transcript から求める by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/25

## [2026.0929.0](https://github.com/usadamasa/agents-daemon/compare/2026.0928.0...2026.0929.0) - 2026-09-29

- idle compact: prompt cache の失効前に離席中の pane を compact する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/22

## [2026.0928.0](https://github.com/usadamasa/agents-daemon/compare/2026.0927.2...2026.0928.0) - 2026-09-28

- TTL guard: cache 失効後の最初の prompt を 1 回止める (#11) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/19

## [2026.0927.2](https://github.com/usadamasa/agents-daemon/compare/2026.0927.1...2026.0927.2) - 2026-09-27

- feat: ingest-stop で Stop hook から prompt cache の状態を cache/ へ写す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/16
- feat: daemon が cache の失効を知った上で prompt を送る (ack マーカー・ログ・status) by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/18

## [2026.0927.1](https://github.com/usadamasa/agents-daemon/compare/2026.0927.0...2026.0927.1) - 2026-09-27

- feat: ingest-statusline で statusline の書き出しを plugin のバイナリへ移す by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/14

## [2026.0927.0](https://github.com/usadamasa/agents-daemon/compare/2026.0926.01...2026.0927.0) - 2026-09-27

- setup skill を追加する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/4
- README: plugin install コマンドの marketplace 名を実態に合わせる by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/5
- feat: tagpr でリリース PR を作る by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/7

## [2026.0926.01](https://github.com/usadamasa/agents-daemon/commits/2026.0926.01) - 2026-09-26

- claude-auto-retry を agents-daemon plugin として移植する by @usadamasa in https://github.com/usadamasa/agents-daemon/pull/1
