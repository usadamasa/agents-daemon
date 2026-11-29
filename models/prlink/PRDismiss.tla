-------------------------- MODULE PRDismiss --------------------------
(* PRLink の人の操作のうち、pr:P → sid:A を消す経路を `task dismiss` (depscli の dismissRef) に差し替えたモデル。
   PRLink の状態と daemon の tick はそのまま使う。

   - dismissRef は写しが済んだ状態の P にだけ通る。edges/.lock の中で P を端点に持つ辺を全部消し (RemoveByEndpoint)、
     ロックを離した後に、消した辺の sid: と P を出した記録のあるセッションとの組を「導かない」と記録する (Decline)。
     SplitDecline が TRUE なら以前の実装で、消すのと記録するのが別のステップ (WriteDecline) になる。FALSE なら
     同じロックの中で記録する (edge の Remove と同じ形)。
   - 消した後の P はどの辺にも無い。そこから導き直す経路は記録で導く形 (ByRecord) の Alone だけで、refpoll の
     lonePRs と anchorAlone に当たる。ByRecord が FALSE の cfg は、PRLinkSplitDecline.cfg と同じ交錯がこの経路で
     起きるかを見るための比べ。 *)
EXTENDS PRLink

DismissRef ==
  Human(/\ cache \in Done
        /\ OnEdge(prTask, prOwn, prSid)
        /\ prSid' = None /\ prTask' = FALSE /\ prOwn' = FALSE /\ selfBefore' = FALSE
        /\ humanRm' = TRUE
        /\ rmHeld' = TRUE
        /\ declined' = (declined \/ ~SplitDecline)
        /\ pending' = (pending \/ SplitDecline)
        /\ UNCHANGED <<remote, cache, live, onBranch, chance, loopSeen, daemonLoop>>
        /\ UNCHANGED Daemon)

DismissNext ==
  \/ Tick \/ Expire \/ OtherLocate \/ Merge \/ Close \/ End
  \/ WriteDecline \/ ForgetDecline
  \/ Switch \/ ToggleTask \/ AddOwn \/ AddSelfBefore \/ AddManual
  \/ DismissRef

DismissSpec == Init /\ [][DismissNext]_vars

=============================================================================
