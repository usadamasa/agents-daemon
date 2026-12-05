package tasklog

// タスクの記録の不変条件 (models/handoff の TaskLog.tla の RecordsComplete) を、実物の Store へ hook の入力を goroutine で
// 交錯させて確かめる。model の側 (Claude Code) は TaskCreate と TaskList を順に呼び、その hook の入力は順序の決まらない形で
// 届く (同じターンの並列の tool)。seed が固定するのは model の呼び方と hook の並べ替えで、交錯はスケジューラが決める。
// 反例が出たら seed と呼び方を出す。反例が出たらコードを直すか挙動を正当化する。性質を弱めて通さない。

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/tasklog/record"
	"github.com/usadamasa/agents-daemon/internal/unloggedtest"
)

const (
	taskLogTraces   = 150
	taskLogMaxTasks = 5 // TaskLog.cfg の MaxTasks より広く取る
)

func TestIngest_TaskCreateの記録は乱択の交錯で失われない(t *testing.T) {
	unloggedtest.Run(t, ingestKeepsTaskCreateUnderInterleaving)
}

func ingestKeepsTaskCreateUnderInterleaving(t *testing.T) {
	base := fixture(t, "task-create-alpha")
	// 一覧の後に作られた記録を、後から動いた TaskList の hook が消しに行く形を一度は通る (通らなければ sync の保護を確かめていない)。
	listsBeforeLater := 0
	defer func() {
		if listsBeforeLater == 0 {
			t.Errorf("TaskList の後に TaskCreate が続く呼び方を一度も引かなかった (入力の生成を見直す)")
		}
	}()
	for seed := range taskLogTraces {
		r := rand.New(rand.NewPCG(uint64(seed), 4)) // #nosec G115 -- seed は非負
		s := New(t.TempDir())
		var created []string
		var calls []string
		var hooks [][]byte
		for range 2 + r.IntN(8) {
			if r.IntN(2) == 0 && len(created) < taskLogMaxTasks {
				id := strconv.Itoa(len(created) + 1)
				created = append(created, id)
				calls = append(calls, "create "+id)
				hooks = append(hooks, withTool(t, base, "TaskCreate", map[string]any{"subject": "task " + id}, map[string]any{"task": map[string]any{"id": id, "subject": "task " + id}}))
				if len(calls) > 1 && calls[len(calls)-2][:4] == "list" {
					listsBeforeLater++
				}
				continue
			}
			listed := make([]map[string]any, 0, len(created))
			for _, id := range created {
				listed = append(listed, map[string]any{"id": id, "subject": "task " + id, "status": "pending", "blockedBy": []string{}})
			}
			calls = append(calls, fmt.Sprintf("list %v", created))
			hooks = append(hooks, withTool(t, base, "TaskList", nil, map[string]any{"tasks": listed}))
		}
		r.Shuffle(len(hooks), func(i, j int) { hooks[i], hooks[j] = hooks[j], hooks[i] })

		var ready, done sync.WaitGroup
		start := make(chan struct{})
		errs := make(chan error, len(hooks))
		for _, input := range hooks {
			ready.Add(1)
			done.Add(1)
			go func() {
				defer done.Done()
				ready.Done()
				<-start
				if _, err := s.Ingest(input, t0); err != nil {
					errs <- err
				}
			}()
		}
		ready.Wait()
		close(start)
		done.Wait()
		close(errs)
		for err := range errs {
			t.Fatalf("seed %d (%v): Ingest() error = %v", seed, calls, err)
		}

		got := byID(t, s)
		for _, id := range created {
			if _, ok := got[id]; !ok {
				t.Fatalf("seed %d (%v): RecordsComplete: TaskCreate の記録 %s が失われた (残り %v)", seed, calls, id, keys(got))
			}
		}
		if len(got) != len(created) {
			t.Fatalf("seed %d (%v): 作っていないタスクの記録がある: %v", seed, calls, keys(got))
		}
	}
}

// quietStore は git を起こさずに鍵を返す Store。
func quietStore(dir string) Store {
	return Store{Dir: filepath.Join(dir, "tasks"), repoKey: func(string) string { return "/r" }}
}

