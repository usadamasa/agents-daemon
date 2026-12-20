// Package tasklog は Claude Code のセッションのタスク (TaskCreate / TaskUpdate / TaskList、無効なときは
// TodoWrite) を、PostToolUse hook の入力から XDG state 配下へ記録する (#121)。読み手は依存図 (deps)。
//
//	tasks/<session_id>/<task_id>.json   タスク 1 つ (1 タスク 1 ファイル)
//	tasks/<session_id>/todos.json       TodoWrite のリスト全体
//	tasks/<session_id>/<task_id>.deleted TaskUpdate (status=deleted) で消したタスクの墓標
//	tasks/<session_id>/<tool_use_id>.listing TaskList の一覧の目印 (listing)
//
// 書き込みは lockedSession (セッションのディレクトリと tasks/ のディレクトリへのロック) の中で読んでから書く。並列の
// TaskUpdate が互いの更新を失わず、Prune が書きかけのセッションのディレクトリを消さない。
//
// 墓標は、消した後に古い TaskList の一覧の hook が届いても、そのタスクを作り直させない。一覧の目印は、一覧を取った後の
// TaskUpdate を古い一覧が巻き戻すのを防ぎ、一覧の後に作られた記録と一覧の前に本体から消えた記録を分ける
// (models/handoff の TaskUpdate と TaskLog)。PostToolUse の入力には一覧と更新の前後を比べる
// 材料 (時刻や連番) が無いので、一覧を取る前に動く PreToolUse の hook で目印を置く。同じタスクへの TaskUpdate どうしの
// 前後は見分けない。並列に status を 2 回変えると、後から届いた hook の値が残る。
// cc-premise: 2.1.353 hooks PostToolUse の入力に時刻と連番は無い。tool_use_id と duration_ms はあるが、docs は順序を述べていない
//
// 記録の書式は record が持つ。
//
// 本体の ~/.claude/tasks/ は読まない。単独セッションの保存先と形式が docs に無く、内部形式に依存するため。
// 取りこぼした更新は、次に model が TaskList を呼んだときにその結果で全件を同期し直して埋める。
package tasklog

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/gitrepo"
	"github.com/usadamasa/agents-daemon/internal/statefile"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/tasklog/record"
)

// 保持期間。消すのは daemon の housekeeping (Prune) で、mtime で判定する。
const (
	// CompletedRetention は完了したタスクを残す期間。依存図の Show completed で今日の進み具合が
	// 見えれば足りる。終了したセッションの分は、作業の記録が消えるまで残す (Prune の keepCompleted)。
	// 先に消すと、依存図がタスクの無いセッションと読み、全部終えたセッションを終了のカードで戻す (models/card)。
	// 依存の辺の端点になっている完了タスクも Retention まで残す (Prune の endpoint)。先に消すと辺が図から抜ける。
	CompletedRetention = 24 * time.Hour
	// Retention は未完了のタスクと TodoWrite のリストを残す期間。daemon が pane の見えているセッションの
	// mtime を tick ごとに進める (Touch) ので、mtime からの経過は pane が見えなくなってからの経過になる。
	// 終了したセッションの未完了のタスクを、その間にパーキングへ移すか捨てるかを決める。
	Retention = 7 * 24 * time.Hour
)

// todosFile は TodoWrite のリスト全体を置くファイル名。タスクのファイル (<task_id>.json) と区別する。
const todosFile = "todos.json"

// deletedExt は TaskUpdate (status=deleted) で消したタスクの墓標 (<task_id>.deleted) の拡張子。
const deletedExt = ".deleted"

// Store は tasks/ の置き場所を持つ。ゼロ値は Dir が空で、書き込みはエラー、読み込みは空になる。
type Store struct {
	FS  statefs.FS
	Dir string
	// repoKey は cwd の repo の鍵を求める (テストが git を起こさずに差し替える継ぎ目)。
	repoKey func(cwd string) string
}

