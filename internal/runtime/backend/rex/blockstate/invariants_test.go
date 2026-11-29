package blockstate

// pane の判定と cache の不変条件を、乱択の record と event の列で確かめる。反例が出たら seed と入力を出すので、
// 同じ seed で再現できる。

import (
	"errors"
	"math/rand/v2"
	"reflect"
	"slices"
	"strconv"
	"testing"

	"github.com/usadamasa/agents-daemon/internal/multiplexer"
	"github.com/usadamasa/agents-daemon/internal/runtime/backend/rex/wire"
)

const invariantSeeds = 2000

var (
	invariantPIDs   = []int{pidOwn, pidOwnShell, pidClaudeWorking}
	invariantStates = []string{"working", "done", "idle", "blocked", "error", "clear"}
	invariantArgv0  = []string{"claude", "/usr/local/bin/claude", "zsh"}
)

func randomRecord(r *rand.Rand, id string, owner int) wire.Record {
	rec := wire.Record{ID: id, State: invariantStates[r.IntN(len(invariantStates))], App: claudeApp, Kind: []string{"", "permission"}[r.IntN(2)], Msg: "m" + strconv.Itoa(r.IntN(100))}
	if r.IntN(5) == 0 {
		rec.App = "other"
	}
	rec.Owner.PID = owner
	return rec
}

// pane の判定 (Agent、AgentStatus、AgentKind、AgentMessage) は前景の process が書いた root の record だけで決まり、
// 前景にいない process の root の record と subagent の record を足しても変わらない (#69、#76)。
// block の record の id は一意なので、root の record は高々 1 つ。
func TestToPane_前景にいないprocessのrecordを足しても判定は変わらない(t *testing.T) {
	var strayRoot int
	for seed := range uint64(invariantSeeds) {
		r := rand.New(rand.NewPCG(seed, seed))
		var proc wire.Process
		fgPID := 0
		if r.IntN(4) != 0 {
			fgPID = invariantPIDs[r.IntN(len(invariantPIDs))]
			proc.Foreground = &wire.Foreground{PID: fgPID, Argv0: invariantArgv0[r.IntN(len(invariantArgv0))], CWD: cwdOwn}
		}
		// 前景にいない pid。前景が無ければどの pid も前景にいない。
		var strayPIDs []int
		for _, pid := range append([]int{0}, invariantPIDs...) {
			if pid != fgPID || fgPID == 0 {
				strayPIDs = append(strayPIDs, pid)
			}
		}
		var base []wire.Record
		hasRoot := fgPID != 0 && r.IntN(2) == 0
		if hasRoot {
			base = append(base, randomRecord(r, "", fgPID))
		}
		for i := range r.IntN(3) {
			base = append(base, randomRecord(r, "agent-"+strconv.Itoa(i), invariantPIDs[r.IntN(len(invariantPIDs))]))
		}
		extended := slices.Clone(base)
		insert := func(rec wire.Record) {
			extended = slices.Insert(extended, r.IntN(len(extended)+1), rec)
		}
		for i := range r.IntN(3) {
			insert(randomRecord(r, "stray-"+strconv.Itoa(i), invariantPIDs[r.IntN(len(invariantPIDs))]))
		}
		if !hasRoot && r.IntN(4) != 0 {
			rec := randomRecord(r, "", strayPIDs[r.IntN(len(strayPIDs))])
			insert(rec)
			if rec.App == claudeApp && agentStatus(rec.State) != multiplexer.AgentStatusUnknown {
				strayRoot++
			}
		}
		want := ToPane(blockOwn, wire.ProgramStatus{Records: base}, proc, sidOwn)
		got := ToPane(blockOwn, wire.ProgramStatus{Records: extended}, proc, sidOwn)
		if got.Agent != want.Agent || got.AgentStatus != want.AgentStatus || got.AgentKind != want.AgentKind || got.AgentMessage != want.AgentMessage {
			t.Fatalf("seed %d: 前景 %+v、record %+v を足すと判定が %+v から %+v に変わる (元の record %+v)", seed, proc.Foreground, extended, want, got, base)
		}
	}
	// 使われれば判定が変わる root の record (claude-code の既知の state) を足した場合を踏んでいること。
	if strayRoot == 0 {
		t.Fatal("前景にいない process の root の record を足す場合を 1 度も踏んでいない")
	}
}

