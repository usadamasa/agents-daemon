# dream の規約 (`dream.policy`)

PII の規則、skill の置き場や名前のような利用者固有の値を、dream は規約のファイルから受け取る。
この文書は、規約のファイルの指し方と形を持つ。

## config.json

`${XDG_CONFIG_HOME:-~/.config}/agents-daemon/config.json` の `dream.policy` に、規約のファイルのパスを配列で並べる。

```json
{"dream": {"policy": ["~/notes/dream-policy.json", "~/work/dream-policy.json"]}}
```

- `~/` は home、相対パスは config.json のディレクトリを起点にする。
- 個人の規約と仕事用の規約のように、別の場所のファイルを並べてよい。各ファイルの配列のフィールド (`pii`、`skillDirs` など) を
  並べた順につなぐ。PII の規則もこの順に当てる。
- キーが無ければ、dream は規約なしで動く。PII は組み込みの規則 (email、日本の携帯電話番号) だけを伏せ、
  skill の走査は Claude Code の設定ディレクトリの `skills` と project の `.claude/skills` だけ、skill 名の接頭辞は外さない。
- dream skill は `skillGuides` が空なら進まない (キーが無いときも)。skill を作る・直すときに従う規範を、
  plugin の側では決めないため。dream を使うなら、規約のファイルに `skillGuides` を書く。
- キーがあるのに config.json か規約のファイルが読めない・壊れている・未知のフィールドがあると、
  `dream harvest` と `dream mine` はエラーで止まる。PII の規則が外れたまま記録を書かないため。
  harvest は Stop hook から裏で動くので、止まったことは `${XDG_STATE_HOME:-~/.local/state}/agents-daemon/logs/dream-harvest.log` と
  `doctor` の「dream の規約」の節にだけ出る。

規約を書いた・直したら、`agents-daemon dream policy` で読めるかを確かめる (合わせた結果を JSON で出す)。

## 規約のファイル

JSON で書く。`version` だけが必須で、ほかのフィールドは省いてよい。未知のフィールドはエラーにする。

```json
{
  "version": 1,
  "pii": [{"name": "member-id", "pattern": "\\bMEM-\\d{5}\\b", "replacement": "[MEMBER-ID]"}],
  "skillNamePrefixes": ["team"],
  "skillDirs": ["~/src/example/skills"],
  "delegates": [{"topic": "settings と hook", "skill": "example:config-management"}],
  "skillGuides": [{"scope": "仕事用の skill", "skill": "example:skill-guide"}],
  "memoryHomes": [{"when": "社外に出せない情報を含む", "home": "非公開リポジトリの skill"}]
}
```

| フィールド | 読み手 | 意味 |
| ---------- | ------ | ---- |
| `version` | dream | `1` |
| `pii` | `dream harvest` | 記録の発言の欄と skill 名へ当てて伏せる規則。`pattern` は Go の正規表現で、空文字列に当たりうるものは拒む。`replacement` は展開せずそのまま置く。組み込みの規則より先に当てる。`cwd` は project を引く鍵なので伏せない |
| `skillNamePrefixes` | `dream mine` | memory 名との照合で skill 名から外す先頭の語。`team` なら、memory 名の `notes` が skill の `team-notes` に一致する |
| `skillDirs` | `dream mine`、`dream check` | `--skills-dir` の後に走査する skill の置き場 (`dream mine` は続けて project の `.claude/skills` も走査する)。相対パスは規約のファイルのディレクトリが起点 |
| `delegates` | dream skill | dream の対象外の話題と、それを担う skill |
| `skillGuides` | dream skill | skill を書くときに従う規範の skill (範囲ごと) |
| `memoryHomes` | dream skill | memory の行き先の規則。references の既定の表より先に当てる |