// New は XDG state ディレクトリ (apppath.Paths.StateDir) から置き場所を導出する。
func New(stateDir string) Store {
	return NewFS(statefs.OS(), stateDir)
}

// NewFS は fsys の上の stateDir から置き場所を導出する。
func NewFS(fsys statefs.FS, stateDir string) Store {
	return Store{FS: fsys, Dir: filepath.Join(stateDir, "tasks"), repoKey: gitrepo.RepoKey}
}

// hookInput は PreToolUse と PostToolUse の hook の stdin のうち、記録に使う欄。
// cc-premise: 2.1.302 hooks PostToolUse の tool_input / tool_response (Task 系の形は testdata の実測)
type hookInput struct {
	SessionID     string          `json:"session_id"`
	AgentID       string          `json:"agent_id"`
	CWD           string          `json:"cwd"`
	HookEventName string          `json:"hook_event_name"`
	ToolName      string          `json:"tool_name"`
	ToolUseID     string          `json:"tool_use_id"`
	ToolInput     json.RawMessage `json:"tool_input"`
	ToolResponse  json.RawMessage `json:"tool_response"`
}

// Result は 1 回の Ingest で何をしたか。出来事のログ (eventlog) に出す。Tool が空なら記録しない
// ツール。
type Result struct {
	Tool      string
	SessionID string
	AgentID   string
	// Written は書いたタスクの数 (TodoWrite はリストの項目の数)、Removed は消したタスクの数。
	Written, Removed int
}

// Ingest は PostToolUse hook の stdin を読み、ツールに応じてタスクを書く。TaskList の PreToolUse hook では一覧の目印だけを
// 置き、空の Result を返す。Task 系でも TodoWrite でもないツールは何もしない。失敗しても、分かったところまでの Result を返す。
func (s Store) Ingest(input []byte, now time.Time) (Result, error) {
	if s.Dir == "" {
		return Result{}, errors.New("tasks の置き場所が無い")
	}
	var in hookInput
	if err := json.Unmarshal(input, &in); err != nil {
		return Result{}, fmt.Errorf("hook 入力の JSON を読めない: %w", err)
	}
	if !validSession(in.SessionID) {
		return Result{Tool: in.ToolName}, fmt.Errorf("session ID %q はファイル名に使えない", in.SessionID)
	}
	if in.HookEventName == "PreToolUse" {
		if in.ToolName != "TaskList" {
			return Result{}, nil
		}
		w := &writer{fs: s.FS, dir: filepath.Join(s.Dir, in.SessionID), in: in, now: now}
		return Result{}, s.lockedSession(in.SessionID, w.startListing)
	}
	switch in.ToolName {
	case "TaskCreate", "TaskUpdate", "TaskList", "TodoWrite":
	default:
		return Result{}, nil
	}
	res := Result{Tool: in.ToolName, SessionID: in.SessionID, AgentID: in.AgentID}
	w := &writer{fs: s.FS, dir: filepath.Join(s.Dir, in.SessionID), in: in, now: now, repoKey: s.repoKey}
	var err error
	// repo の鍵 (git) はロックの外で求める。ロックの中で要ると分かったら書かずに抜け、求めてからやり直す。
	for range 2 {
		w.written, w.removed, w.needKey = 0, 0, false
		err = s.lockedSession(in.SessionID, func() error {
			switch in.ToolName {
			case "TaskCreate":
				return w.create()
			case "TaskUpdate":
				return w.update()
			case "TaskList":
				return w.sync()
			default:
				return w.todos()
			}
		})
		if !errors.Is(err, errNeedKey) {
			break
		}
		w.repo, w.keyed = w.repoKey(in.CWD), true
	}
	res.Written, res.Removed = w.written, w.removed
	return res, err
}

// errNeedKey は、ロックの中で repo の鍵が要ると分かり、書かずに抜けたこと。
var errNeedKey = errors.New("repo の鍵を求めてからやり直す")