// createHook と updateHook と listHook は Task 系の hook の入力。cwd は fixture のまま。
func createHook(t *testing.T, base []byte, id string) []byte {
	t.Helper()
	return withTool(t, base, "TaskCreate", map[string]any{"subject": "task " + id}, map[string]any{"task": map[string]any{"id": id, "subject": "task " + id}})
}

func updateHook(t *testing.T, base []byte, input map[string]any) []byte {
	t.Helper()
	return withTool(t, base, "TaskUpdate", input, map[string]any{"success": true})
}

func listHook(t *testing.T, base []byte, statuses map[string]string) []byte {
	t.Helper()
	ids := make([]int, 0, len(statuses))
	for id := range statuses {
		n, _ := strconv.Atoi(id)
		ids = append(ids, n)
	}
	sort.Ints(ids)
	listed := make([]map[string]any, 0, len(ids))
	for _, n := range ids {
		id := strconv.Itoa(n)
		listed = append(listed, map[string]any{"id": id, "subject": "task " + id, "status": statuses[id], "blockedBy": []string{}})
	}
	return withTool(t, base, "TaskList", map[string]any{}, map[string]any{"tasks": listed})
}

// TaskList の tool が一覧を取った後に TaskUpdate が status を変えると、2 つの hook がどちらの順で届いても、記録の status は
// TaskUpdate の後の値になる (古い一覧が status を巻き戻さない)。
func TestIngest_古いTaskListの一覧が後のTaskUpdateのstatusを巻き戻さない(t *testing.T) {
	t.Skip("一覧を取った後の TaskUpdate (status=completed) の hook が先に書き、古い一覧 (pending) の TaskList の hook が後から書くと、sync が一覧の status で上書きして completed を pending に巻き戻す。PostToolUse の hook の入力に、一覧を取った時点と更新の前後を比べる材料 (時刻、連番、順序のある tool_use_id) が無い (Claude Code の公式 docs の hooks で確認) ので、古い一覧を見分けられない")
	checkStaleList(t, []string{"in_progress", "completed"})
}

// TaskList の tool が一覧を取った後に TaskUpdate がタスクを消すと、2 つの hook がどちらの順で届いても、消したタスクの記録は
// 残らない (古い一覧が作り直さない)。
func TestIngest_古いTaskListの一覧が消したタスクを作り直さない(t *testing.T) {
	unloggedtest.Run(t, ingestStaleTaskListDoesNotRecreateDeleted)
}

func ingestStaleTaskListDoesNotRecreateDeleted(t *testing.T) {
	checkStaleList(t, []string{"deleted"})
}

// checkStaleList は、タスクを作って一覧を取り、その後に TaskUpdate で statuses のどれかにした列を、hook の両方の順で
// 書いて、記録が Claude Code の持つタスクと一致するかを見る。seed 0 は statuses の末尾の値を、更新を先に書く順で通す。
func checkStaleList(t *testing.T, statuses []string) {
	t.Helper()
	base := fixture(t, "task-create-alpha")
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 27)) // #nosec G115 -- seed は非負
		s := quietStore(t.TempDir())
		cc := map[string]string{} // Claude Code が持つタスクの status
		for i := range 1 + r.IntN(4) {
			id := strconv.Itoa(i + 1)
			mustIngestAt(t, s, createHook(t, base, id), t0)
			cc[id] = "pending"
		}
		listed := maps.Clone(cc) // TaskList の tool が取った一覧
		id := strconv.Itoa(1 + r.IntN(len(cc)))
		status := statuses[r.IntN(len(statuses))]
		if seed == 0 {
			status = statuses[len(statuses)-1]
		}
		if status == "deleted" {
			delete(cc, id)
		} else {
			cc[id] = status
		}
		hooks := [][]byte{updateHook(t, base, map[string]any{"taskId": id, "status": status}), listHook(t, base, listed)}
		order := "update, list"
		if seed%2 == 1 {
			hooks[0], hooks[1] = hooks[1], hooks[0]
			order = "list, update"
		}
		for i, h := range hooks {
			mustIngestAt(t, s, h, t0.Add(time.Duration(i+1)*time.Second))
		}
		got := byID(t, s)
		for id, want := range cc {
			if got[id].Status != want {
				t.Fatalf("seed %d (TaskUpdate %s=%s、hook の順 %s): タスク %s の status = %q, want %q", seed, id, status, order, id, got[id].Status, want)
			}
		}
		if len(got) != len(cc) {
			t.Fatalf("seed %d (TaskUpdate %s=%s、hook の順 %s): 消したタスクの記録がある: %v", seed, id, status, order, keys(got))
		}
	}
}

