-------------------------- MODULE PRDismiss --------------------------
(* PRLink の人の操作のうち、sid:A → pr:P を消す経路を `task dismiss` (depscli の dismissRef) に差し替えたモデル。
   PRLink の状態と daemon の tick はそのまま使う。

   - dismissRef は写しが済んだ状態の P にだけ通る。edges/.lock の中で P を端点に持つ辺を全部消し (RemoveByEndpoint)、
     ロックを離した後に、消した辺の sid: と P を出した記録のあるセッションとの組を「導かない」と記録する (Decline)。
     SplitDecline が TRUE なら今の実装で、消すのと記録するのが別のステップ (WriteDecline) になる。FALSE なら直し方の案で、
     同じロックの中で記録する (edge の Remove と同じ形)。
   - 済んだ P を before に持つ辺は tick の掃除で消えるので、消した後の P はどの辺にも無い。そこから導き直す経路は
     記録で導く形 (ByRecord) の Alone だけで、refpoll の lonePRs と anchorAlone に当たる。ByRecord が FALSE の cfg は、
     PRLinkSplitDecline.cfg と同じ交錯がこの経路で起きるかを見るための比べ。 *)
EXTENDS PRLink

DismissRef ==
  Human(/\ cache \in Done
        /\ (sidPr # None \/ prTask \/ prOwn)
        /\ sidPr' = None /\ prTask' = FALSE /\ prOwn' = FALSE
        /\ humanRm' = TRUE
        /\ rmHeld' = TRUE
        /\ declined' = (declined \/ ~SplitDecline)
        /\ pending' = (pending \/ SplitDecline)
        /\ UNCHANGED <<remote, cache, live, onBranch, chance, selfSeen, daemonLoop>>
        /\ UNCHANGED Daemon)

DismissNext ==
  \/ Tick \/ Expire \/ OtherLocate \/ Merge \/ End
  \/ WriteDecline \/ ForgetDecline
  \/ Switch \/ ToggleTask \/ AddOwn \/ AddManual
  \/ DismissRef

DismissSpec == Init /\ [][DismissNext]_vars

=============================================================================
