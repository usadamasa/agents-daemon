---------------------------- MODULE TaskDir ----------------------------
(* タスクの記録を書く hook (tasklog の Ingest) と、daemon の掃除 (tasklog の Prune) が、セッションのディレクトリ
   tasks/<session_id>/ を交錯して作る・消す手順を写したモデル。

   - Ingest は statefile.WriteFileAtomic で書く。ディレクトリを MkdirAll で作り (IMkdir)、別の呼び出しで一時ファイルを
     CreateTemp で作って rename する (ICreate)。CreateTemp が ENOENT で失敗すると hook はその記録を落として exit 0 で
     終える (depscli の ingest-task)。
   - Prune は期限の過ぎたファイルを消した後、ディレクトリが空なら os.Remove で消す (pruneSession。PruneDir)。期限の
     過ぎたファイルを消す段は、ここでは「始まりの時点でディレクトリは空」に縮める。
   - Mode が "none" なら今の実装。"retry" は CreateTemp の ENOENT で MkdirAll からやり直す案 (1 回だけ)。"lock" は
     tasks/.lock (セッションのディレクトリの外) を Ingest の MkdirAll から rename までと、Prune の空のディレクトリの削除で
     取る案。
   - 掃除は 1 時間ごとなので、1 回の書き込みの間に Prune が走る回数は MaxPrunes で抑える。 *)
EXTENDS Naturals

CONSTANTS
  Mode,      \* "none" | "retry" | "lock"
  MaxWrites, \* hook の書き込みの回数
  MaxPrunes  \* Prune の回数

ASSUME Mode \in {"none", "retry", "lock"}

VARIABLES
  dir,      \* セッションのディレクトリがあるか
  files,    \* ディレクトリの記録のファイルの数
  ipc,      \* Ingest の段: idle / made (MkdirAll の後)
  retried,  \* 今の Ingest がやり直したか
  lock,     \* tasks/.lock を持つ主体: none / ingest / prune
  writes,   \* 始めた書き込みの数
  prunes,   \* Prune の回数
  lost      \* hook が記録を落としたか

vars == <<dir, files, ipc, retried, lock, writes, prunes, lost>>

TypeOK ==
  /\ dir \in BOOLEAN /\ files \in 0..MaxWrites
  /\ ipc \in {"idle", "made"} /\ retried \in BOOLEAN
  /\ lock \in {"none", "ingest", "prune"}
  /\ writes \in 0..MaxWrites /\ prunes \in 0..MaxPrunes /\ lost \in BOOLEAN

\* 期限の過ぎた記録を消し終えて、ディレクトリが空のまま残っている。
Init ==
  /\ dir = TRUE /\ files = 0
  /\ ipc = "idle" /\ retried = FALSE /\ lock = "none"
  /\ writes = 0 /\ prunes = 0 /\ lost = FALSE

\* MkdirAll。lock なら tasks/.lock を取ってから。
IMkdir ==
  /\ ipc = "idle" /\ writes < MaxWrites
  /\ Mode = "lock" => lock = "none"
  /\ lock' = IF Mode = "lock" THEN "ingest" ELSE lock
  /\ dir' = TRUE /\ ipc' = "made" /\ writes' = writes + 1 /\ retried' = FALSE
  /\ UNCHANGED <<files, prunes, lost>>

\* CreateTemp と rename。ディレクトリが無ければ ENOENT。
ICreate ==
  /\ ipc = "made"
  /\ IF dir
       THEN /\ files' = files + 1 /\ ipc' = "idle"
            /\ lock' = IF Mode = "lock" THEN "none" ELSE lock
            /\ UNCHANGED <<dir, retried, lost>>
       ELSE IF Mode = "retry" /\ ~retried
              THEN /\ dir' = TRUE /\ retried' = TRUE  \* MkdirAll からやり直す
                   /\ UNCHANGED <<files, ipc, lock, lost>>
              ELSE /\ lost' = TRUE /\ ipc' = "idle"
                   /\ lock' = IF Mode = "lock" THEN "none" ELSE lock
                   /\ UNCHANGED <<dir, files, retried>>
  /\ UNCHANGED <<writes, prunes>>

\* 空のディレクトリを消す。中身があれば os.Remove は失敗する。lock なら tasks/.lock を取ってから (1 ステップで取って離す)。
PruneDir ==
  /\ prunes < MaxPrunes
  /\ Mode = "lock" => lock = "none"
  /\ prunes' = prunes + 1
  /\ dir' = (dir /\ files > 0)
  /\ UNCHANGED <<files, ipc, retried, lock, writes, lost>>

Next == IMkdir \/ ICreate \/ PruneDir

Spec == Init /\ [][Next]_vars

\* hook が書こうとした記録を落とさない。
NoLostWrite == ~lost

=============================================================================
