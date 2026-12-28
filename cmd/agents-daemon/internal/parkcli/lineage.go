package parkcli

import (
	"strings"
	"time"

	"github.com/usadamasa/agents-daemon/internal/eventlog"
	"github.com/usadamasa/agents-daemon/internal/lineage"
	"github.com/usadamasa/agents-daemon/internal/parking"
	"github.com/usadamasa/agents-daemon/internal/protocol"
	"github.com/usadamasa/agents-daemon/internal/spawn"
)

// operatingSessionEnv は Claude Code が Bash ツールの環境に入れる、そのセッション自身の ID。起こした側のセッションを
// 決める唯一の情報源にする。stdin の session_id はアプリの固定の名前のこともあるので使わない。
// cc-premise: 2.1.314 bash-env Bash ツールの環境に CLAUDE_CODE_SESSION_ID が入る
const operatingSessionEnv = "CLAUDE_CODE_SESSION_ID"

// operatingSession はコマンドを打ったセッションの ID。セッションの外 (依存図のアプリ) から打たれたら空。
func operatingSession(getenv func(string) string) string {
	return strings.TrimSpace(getenv(operatingSessionEnv))
}

// recordSpawn は spawn が起こしたセッション res と、起こした側のセッション parent の組を書く (lineage)。claude が前景に
// なるのを待ち切れたときも、セッションはできているので書く。
func recordSpawn(stateDir, parent string, req spawn.Request, res spawn.Result, now time.Time) {
	via := lineage.ViaSpawn
	if req.ForkFrom != "" {
		via = lineage.ViaFork
	}
	recordLineage(stateDir, "spawn", lineage.Record{Parent: parent, Child: res.SessionID, Via: via}, now)
}

// recordHand は park hand が渡した先と、渡した側のセッション parent の組を書く (lineage)。書くのはメモが handed に
// なり、宛先のセッションが分かるとき。open に戻したメモはもう一度渡せるので書かない。自分へ渡したメモも、ほかの
// セッションへ渡していないので書かない。
func recordHand(stateDir, parent string, req protocol.ParkHandRequest, res protocol.ParkHandResult, now time.Time) {
	if res.Status != parking.StatusHanded || res.To == "" || res.To == parent {
		return
	}
	recordLineage(stateDir, "hand", lineage.Record{Parent: parent, Child: res.To, Via: lineage.ViaHand, Memo: req.ID}, now)
}

// recordLineage は組を書く。書けなくても呼び手の操作は止めず (セッションはもう起きていて、error にすると呼び手が
// 起こし直す)、理由を出来事のログに残す。
func recordLineage(stateDir, op string, rec lineage.Record, now time.Time) {
	if err := lineage.New(stateDir).Put(rec, now); err != nil {
		_ = eventlog.Record(stateDir, "", "lineage.failed", []string{kv("op", op), kv("child", rec.Child), kv("reason", err)}, now)
	}
}