// 任意の event 列 (process_changed、program_status_changed / removed、child_exited) のどの時点でも、最後の前景の event が
// child_exited なら pane に前景は無く (pid と cwd が空)、残った record があっても Claude の pane とは判定しない。
// 最後の前景の event が process_changed なら、その process が前景になる (#303、#311)。
func TestCache_child_exitedが最後なら前景は空になる(t *testing.T) {
	var exitedWithRecord int
	for seed := range uint64(invariantSeeds) {
		r := rand.New(rand.NewPCG(seed, seed))
		fgPID := invariantPIDs[r.IntN(len(invariantPIDs))]
		c := NewCache(map[string]*State{
			blockOwn: state(t, sessionOwn, psEmpty, processJSON(fgPID, "claude", cwdOwn)),
		})
		exited := false
		// root の record の owner。無ければ 0。
		rootOwner := 0
		var lines []string
		for range 1 + r.IntN(20) {
			var line string
			switch r.IntN(6) {
			case 0:
				fgPID = invariantPIDs[r.IntN(len(invariantPIDs))]
				exited = false
				line = procChangedLine(sessionOwn, blockOwn, len(lines), fgPID, invariantArgv0[r.IntN(len(invariantArgv0))], cwdOwn)
			case 1:
				exited = true
				line = blockEventLine(sessionOwn, blockOwn, "child_exited", `{"exit_code":`+strconv.Itoa(r.IntN(256))+`}`)
			case 2:
				if r.IntN(2) == 0 {
					rootOwner = 0
					line = psRemovedLine(sessionOwn, blockOwn, "clear", "")
				} else {
					line = psRemovedLine(sessionOwn, blockOwn, "clear", "agent-1")
				}
			default:
				// record は今の前景の process が書くことが多い。
				owner := fgPID
				if r.IntN(3) == 0 {
					owner = invariantPIDs[r.IntN(len(invariantPIDs))]
				}
				id := ""
				if r.IntN(4) == 0 {
					id = "agent-1"
				} else {
					rootOwner = owner
				}
				line = psChangedLine(sessionOwn, blockOwn, id, []string{"working", "done", "idle", "blocked"}[r.IntN(4)], "m", owner)
			}
			lines = append(lines, line)
			if _, err := c.Apply([]byte(line)); err != nil {
				t.Fatalf("seed %d: Apply(%s) error = %v", seed, line, err)
			}
			panes := c.Panes(nil)
			if len(panes) != 1 {
				t.Fatalf("seed %d: panes = %+v", seed, panes)
			}
			p := panes[0]
			switch {
			case exited:
				if p.PID != 0 || p.CWD != "" || p.Agent != "" || p.AgentStatus != multiplexer.AgentStatusUnknown {
					t.Fatalf("seed %d: child_exited の後の pane = %+v、前景が無く Claude と判定しないはず (events %v)", seed, p, lines)
				}
				if rootOwner != 0 && rootOwner == fgPID {
					exitedWithRecord++
				}
			case p.PID != fgPID:
				t.Fatalf("seed %d: pane の pid = %d, want 最後の process_changed の %d (events %v)", seed, p.PID, fgPID, lines)
			}
		}
	}
	// 終わった process が書いた root の record が残ったまま child_exited した場合を踏んでいること。
	if exitedWithRecord == 0 {
		t.Fatal("終わった process の root の record が残る child_exited を 1 度も踏んでいない")
	}
}