// validSession は session ID が tasks/ の下の 1 段のディレクトリ名になるか。`.` と `..` はファイル名の文字だけなら
// 通るが、tasks/ そのものか親を指す。
func validSession(id string) bool {
	return statefile.ValidSessionID(id) && id != "." && id != ".."
}

// lockedSession は tasks/ のディレクトリを共有で、tasks/<session_id>/ のディレクトリを排他でロックして fn を呼ぶ。
// ロックはディレクトリそのものに取り、ロックのファイルを置かない (記録の置き場の外に何も書かない)。
// セッションのロックは同じセッションの hook と削除を直列にし、読んでから書くまでの間に別の書き込みを挟ませない
// (models/handoff の TaskUpdate)。tasks/ のロックは Prune が排他で取り、ディレクトリを作ってから書き終えるまでの間に
// 空のディレクトリを消させない (models/handoff の TaskDirLock)。
func (s Store) lockedSession(sessionID string, fn func() error) error {
	if err := s.FS.MkdirAll(s.Dir, 0o750); err != nil {
		return fmt.Errorf("tasks の作成に失敗: %w", err)
	}
	all, err := s.FS.Lock(s.Dir, statefs.Shared)
	if err != nil {
		return fmt.Errorf("tasks のロックを取れない: %w", err)
	}
	defer func() { _ = all.Unlock() }()
	dir := filepath.Join(s.Dir, sessionID)
	if err := s.FS.MkdirAll(dir, 0o750); err != nil {
		return fmt.Errorf("tasks/%s の作成に失敗: %w", sessionID, err)
	}
	session, err := s.FS.Lock(dir, statefs.Exclusive)
	if err != nil {
		return fmt.Errorf("tasks/%s のロックを取れない: %w", sessionID, err)
	}
	defer func() { _ = session.Unlock() }()
	return fn()
}

// List は全セッションのタスクを返す。壊れたファイルは読み飛ばす。
func (s Store) List() ([]record.Task, error) {
	if s.Dir == "" {
		return nil, nil
	}
	root := s.Dir
	sessions, err := afero.ReadDir(s.FS, root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("tasks の走査に失敗: %w", err)
	}
	var tasks []record.Task
	for _, session := range sessions {
		if !session.IsDir() {
			continue
		}
		dir := filepath.Join(root, session.Name())
		for _, name := range taskFiles(s.FS, dir) {
			if t, ok := readTask(s.FS, filepath.Join(dir, name)); ok {
				tasks = append(tasks, t)
			}
		}
	}
	return tasks, nil
}

// writer は 1 回の hook 入力ぶんの書き込み。書いた数と消した数を数える。
type writer struct {
	fs               statefs.FS
	dir              string
	in               hookInput
	now              time.Time
	written, removed int
	repoKey          func(cwd string) string
	// repo と keyed は in.CWD の鍵を 1 回の hook 入力で 1 回だけ求めて覚える (TaskList は全件を書くため)。
	// 鍵はロックの外で求める (Ingest)。needKey はロックの中で鍵が要るのにまだ求めていないこと。立つと write は書かない。
	repo    string
	keyed   bool
	needKey bool
}

// setCWD は hook の cwd を記録の cwd と repo に書く。規則は worklog の Store.setCWD と同じで、鍵は記録が新しいか
// cwd が変わったときだけ求め、cwd が無くなっていれば記録の鍵を残す。worktree が消えると cwd から鍵を引けず、
// 鍵が worktree のパスになるため (#618、models/prlink の PRRepoKey)。
func (w *writer) setCWD(cwd, repo *string) {
	if w.in.CWD == "" {
		return
	}
	if *repo != "" && (w.in.CWD == *cwd || !dirExists(w.in.CWD)) {
		*cwd = w.in.CWD
		return
	}
	*cwd, *repo = w.in.CWD, w.key()
}

