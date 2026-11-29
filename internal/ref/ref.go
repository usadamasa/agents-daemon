// Package ref は依存図の作業の識別子 (Ref) の文法を持つ。依存図のノードの key と、セッションをまたぐ辺
// (edge) の端点はこの形で書く。mod は Ref を不透明な文字列として扱い、切り出さない。
//
//	task:<session_id>/<task_id>     TaskCreate で作られたタスク
//	todo:<session_id>/<n>           TodoWrite のリストの n 番目 (0 始まり)。並びが変わると別の項目を指すので、辺の端点にしない
//	sid:<session_id>                セッションそのもの
//	session:<セッション名>          `claude --name` で渡したセッション。渡す時点では session ID がまだ無い
//	issue:<owner>/<repo>#<番号>     issue
//	pr:<owner>/<repo>#<番号>        PR
package ref

import (
	"regexp"
	"strconv"
)

// endpointPattern は辺の端点にできる Ref の形。issue / pr の repo は GitHub の owner/name。番号は itemNumber。
var endpointPattern = regexp.MustCompile(`^(?:session:\S+|sid:[^\s/]+|(?:issue|pr):[\w.-]+/[\w.-]+#` + itemNumber + `|task:[^\s/]+/[^\s/]+)$`)

var taskPattern = regexp.MustCompile(`^task:([^\s/]+)/([^\s/]+)$`)

var sessionIDPattern = regexp.MustCompile(`^sid:([^\s/]+)$`)

// itemNumber は issue / PR の番号。先頭の 0 を許すと同じ番号を別の綴りで指すので許さない。桁は int に収まる 18 桁まで。
const itemNumber = `[1-9][0-9]{0,17}`

var itemPattern = regexp.MustCompile(`^(issue|pr):([\w.-]+/[\w.-]+)#(` + itemNumber + `)$`)

// Item は issue / PR の参照を分けたもの。Kind は "issue" か "pr"、Repo は owner/name。
type Item struct {
	Kind   string
	Repo   string
	Number int
}

// ParseItem は issue / PR の参照を分ける。issue / PR の参照でなければ ok が false。
func ParseItem(r string) (Item, bool) {
	m := itemPattern.FindStringSubmatch(r)
	if m == nil {
		return Item{}, false
	}
	n, err := strconv.Atoi(m[3])
	if err != nil {
		return Item{}, false
	}
	return Item{Kind: m[1], Repo: m[2], Number: n}, true
}

// Title は依存図に出す題 (「PR #389 · owner/repo」)。
func (it Item) Title() string {
	kind := it.Kind
	if kind == "pr" {
		kind = "PR"
	}
	return kind + " #" + strconv.Itoa(it.Number) + " · " + it.Repo
}

// Task はタスクの Ref。
func Task(sessionID, taskID string) string {
	return "task:" + sessionID + "/" + taskID
}

// Todo は TodoWrite のリストの index 番目の項目の Ref。
func Todo(sessionID string, index int) string {
	return "todo:" + sessionID + "/" + strconv.Itoa(index)
}

// SessionID はセッションそのものの Ref。
func SessionID(sessionID string) string {
	return "sid:" + sessionID
}

// ParseTask はタスクの Ref から session ID と task ID を取り出す。タスクの Ref でなければ ok が false。
func ParseTask(r string) (sessionID, taskID string, ok bool) {
	m := taskPattern.FindStringSubmatch(r)
	if m == nil {
		return "", "", false
	}
	return m[1], m[2], true
}

// ParseSessionID はセッションそのものの Ref から session ID を取り出す。その形でなければ ok が false。
func ParseSessionID(r string) (sessionID string, ok bool) {
	m := sessionIDPattern.FindStringSubmatch(r)
	if m == nil {
		return "", false
	}
	return m[1], true
}

// Endpoint は r が辺の端点にできる Ref か。
func Endpoint(r string) bool {
	return endpointPattern.MatchString(r)
}