// 同じタスクへの 2 つの TaskUpdate の addBlockedBy は、片方が読んでから書くまでの間にもう片方が書いても、両方とも
// 記録に残る。
func TestIngest_同じタスクへの並列のaddBlockedByはどちらも残る(t *testing.T) {
	base := fixture(t, "task-create-alpha")
	dir := t.TempDir()
	other := t.TempDir() // cwd を移した先 (鍵を求め直す)
	plain := quietStore(dir)
	mustIngestAt(t, plain, createHook(t, base, "1"), t0)
	second := updateHook(t, withCWD(t, base, other), map[string]any{"taskId": "1", "addBlockedBy": []string{"b"}})
	interleaved := false
	racing := Store{Dir: plain.Dir, repoKey: func(string) string {
		// 1 つ目の hook が記録を読んだ後、書く前に 2 つ目の hook が走りきる。
		if !interleaved {
			interleaved = true
			mustIngestAt(t, plain, second, t0.Add(2*time.Second))
		}
		return "/r"
	}}
	mustIngestAt(t, racing, updateHook(t, withCWD(t, base, other), map[string]any{"taskId": "1", "addBlockedBy": []string{"a"}}), t0.Add(time.Second))
	if !interleaved {
		t.Fatal("1 つ目の hook が読んでから書くまでの間に 2 つ目の hook を走らせられなかった (継ぎ目を見直す)")
	}
	got := byID(t, plain)["1"]
	if !slices.Contains(got.BlockedBy, "a") || !slices.Contains(got.BlockedBy, "b") {
		t.Fatalf("blocked_by = %v, want a と b の両方", got.BlockedBy)
	}
}

// TaskList の一覧を取った時点で記録にあり、一覧に無いタスクは、sync の後に残らない。
func TestIngest_一覧の時点で記録にあり一覧に無いタスクは消える(t *testing.T) {
	t.Skip("一覧が空 (または一覧の最大の id より大きい id の記録がある) と、sync は一覧の最大の id より大きい記録を一覧の後に作られたものとみなして残す。空の一覧では newest=0 になり、どの記録も消えない。PostToolUse の hook の入力に順序の材料が無い (Claude Code の公式 docs の hooks で確認) ので、一覧の後に作られた記録と一覧の前からあって一覧に無い記録を見分けられず、消すと TaskCreate の記録が失われない性質 (TestIngest_TaskCreateの記録は乱択の交錯で失われない、models/handoff の RecordsComplete) が破れる")
	base := fixture(t, "task-create-alpha")
	emptyListed := false
	defer func() {
		if !emptyListed {
			t.Errorf("空の一覧を一度も引かなかった (入力の生成を見直す)")
		}
	}()
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 29)) // #nosec G115 -- seed は非負
		s := quietStore(t.TempDir())
		listed := map[string]string{}
		for i := range 1 + r.IntN(5) {
			id := strconv.Itoa(i + 1)
			mustIngestAt(t, s, createHook(t, base, id), t0)
			if r.IntN(2) == 0 {
				listed[id] = "pending"
			}
		}
		emptyListed = emptyListed || len(listed) == 0
		mustIngestAt(t, s, listHook(t, base, listed), t0.Add(time.Second))
		got := byID(t, s)
		for id := range got {
			if _, ok := listed[id]; !ok {
				t.Fatalf("seed %d: 一覧 %v に無いタスク %s の記録が残った (記録 %v)", seed, listed, id, keys(got))
			}
		}
	}
}