func (w *writer) key() string {
	if !w.keyed {
		w.needKey = true
	}
	return w.repo
}

// dirExists は hook の cwd (state の外の作業ディレクトリ) があるかを返すので、state の FS ではなく os で見る。
func dirExists(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

func (w *writer) create() error {
	var input struct {
		Subject     string `json:"subject"`
		Description string `json:"description"`
		ActiveForm  string `json:"activeForm"`
	}
	var resp struct {
		Task struct {
			ID      string `json:"id"`
			Subject string `json:"subject"`
		} `json:"task"`
	}
	if err := unmarshalBoth(w.in, &input, &resp); err != nil {
		return err
	}
	t := w.base(resp.Task.ID)
	t.Subject = firstNonEmpty(resp.Task.Subject, input.Subject)
	t.Description = input.Description
	t.ActiveForm = input.ActiveForm
	t.Status = "pending"
	if err := w.write(t); err != nil {
		return err
	}
	// 作ったタスクは生きているので、同じ id の墓標は外す。
	if path, err := w.tombstone(t.ID); err == nil {
		if err := w.fs.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("墓標を消せない: %w", err)
		}
	}
	return w.touchListings(t.ID, true)
}

func (w *writer) update() error {
	var input struct {
		TaskID       string   `json:"taskId"`
		Subject      *string  `json:"subject"`
		Description  *string  `json:"description"`
		ActiveForm   *string  `json:"activeForm"`
		Status       *string  `json:"status"`
		AddBlocks    []string `json:"addBlocks"`
		AddBlockedBy []string `json:"addBlockedBy"`
		Owner        *string  `json:"owner"`
	}
	var resp struct {
		Success bool `json:"success"`
	}
	if err := unmarshalBoth(w.in, &input, &resp); err != nil {
		return err
	}
	// 失敗した更新 (存在しないタスクなど) は記録に反映しない。
	if !resp.Success {
		return nil
	}
	if input.Status != nil && *input.Status == "deleted" {
		return w.remove(input.TaskID)
	}
	t, ok := w.read(input.TaskID)
	if !ok {
		if w.deleted(input.TaskID) {
			// 消す前に呼んだ TaskUpdate の hook が、削除の hook の後に届いた。作り直さない。
			return nil
		}
		// TaskCreate を記録する前に作られたタスク。分かる欄だけで作り、残りは次の TaskList で埋まる。
		t = w.base(input.TaskID)
		t.Status = "pending"
	}
	setIf(&t.Subject, input.Subject)
	setIf(&t.Description, input.Description)
	setIf(&t.ActiveForm, input.ActiveForm)
	setIf(&t.Status, input.Status)
	setIf(&t.Owner, input.Owner)
	t.Blocks = appendUnique(t.Blocks, input.AddBlocks)
	t.BlockedBy = appendUnique(t.BlockedBy, input.AddBlockedBy)
	w.setCWD(&t.CWD, &t.Repo)
	t.UpdatedAt = w.now
	if err := w.write(t); err != nil {
		return err
	}
	return w.touchListings(t.ID, false)
}