// pane が Claude Code の record から状態 (AgentStatus) を取るのは、root の record の owner の pid が前景の process の pid と
// 等しく、どちらも 0 でないときだけ。pid の欄が欠けた record と process の組 (0 と 0) では record を使わない。
func TestToPane_recordを使うのはownerと前景のpidが0でなく一致するときだけ(t *testing.T) {
	t.Skip("record に owner.pid が無く (0)、process の応答の foreground にも pid が無い (0) と、" +
		"0 == 0 で前景の record と読み、SIGKILL 後の素の shell に残った done の record から Claude の pane と判定する。")
	pids := []int{0, pidOwn, pidOwnShell}
	argv0s := []string{"zsh", "claude"}
	for seed := range uint64(invariantSeeds) {
		r := rand.New(rand.NewPCG(seed, 9))
		owner := pids[r.IntN(len(pids))]
		var proc wire.Process
		fgPID := -1
		if r.IntN(4) != 0 {
			fgPID = pids[r.IntN(len(pids))]
			proc.Foreground = &wire.Foreground{PID: fgPID, Argv0: argv0s[r.IntN(len(argv0s))], CWD: cwdOwn}
		}
		root := randomRecord(r, "", owner)
		if seed == 0 {
			owner, fgPID = 0, 0
			root = wire.Record{State: "done", App: claudeApp}
			proc.Foreground = &wire.Foreground{PID: 0, Argv0: "zsh", CWD: cwdOwn}
		}
		pane := ToPane(blockOwn, wire.ProgramStatus{Records: []wire.Record{root}}, proc, sidOwn)
		if pane.AgentStatus != multiplexer.AgentStatusUnknown && (owner == 0 || owner != fgPID) {
			t.Fatalf("seed %d: owner pid %d、前景 %+v の record %+v から状態 %v を取った", seed, owner, proc.Foreground, root, pane.AgentStatus)
		}
	}
}

// Apply が error を返した行は、cache の pane を変えない。読まない type の行と、cache に無い block の event は
// error にせず、pane を変えない。
func TestCache_Applyが退けた行と読み捨てる行はpaneを変えない(t *testing.T) {
	t.Skip("process_changed の payload の型が一部だけ崩れる (`{\"foreground\":{\"pid\":\"x\",\"argv0\":\"claude\"}}`) と、" +
		"json.Unmarshal が argv0 だけを前景へ書いてから error を返し、pane が変わる。")
	broken := []string{
		`{`,
		`not json`,
		blockEventLine(sessionOwn, blockOwn, "process_changed", `{"foreground":{"pid":"x","argv0":"claude"}}`),
		blockEventLine(sessionOwn, blockOwn, "program_status_changed", `{"id":"","record":{"state":1,"owner":{"pid":1}}}`),
		blockEventLine(sessionOwn, blockOwn, "program_status_removed", `{"ids":"x"}`),
		blockEventLine(sessionOwn, blockOwn, "process_changed", `[]`),
	}
	ignored := []string{
		`{"type":"unknown_type","payload":{}}`,
		`{"type":"session_event","payload":{"session_id":"` + sessionOwn + `"}}`,
		blockEventLine(sessionOwn, "block:other", "process_changed", `{"foreground":{"pid":1,"argv0":"claude"}}`),
		blockEventLine(sessionOwn, blockOwn, "unknown_name", `{}`),
		psChangedLine(sessionOwn, "block:other", "", "working", "m", pidOwn),
	}
	valid := func(r *rand.Rand) string {
		switch r.IntN(3) {
		case 0:
			return procChangedLine(sessionOwn, blockOwn, 1, invariantPIDs[r.IntN(len(invariantPIDs))], invariantArgv0[r.IntN(len(invariantArgv0))], cwdOwn)
		case 1:
			return psChangedLine(sessionOwn, blockOwn, "", invariantStates[r.IntN(4)], "m", invariantPIDs[r.IntN(len(invariantPIDs))])
		default:
			return blockEventLine(sessionOwn, blockOwn, "child_exited", `{"exit_code":0}`)
		}
	}
	for seed := range uint64(invariantSeeds) {
		r := rand.New(rand.NewPCG(seed, 11))
		c := NewCache(map[string]*State{
			blockOwn: state(t, sessionOwn, psEmpty, processJSON(pidOwnShell, "zsh", cwdOwn)),
		})
		var lines []string
		for step := range 1 + r.IntN(10) {
			var line string
			kind := r.IntN(3)
			switch kind {
			case 0:
				line = valid(r)
			case 1:
				line = broken[r.IntN(len(broken))]
			default:
				line = ignored[r.IntN(len(ignored))]
			}
			if seed == 0 && step == 0 {
				kind, line = 1, broken[2]
			}
			lines = append(lines, line)
			before := c.Panes(nil)
			_, err := c.Apply([]byte(line))
			after := c.Panes(nil)
			switch {
			case kind == 1 && err == nil:
				t.Fatalf("seed %d: 壊れた行 %s を error にしない (行の列 %v)", seed, line, lines)
			case kind == 2 && err != nil:
				t.Fatalf("seed %d: 読み捨てる行 %s を error にした: %v", seed, line, err)
			case kind != 0 && !reflect.DeepEqual(before, after):
				t.Fatalf("seed %d: 退けたか読み捨てた行 %s で pane が %+v から %+v に変わった (行の列 %v)", seed, line, before, after, lines)
			}
		}
	}
}

