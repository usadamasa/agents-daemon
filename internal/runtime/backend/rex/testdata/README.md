# rex の実測 fixture

rex の応答をそのまま置く。ディレクトリ名は `<実測の日付>_rex-<版>_cc-<Claude Code の版>`。
rex の `<版>` は Mac の app の版で、下の `rex-premise` marker の `<version>` と同じ数列で書く。
1.0 からは `RexVersion` の `1.0.0`、それより前は changelog の `preview.30` の形。
Server & CLI の版 (`rex_version`) は書かない。
2026-11-17 より前の応答は rex の CLI で取った。CLI は control API の応答をそのまま出すので、daemon はどれも API の応答として読む。
実測に無い形 (owner の欠けた record など) はテストの Go のコードに直接書き、ここには置かない。
応答の取り方は `.claude/skills/catching-up-with-rex-changelog/references/api-checks.md` にある。

<!-- rex-premise: 1.0.0 program_status 2026-10-17 の record は Claude Code の自己申告だけ -->
<!-- rex-premise: 1.0.0 api 2026-10-18 の program_status / process は doctor の点検 (premise) が読む形 -->
<!-- rex-premise: 1.0.0 api 2026-10-20 の modes.json は preview.16 で増えた method の応答、size.json は PaneGeometry が読む rows / columns -->
<!-- rex-premise: preview.30 api 2026-10-20 の server_status.json は server.status の応答で api_revision を持つ。tailscale の object (DNS 名とアカウント) は落としてある -->
<!-- rex-premise: preview.30 api 2026-10-24 の block-inspect.json は describe_block の応答に session_id を足した形で、api.methods の一覧の基準 (次回の増減をこれと diff する)。api_revision 6 で blob_read が増え、format と selection_copied の schema が変わった -->
<!-- rex-premise: preview.30 api 2026-10-25 の api-list.json は api list --json の応答で、server の method 一覧の基準 (次回の増減をこれと diff する)。api_revision 7 で block の api は 2026-10-24 と同じ -->
<!-- rex-premise: 1.0.0 api 2026-10-27 の events.jsonl は event の payload を 1 行 1 event で並べたもの (events --all --json の出力と同じ形)。自分の session と使い捨ての block の分だけを抜き、process_changed の ancestors は落としてある -->
<!-- rex-premise: 1.0.0 api 2026-10-27 の events-session-new.jsonl は session new の直後の行。最初の block には block_created が来ず、session_created の後にいきなりその block の event が流れる (2026-11-18 に session.create と event_scope all の接続でも同じ) -->
<!-- rex-premise: preview.30 api 2026-11-03 の block-inspect.json と api-list.json は 2026-11-15 の基準の前の版。api_revision 10 で server に session.set_layer_state が増え、block の api は program_status_removed.reason の説明に foreground が載っただけ -->
<!-- rex-premise: preview.30 api 2026-11-15 の block-inspect.json と api-list.json は 2026-11-28 の基準の前の版。api_revision 14 で block に download_begin / upload_begin、server.status に listeners が増え、daemon が読む method と event の schema は 2026-11-03 と同じ -->
<!-- rex-premise: preview.37 api 2026-11-28 の block-inspect.json と api-list.json は 2026-12-06 の基準の前の版。api_revision 24 で server に client.undo_close / focus_history.reverse / session.transfer_window、block に ports / program_resume_records と event ports_changed / program_resume_changed が増えた。daemon は revision 14 で繋ぎ、server がその形へ訳す -->
<!-- rex-premise: 1.0.0 api 2026-12-06 の block-inspect.json と api-list.json は次回の増減の基準。api_revision 31 で server に server.pairing.open / confirm / reject / close / remove が増え、block の method と event の key は 2026-11-28 と同じ (schema の差は program_resume の欄と tunnel の Unix socket だけ) -->
<!-- rex-premise: 1.0.0 api 2026-11-18 の server-version.json は server.version の応答で、doctor の点検が rex_version、built_at、api_revision を読む -->
<!-- rex-premise: preview.25 api 2026-11-03 の events-close-working.jsonl は state=working の block を block close で閉じた行。program_status_removed も child_exited も来ず、block_closed で終わる -->

`blockstate` のテストもこの testdata を読む (`../testdata`)。実測の応答を 1 か所に置くため。

`2026-10-20_…/server_status.json` は `api call server.status` の応答から `tailscale` の object を落としてある。
公開 repo に DNS 名とアカウントを置かないためで、コードは `pid` と `api_revision` しか読まない。