// sync は TaskList の結果で全件を同期し直し、一覧に無いタスクのファイルを消す。
// 一覧は tool が実行された時点のもので、hook はその後に順序の決まらない形で動くので、一覧の後に TaskCreate の hook が
// 書いた記録は消さない (models/handoff の TaskLog)。それは目印の後に書いた記録なので、この一覧の目印の Created に載る。
// 目印が無ければ (PreToolUse の hook が落ちた)、一覧の最大の id より大きい id の記録を一覧の後に作られたものとして残す。
// 墓標のあるタスクは一覧に載っていても作り直さない。この一覧の目印の Touched に書かれたタスクは、一覧より新しいかも
// しれないので記録の値を残す (題だけは、無ければ一覧で埋める)。目印が無ければ一覧で置き換える。
// TaskList の blockedBy には完了していない blocker しか載らないので、そのまま置き換える。
// cc-premise: 2.1.302 hooks タスクの id はセッションの中で 1 から順に増える整数 (TaskCreate の tool_response の task.id)
func (w *writer) sync() error {
	var resp struct {
		Tasks []listedTask `json:"tasks"`
	}
	if err := json.Unmarshal(w.in.ToolResponse, &resp); err != nil {
		return fmt.Errorf("TaskList の結果を読めない: %w", err)
	}
	since, marked := w.sinceListing()
	listed := map[string]bool{}
	newest := 0
	for _, item := range resp.Tasks {
		if !statefile.ValidSessionID(item.ID) {
			continue
		}
		listed[item.ID+".json"] = true
		if n, err := strconv.Atoi(item.ID); err == nil && n > newest {
			newest = n
		}
		if err := w.syncTask(item, slices.Contains(since.Touched, item.ID)); err != nil {
			return err
		}
	}
	var errs []error
	for _, name := range taskFiles(w.fs, w.dir) {
		if listed[name] || createdAfter(name, since, marked, newest) {
			continue
		}
		if err := w.fs.Remove(filepath.Join(w.dir, name)); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				errs = append(errs, err)
			}
			continue
		}
		w.removed++
	}
	return errors.Join(append(errs, w.endListing())...)
}

// listedTask は TaskList の結果のタスク 1 つ。
type listedTask struct {
	ID        string   `json:"id"`
	Subject   string   `json:"subject"`
	Status    string   `json:"status"`
	Owner     string   `json:"owner"`
	BlockedBy []string `json:"blockedBy"`
}

// syncTask は一覧のタスク 1 つを記録に書く。touched は一覧の目印の後に TaskUpdate の hook が書いたか。
func (w *writer) syncTask(item listedTask, touched bool) error {
	t, ok := w.read(item.ID)
	switch {
	case ok && touched && t.Subject != "", !ok && w.deleted(item.ID):
		// 記録か墓標が、一覧を取った後のもの。
		return nil
	case ok && touched:
		t.Subject = item.Subject
	default:
		if !ok {
			t = w.base(item.ID)
		}
		t.Subject, t.Status, t.Owner, t.BlockedBy = item.Subject, item.Status, item.Owner, item.BlockedBy
	}
	w.setCWD(&t.CWD, &t.Repo)
	t.UpdatedAt = w.now
	return w.write(t)
}

// createdAfter は記録のファイル名 (<id>.json) のタスクが一覧の後に作られたかもしれないか。目印があれば (marked)、
// 目印の後に TaskCreate の hook が書いたか。無ければ id が newest (一覧の最大の id) より大きいか。整数でない id は
// 順序が分からないので false (一覧に無ければ消す)。
func createdAfter(name string, since listing, marked bool, newest int) bool {
	id := strings.TrimSuffix(name, ".json")
	if marked {
		return slices.Contains(since.Created, id)
	}
	n, err := strconv.Atoi(id)
	return err == nil && n > newest
}

// todos は TodoWrite のリスト全体で todos.json を置き換える。
func (w *writer) todos() error {
	var input struct {
		Todos []record.Todo `json:"todos"`
	}
	if err := json.Unmarshal(w.in.ToolInput, &input); err != nil {
		return fmt.Errorf("TodoWrite の入力を読めない: %w", err)
	}
	path := filepath.Join(w.dir, todosFile)
	// リスト全体を置き換えるが、cwd と repo の鍵は前の記録から引き継いで setCWD の規則に掛ける。
	prev := readTodos(w.fs, path)
	list := record.TodoList{SessionID: w.in.SessionID, CWD: prev.CWD, Repo: prev.Repo, Todos: input.Todos, UpdatedAt: w.now}
	w.setCWD(&list.CWD, &list.Repo)
	if list.Todos == nil {
		list.Todos = []record.Todo{}
	}
	if w.needKey {
		return errNeedKey
	}
	if err := statefile.WriteJSONAtomic(w.fs, path, ".todos.*", list); err != nil {
		return err
	}
	w.written = len(list.Todos)
	return nil
}