// 空になったセッションのディレクトリを Prune が消すのと、そのセッションの最初の TaskCreate の hook が交錯しても、
// hook はエラーにならず記録が残る。
func TestIngest_Pruneと交錯しても最初のTaskCreateの記録が残る(t *testing.T) {
	unloggedtest.Run(t, ingestKeepsFirstTaskCreateAgainstPrune)
}

func ingestKeepsFirstTaskCreateAgainstPrune(t *testing.T) {
	base := fixture(t, "task-create-alpha")
	const rounds = 3000
	for round := range rounds {
		s := quietStore(t.TempDir())
		sessionID := "s" + strconv.Itoa(round)
		input := withSession(t, base, sessionID)
		if err := os.MkdirAll(s.Dir, 0o750); err != nil {
			t.Fatal(err)
		}
		stop, finished := make(chan struct{}), make(chan struct{})
		var pruneErr error
		go func() {
			defer close(finished)
			// 中身の無いセッションのディレクトリを消す回を、Ingest が返るまで回し続ける。
			for {
				select {
				case <-stop:
					return
				default:
				}
				if _, err := s.Prune(t0, nil, nil); err != nil {
					pruneErr = err
				}
			}
		}()
		_, err := s.Ingest(input, t0)
		close(stop)
		<-finished
		if pruneErr != nil {
			t.Fatalf("round %d: Prune() error = %v", round, pruneErr)
		}
		if err != nil {
			t.Fatalf("round %d: Prune と交錯した TaskCreate の hook がエラーになった (記録を落とす): %v", round, err)
		}
		if _, ok := s.Get(sessionID, "1"); !ok {
			t.Fatalf("round %d: TaskCreate の記録が残らなかった", round)
		}
	}
}

// 終了の確認を通った後に、同じ session ID のセッション (resume) がタスクの記録を書いたら、Dismiss はその記録を消さない。
func TestDismiss_終了の確認の後に書かれた記録を消さない(t *testing.T) {
	base := fixture(t, "task-create-alpha")
	s := quietStore(t.TempDir())
	mustIngestAt(t, s, createHook(t, base, "1"), t0)
	exited := func(string, time.Time) error {
		_, err := s.Ingest(updateHook(t, base, map[string]any{"taskId": "1", "status": "in_progress"}), t0.Add(time.Minute))
		return err
	}
	if err := s.Dismiss(fixtureSession, "1", exited); err != nil {
		t.Fatalf("Dismiss() error = %v", err)
	}
	if got, ok := s.Get(fixtureSession, "1"); !ok || got.Status != "in_progress" {
		t.Fatalf("終了の確認の後に resume が書いたタスクの記録が消えた (%+v, %v)", got, ok)
	}
}

// ファイル名に使えると判定した session ID の hook の記録は、tasks/ の下のそのセッションのディレクトリにだけ書かれる。
func TestIngest_session_IDの記録はtasksの下のセッションのディレクトリに収まる(t *testing.T) {
	base := fixture(t, "task-create-alpha")
	const letters = "abcXYZ019._-"
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 98)) // #nosec G115 -- seed は非負
		var sessionID string
		switch seed {
		case 0:
			sessionID = ".."
		case 1:
			sessionID = "."
		default:
			b := make([]byte, 1+r.IntN(4))
			for i := range b {
				b[i] = letters[r.IntN(len(letters))]
			}
			sessionID = string(b)
		}
		state := filepath.Join(t.TempDir(), "state")
		s := quietStore(state)
		if _, err := s.Ingest(withSession(t, base, sessionID), t0); err != nil {
			continue
		}
		err := filepath.WalkDir(state, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(s.Dir, path)
			if parts := strings.Split(rel, string(filepath.Separator)); len(parts) != 2 || parts[0] == ".." || parts[0] == "." {
				return fmt.Errorf("session ID %q の記録 %s が tasks/<session>/ の下に無い", sessionID, path)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("seed %d: %v", seed, err)
		}
	}
}