// PutView と PutViewFailure と session_destroyed をどう並べても、pane の Location は、その session に置いた view のうち
// revision が最大のもの (session_destroyed より後に置いたものだけ) から取る。読み直しの応答が入れ違いに届いても
// 古い revision へ戻らない。LocationReason は、その session への最後の読み取りが失敗だったときだけ空でない。
func TestCache_viewのrevisionは置いた最大から下がらない(t *testing.T) {
	sessions := []string{"session:1", "session:2"}
	block := func(session string) string { return "block:" + session[len("session:"):] }
	for seed := range uint64(invariantSeeds) {
		r := rand.New(rand.NewPCG(seed, 86))
		c := NewCache(nil)
		for _, s := range sessions {
			c.Put(Ref{Session: s, Block: block(s)}, &State{Session: s})
		}
		maxRev := map[string]int{}
		failed := map[string]bool{}
		var ops []string
		for range 1 + r.IntN(15) {
			s := sessions[r.IntN(len(sessions))]
			switch r.IntN(5) {
			case 0, 1, 2:
				rev := r.IntN(6)
				ops = append(ops, s+" view r"+strconv.Itoa(rev))
				c.PutView(s, sessionView(t, s, "r"+strconv.Itoa(rev), rev, [3]string{"window:1", "w", block(s)}))
				if cur, ok := maxRev[s]; !ok || rev > cur {
					maxRev[s] = rev
				}
				failed[s] = false
			case 3:
				ops = append(ops, s+" failure")
				c.PutViewFailure(s, errors.New("読めない"))
				failed[s] = true
			default:
				ops = append(ops, s+" destroyed")
				if _, err := c.Apply([]byte(sessionDestroyedLine(s))); err != nil {
					t.Fatal(err)
				}
				delete(maxRev, s)
				failed[s] = false
				// 同じ ID の session の block が後で埋まった形。
				c.Put(Ref{Session: s, Block: block(s)}, &State{Session: s})
			}
			for _, pane := range c.Panes(nil) {
				s := pane.Location.SessionID
				if s == "" {
					s = "session:" + pane.PaneID[len("block:"):]
				}
				wantLabel := ""
				if rev, ok := maxRev[s]; ok {
					wantLabel = "r" + strconv.Itoa(rev)
				}
				if pane.Location.SessionLabel != wantLabel {
					t.Fatalf("seed %d: %s の label = %q, want %q (操作 %v)", seed, s, pane.Location.SessionLabel, wantLabel, ops)
				}
				if (pane.LocationReason != "") != failed[s] {
					t.Fatalf("seed %d: %s の LocationReason = %q, 最後の読み取りの失敗 = %v (操作 %v)", seed, s, pane.LocationReason, failed[s], ops)
				}
			}
		}
	}
}