// base は hook 入力から埋まる欄だけを持つタスク。
func (w *writer) base(id string) record.Task {
	t := record.Task{ID: id, SessionID: w.in.SessionID, AgentID: w.in.AgentID, UpdatedAt: w.now}
	w.setCWD(&t.CWD, &t.Repo)
	return t
}

func (w *writer) path(id string) (string, error) {
	if !statefile.ValidSessionID(id) {
		return "", fmt.Errorf("task ID %q はファイル名に使えない", id)
	}
	return filepath.Join(w.dir, id+".json"), nil
}

func (w *writer) read(id string) (record.Task, bool) {
	path, err := w.path(id)
	if err != nil {
		return record.Task{}, false
	}
	return readTask(w.fs, path)
}

func (w *writer) write(t record.Task) error {
	if w.needKey {
		return errNeedKey
	}
	path, err := w.path(t.ID)
	if err != nil {
		return err
	}
	if err := statefile.WriteJSONAtomic(w.fs, path, ".task.*", t); err != nil {
		return err
	}
	w.written++
	return nil
}

// remove は TaskUpdate (status=deleted) のタスクの記録を消し、墓標を置く。
func (w *writer) remove(id string) error {
	path, err := w.path(id)
	if err != nil {
		return err
	}
	mark, err := w.tombstone(id)
	if err != nil {
		return err
	}
	if err := afero.WriteFile(w.fs, mark, nil, 0o600); err != nil {
		return fmt.Errorf("墓標を置けない: %w", err)
	}
	if err := w.fs.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("タスクの記録を消せない: %w", err)
	}
	w.removed++
	return nil
}

// tombstone は消したタスクの墓標のパス。
func (w *writer) tombstone(id string) (string, error) {
	if !statefile.ValidSessionID(id) {
		return "", fmt.Errorf("task ID %q はファイル名に使えない", id)
	}
	return filepath.Join(w.dir, id+deletedExt), nil
}

// deleted は TaskUpdate (status=deleted) で消したタスクか。
func (w *writer) deleted(id string) bool {
	path, err := w.tombstone(id)
	if err != nil {
		return false
	}
	_, err = w.fs.Stat(path)
	return err == nil
}

// taskFiles は dir のタスクのファイル名 (todos.json と書きかけの一時ファイルを除く *.json)。
func taskFiles(fsys statefs.FS, dir string) []string {
	entries, err := afero.ReadDir(fsys, dir)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || name == todosFile || filepath.Ext(name) != ".json" || name[0] == '.' {
			continue
		}
		names = append(names, name)
	}
	return names
}

func readTask(fsys statefs.FS, path string) (record.Task, bool) {
	data, err := afero.ReadFile(fsys, path)
	if err != nil {
		return record.Task{}, false
	}
	var t record.Task
	if err := json.Unmarshal(data, &t); err != nil || t.ID == "" {
		return record.Task{}, false
	}
	return t, true
}

func unmarshalBoth(in hookInput, input, resp any) error {
	if err := json.Unmarshal(in.ToolInput, input); err != nil {
		return fmt.Errorf("%s の入力を読めない: %w", in.ToolName, err)
	}
	if err := json.Unmarshal(in.ToolResponse, resp); err != nil {
		return fmt.Errorf("%s の結果を読めない: %w", in.ToolName, err)
	}
	return nil
}

func setIf(dst *string, v *string) {
	if v != nil {
		*dst = *v
	}
}

func appendUnique(list, add []string) []string {
	for _, v := range add {
		if !slices.Contains(list, v) {
			list = append(list, v)
		}
	}
	return list
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