// prunedFile は Prune の性質のテストで置く記録 1 つ。status が空なら TodoWrite のリスト。
type prunedFile struct {
	session, id, status string
	age                 time.Duration
	endpoint            bool
}

func (f prunedFile) String() string {
	return fmt.Sprintf("%s/%s(%s,%s,endpoint=%v)", f.session, f.id, f.status, f.age, f.endpoint)
}

// Prune の後に記録が残るかは、status、mtime からの経過、セッションの keepCompleted、辺の端点かで決まる。完了したタスクは
// keepCompleted のセッションなら経過によらず残り、辺の端点なら Retention まで、それ以外は CompletedRetention まで残る。
// 未完了のタスクと TodoWrite のリストは Retention まで残る。残る記録の無いセッションのディレクトリは消える。
func TestPrune_残す期間はstatusとkeepCompletedと辺の端点で決まる(t *testing.T) {
	unloggedtest.Run(t, pruneRetentionFollowsStatusAndEndpoints)
}

func pruneRetentionFollowsStatusAndEndpoints(t *testing.T) {
	// 経過は保持期間の境目から 1 時間離して取り、境目の等号には立ち入らない。
	ages := []time.Duration{time.Hour, CompletedRetention - time.Hour, CompletedRetention + time.Hour, Retention - time.Hour, Retention + time.Hour}
	statuses := []string{"pending", "in_progress", "completed"}
	now := t0.Add(30 * 24 * time.Hour)
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 30)) // #nosec G115 -- seed は非負
		s := quietStore(t.TempDir())
		useKeep, useEndpoint := r.IntN(4) != 0, r.IntN(4) != 0
		keep := map[string]bool{}
		var files []prunedFile
		var sessions []string
		for si := range 1 + r.IntN(3) {
			session := "s" + strconv.Itoa(si)
			sessions = append(sessions, session)
			keep[session] = useKeep && r.IntN(2) == 0
			if err := os.MkdirAll(filepath.Join(s.Dir, session), 0o750); err != nil {
				t.Fatal(err)
			}
			for ti := range r.IntN(5) {
				files = append(files, prunedFile{session, strconv.Itoa(ti + 1), statuses[r.IntN(len(statuses))], ages[r.IntN(len(ages))], useEndpoint && r.IntN(2) == 0})
			}
			if r.IntN(2) == 0 {
				files = append(files, prunedFile{session: session, id: "todos", age: ages[r.IntN(len(ages))]})
			}
		}
		for _, f := range files {
			path := filepath.Join(s.Dir, f.session, f.id+".json")
			data := fmt.Sprintf(`{"id":%q,"session_id":%q,"status":%q}`, f.id, f.session, f.status)
			if f.status == "" {
				data = fmt.Sprintf(`{"session_id":%q,"todos":[]}`, f.session)
			}
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			setMtime(t, path, now.Add(-f.age))
		}
		var keepFn func(string) bool
		if useKeep {
			keepFn = func(session string) bool { return keep[session] }
		}
		var endpointFn func(string, string) bool
		if useEndpoint {
			endpointFn = func(session, id string) bool {
				return slices.ContainsFunc(files, func(f prunedFile) bool { return f.session == session && f.id == id && f.endpoint })
			}
		}

		removed, err := s.Prune(now, keepFn, endpointFn)
		if err != nil {
			t.Fatalf("seed %d (%v, keep=%v): Prune() error = %v", seed, files, keep, err)
		}
		wantRemoved := 0
		alive := map[string]bool{}
		for _, f := range files {
			var want bool
			switch {
			case f.status != "completed":
				want = f.age < Retention
			case keep[f.session]:
				want = true
			case f.endpoint:
				want = f.age < Retention
			default:
				want = f.age < CompletedRetention
			}
			_, statErr := os.Stat(filepath.Join(s.Dir, f.session, f.id+".json"))
			if got := statErr == nil; got != want {
				t.Fatalf("seed %d (%v, keep=%v): %v が残ったか = %v, want %v", seed, files, keep, f, got, want)
			}
			if want {
				alive[f.session] = true
			} else {
				wantRemoved++
			}
		}
		if removed != wantRemoved {
			t.Fatalf("seed %d (%v, keep=%v): Prune() = %d, want 消えたファイルの数 %d", seed, files, keep, removed, wantRemoved)
		}
		for _, session := range sessions {
			_, statErr := os.Stat(filepath.Join(s.Dir, session))
			if exists := statErr == nil; exists != alive[session] {
				t.Fatalf("seed %d (%v, keep=%v): セッション %s のディレクトリが残ったか = %v, want %v", seed, files, keep, session, exists, alive[session])
			}
		}
	}
}

