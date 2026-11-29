package edge

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/usadamasa/agents-daemon/internal/gitrepo"
	"github.com/usadamasa/agents-daemon/internal/ref"
)

// Anchor は pr から、PR を出したセッション (sessionID、その cwd) への辺を、印 derived を付けて書く (#487)。辺は
// 「PR が済まないとセッションの作業を終えられない」を表す。書くのは、pr がどれかの辺の端点にあり、pr から導いた辺が
// 無く、セッション (sid: かそのタスク) を before・pr を after に持つ辺 (書くと待ちの輪になる) が無く、人がその組を
// 消して「導かない」と記録していない (#576) ときだけ。人が書いた同じ組の辺があれば、導いた印を付け直す (掃除が
// 消さない辺にする)。書いたら ok が true。
// pr の端点の cwd は、pr が出ている辺の端点から写す。手順の性質は models/prlink が持つ。
// repo はセッションの repo の鍵 (作業の記録が持つもの)。空なら cwd から求める。終了後に worktree が消えたセッションは
// cwd から鍵を引けないので、呼び手が記録の鍵を渡す (#606)。
func (s Store) Anchor(sessionID, cwd, repo, pr string, now time.Time) (Edge, bool, error) {
	return s.anchor(sessionID, cwd, repo, pr, false, now)
}

// AnchorAlone は Anchor と同じ辺を、pr がどの辺の端点にも無くても書く (#610)。呼び手は PR を出した記録の持ち主で
// 生きているセッションを渡す。pr の端点の cwd と repo は、写す元の辺が無ければセッションのものにする。
func (s Store) AnchorAlone(sessionID, cwd, repo, pr string, now time.Time) (Edge, bool, error) {
	return s.anchor(sessionID, cwd, repo, pr, true, now)
}

// anchor は Anchor と AnchorAlone の本体。alone なら pr が辺に出ていなくても書く。参照は owner/repo の大文字小文字を
// 区別せずに比べる (GitHub が区別しない。記録は gh の URL の綴り、辺は人の書いた綴り)。
func (s Store) anchor(sessionID, cwd, repo, pr string, alone bool, now time.Time) (Edge, bool, error) {
	session := Endpoint{Ref: ref.SessionID(sessionID), CWD: cwd}
	it, isItem := ref.ParseItem(pr)
	switch {
	case sessionID == "" || !ref.Endpoint(session.Ref):
		return Edge{}, false, fmt.Errorf("セッション %q の参照を組めない", sessionID)
	case !filepath.IsAbs(cwd):
		return Edge{}, false, fmt.Errorf("%s の cwd %q が絶対パスでない", session.Ref, cwd)
	case !isItem || it.Kind != "pr":
		return Edge{}, false, fmt.Errorf("参照 %q は pr:<owner>/<repo>#<番号> でない", pr)
	case s.Dir == "":
		return Edge{}, false, errors.New("edges の置き場所が無い")
	}
	var anchored Edge
	var ok bool
	err := s.locked(func(dir string) error {
		source, manual, blocked := scanPR(readAll(dir), pr, sessionID)
		if blocked || (source == nil && !alone) {
			return nil
		}
		if skip, err := declined(dir, pr, session.Ref, now); skip || err != nil {
			return err
		}
		if manual != nil {
			manual.Derived = true
			anchored, ok = *manual, true
			return write(dir, anchored)
		}
		session.Repo = repo
		if repo == "" {
			session.Repo = gitrepo.RepoKey(cwd)
		}
		if source == nil {
			source = &Endpoint{CWD: cwd, Repo: session.Repo}
		}
		anchored = Edge{
			ID:        edgeID(pr, session.Ref),
			Before:    Endpoint{Ref: pr, CWD: source.CWD, Repo: source.Repo},
			After:     session,
			Note:      "PR #" + strconv.Itoa(it.Number),
			Derived:   true,
			CreatedAt: now,
		}
		ok = true
		return write(dir, anchored)
	})
	if err != nil {
		return Edge{}, false, err
	}
	return anchored, ok, nil
}

// scanPR は辺のうち pr を端点に持つものを見て、pr の端点の cwd と repo を写す元 (pr が辺に無ければ nil)、人が書いた
// pr → sid:<sessionID> の辺 (無ければ nil)、導かない形 (pr から導いた辺があるか、セッションが pr の before にある)
// かを返す。
func scanPR(edges []Edge, pr, sessionID string) (source *Endpoint, manual *Edge, blocked bool) {
	for _, e := range edges {
		fromPR, toPR := strings.EqualFold(e.Before.Ref, pr), strings.EqualFold(e.After.Ref, pr)
		switch {
		case fromPR && e.Derived, toPR && ownedBy(e.Before.Ref, sessionID):
			return nil, nil, true
		case fromPR && e.After.Ref == ref.SessionID(sessionID):
			manual = &e
		}
		switch {
		case source != nil:
		case fromPR:
			source = &Endpoint{CWD: e.Before.CWD, Repo: e.Before.Repo}
		case toPR:
			source = &Endpoint{CWD: e.After.CWD, Repo: e.After.Repo}
		}
	}
	return source, manual, false
}

// Unanchor は導いた辺 (pr:P → sid:S) のうち、S (sid:S かそのタスク) を before・P を after に持つ辺と輪になるものを
// 消し、消した辺を返す。人が書いた辺は消さない。
func (s Store) Unanchor() ([]Edge, error) {
	if s.Dir == "" {
		return nil, nil
	}
	if _, err := os.Stat(s.Dir); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	var removed []Edge
	err := s.locked(func(dir string) error {
		edges := readAll(dir)
		precedes := map[[2]string]bool{}
		for _, e := range edges {
			precedes[[2]string{owner(e.Before.Ref), strings.ToLower(e.After.Ref)}] = true
		}
		var errs []error
		for _, e := range edges {
			sessionID, isSID := ref.ParseSessionID(e.After.Ref)
			if !e.Derived || !isSID || !precedes[[2]string{sessionID, strings.ToLower(e.Before.Ref)}] {
				continue
			}
			if err := os.Remove(filepath.Join(dir, e.ID+".json")); err != nil {
				if !errors.Is(err, os.ErrNotExist) {
					errs = append(errs, err)
				}
				continue
			}
			removed = append(removed, e)
		}
		return errors.Join(errs...)
	})
	return removed, err
}

// owner は参照がセッション (sid:S) かそのタスク (task:S/x) なら S を返す。ほかは空。
func owner(r string) string {
	if id, ok := ref.ParseSessionID(r); ok {
		return id
	}
	if id, _, ok := ref.ParseTask(r); ok {
		return id
	}
	return ""
}

// ownedBy は参照がセッション sessionID かそのタスクか。
func ownedBy(r, sessionID string) bool {
	return owner(r) == sessionID
}