// どの順で TaskCreate、TaskUpdate (deleted を含む)、TaskList の hook を記録しても、タスクの記録のファイル名は
// <中の id>.json になる。
func TestIngest_タスクの記録のファイル名は中のidと一致する(t *testing.T) {
	unloggedtest.Run(t, ingestFileNameMatchesTaskID)
}

func ingestFileNameMatchesTaskID(t *testing.T) {
	base := fixture(t, "task-create-alpha")
	ids := []string{"1", "2", "3", "10", "a", "b-2", "X_y"}
	statuses := []string{"pending", "in_progress", "completed", "deleted"}
	for seed := range 200 {
		r := rand.New(rand.NewPCG(uint64(seed), 33)) // #nosec G115 -- seed は非負
		s := quietStore(t.TempDir())
		if err := os.MkdirAll(s.Dir, 0o750); err != nil { // 何も書かない列でも走査できるよう、tasks/ を先に作る
			t.Fatal(err)
		}
		var calls []string
		for i := range 1 + r.IntN(10) {
			id := ids[r.IntN(len(ids))]
			session := []string{fixtureSession, "other"}[r.IntN(2)]
			in := withSession(t, base, session)
			var hook []byte
			switch r.IntN(4) {
			case 0:
				calls = append(calls, session+" create "+id)
				hook = createHook(t, in, id)
			case 1:
				status := statuses[r.IntN(len(statuses))]
				calls = append(calls, session+" update "+id+"="+status)
				hook = updateHook(t, in, map[string]any{"taskId": id, "status": status})
			case 2:
				calls = append(calls, session+" update "+id+" addBlockedBy")
				hook = updateHook(t, in, map[string]any{"taskId": id, "subject": "s" + id, "addBlockedBy": []string{ids[r.IntN(len(ids))]}})
			default:
				var listed []map[string]any
				var listedIDs []string
				for _, x := range ids {
					if r.IntN(3) == 0 {
						listedIDs = append(listedIDs, x)
						listed = append(listed, map[string]any{"id": x, "subject": "task " + x, "status": statuses[r.IntN(3)], "blockedBy": []string{}})
					}
				}
				calls = append(calls, fmt.Sprintf("%s list %v", session, listedIDs))
				hook = withTool(t, in, "TaskList", map[string]any{}, map[string]any{"tasks": listed})
			}
			if _, err := s.Ingest(hook, t0.Add(time.Duration(i)*time.Second)); err != nil {
				t.Fatalf("seed %d (%v): Ingest() error = %v", seed, calls, err)
			}
		}
		err := filepath.WalkDir(s.Dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			name := d.Name()
			if name == todosFile || name[0] == '.' || filepath.Ext(name) != ".json" {
				return nil
			}
			data, err := os.ReadFile(path) // #nosec G304 -- t.TempDir() の下
			if err != nil {
				return err
			}
			var task record.Task
			if err := json.Unmarshal(data, &task); err != nil {
				return fmt.Errorf("%s を読めない: %w", path, err)
			}
			if want := strings.TrimSuffix(name, ".json"); task.ID != want {
				return fmt.Errorf("%s の中の id = %q, want ファイル名の %q", path, task.ID, want)
			}
			return nil
		})
		if err != nil {
			t.Fatalf("seed %d (%v): %v", seed, calls, err)
		}
	}
}

func keys(m map[string]record.Task) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
