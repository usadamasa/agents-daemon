package modeltest

import (
	"fmt"
	"slices"

	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// Subject は動かす実装。
type Subject struct {
	// New は空の置き場を返す。
	New func() statefs.FS
	// Ops はモデルの操作の名前から、それを行う実装。モデルで何も変えない操作の失敗 (無い記録の編集) は error にしない。
	Ops map[string]func(statefs.FS) error
	// State は置き場から、モデルから見た状態を読む。
	State func(statefs.FS) (State, error)
}

// Replay はモデルの step を 1 つずつと、pair の重なりを全部、実装で動かす。モデルの答えと違う動きを返す。
func Replay(m Model, s Subject) ([]string, error) {
	r := replayer{m: m, s: s}
	if err := r.findPaths(); err != nil {
		return nil, err
	}
	for _, step := range m.Steps {
		if err := r.step(step); err != nil {
			return nil, err
		}
	}
	for _, pair := range m.Pairs {
		if err := r.overlap(pair); err != nil {
			return nil, err
		}
	}
	return r.diffs, nil
}

type replayer struct {
	m     Model
	s     Subject
	paths map[string][]string // 状態から、空の置き場からそこへ着く操作の列
	diffs []string
}

// findPaths は空の置き場から各状態へ着く最短の操作の列を、モデルの step をたどって求める。
func (r *replayer) findPaths() error {
	initial, err := r.s.State(r.s.New())
	if err != nil {
		return err
	}
	r.paths = map[string][]string{initial.String(): {}}
	for queue := []State{initial}; len(queue) > 0; queue = queue[1:] {
		from := queue[0].String()
		for _, step := range r.m.Steps {
			if r.s.Ops[step.Op] == nil {
				return fmt.Errorf("操作 %s の実装が Ops に無い", step.Op)
			}
			to := step.After.String()
			if step.Before.String() != from || r.paths[to] != nil {
				continue
			}
			r.paths[to] = append(slices.Clone(r.paths[from]), step.Op)
			queue = append(queue, step.After)
		}
	}
	return nil
}

// reach は空の置き場から before まで実装を動かす。途中の動きの違いは step が挙げるので、着けなければ ok が false。
func (r *replayer) reach(before State) (fsys statefs.FS, ok bool, err error) {
	path, found := r.paths[before.String()]
	if !found {
		return nil, false, fmt.Errorf("モデルの step をたどって %s へ着けない", before)
	}
	fsys = r.s.New()
	for _, op := range path {
		if err := r.s.Ops[op](fsys); err != nil {
			return nil, false, fmt.Errorf("%v の %s: %w", path, op, err)
		}
	}
	got, err := r.s.State(fsys)
	if err != nil {
		return nil, false, err
	}
	return fsys, got.String() == before.String(), nil
}

func (r *replayer) step(step Step) error {
	fsys, ok, err := r.reach(step.Before)
	if err != nil || !ok {
		return err
	}
	if err := r.s.Ops[step.Op](fsys); err != nil {
		return fmt.Errorf("%s で %s: %w", step.Before, step.Op, err)
	}
	got, err := r.s.State(fsys)
	if err != nil {
		return err
	}
	if got.String() != step.After.String() {
		r.diffs = append(r.diffs, fmt.Sprintf("%s で %s を行うと\n  実装   %s\n  モデル %s", step.Before, step.Op, got, step.After))
	}
	return nil
}

// overlap は pair の A を置き場への n 回目の操作の直前で止め、その間に B を進めてから A を再開する。n を 1 から A が
// 止まらなくなるまで動かす。
func (r *replayer) overlap(pair Pair) error {
	for n := 1; ; n++ {
		fsys, ok, err := r.reach(pair.Before)
		if err != nil || !ok {
			return err
		}
		seen, err := r.interleave(fsys, pair, n)
		if err != nil {
			return fmt.Errorf("%s で %s の %d 回目の前に %s: %w", pair.Before, pair.A, n, pair.B, err)
		}
		if !seen.paused {
			return nil
		}
		if !r.explains(pair, seen) {
			r.diffs = append(r.diffs, fmt.Sprintf("%s で %s を %d 回目の操作の前で止め、%s を動かすと\n  %s\n  モデルのどの順でも起きない", pair.Before, pair.A, n, pair.B, seen))
		}
	}
}

// observed は重ねた 2 つの操作から見えた状態。
type observed struct {
	paused bool
	// middle は、A が止まっている間に B が終わった時点の状態。B が A を待って終わらなければ nil。
	middle State
	final  State
}

func (o observed) String() string {
	if o.middle == nil {
		return "最後 " + o.final.String()
	}
	return "途中 " + o.middle.String() + "\n  最後 " + o.final.String()
}

// explains は、A と B を 1 つずつ順に行ったモデルの動きで seen を説明できるか。最後の状態だけを比べると、A が B の書き込みを
// 消しても、A が先だった結果と同じに見えることがあるので、途中の状態も比べる。
func (r *replayer) explains(pair Pair, seen observed) bool {
	is := func(want, got State) bool { return want != nil && want.String() == got.String() }
	afterA, afterB := r.m.answer(pair.Before, pair.A), r.m.answer(pair.Before, pair.B)
	afterAB, afterBA := r.m.answer(afterA, pair.B), r.m.answer(afterB, pair.A)
	if seen.middle == nil {
		return is(afterAB, seen.final) || is(afterBA, seen.final)
	}
	aFirst := is(afterAB, seen.middle) && is(afterAB, seen.final)
	bFirst := is(afterB, seen.middle) && is(afterBA, seen.final)
	return aFirst || bFirst
}

func (r *replayer) interleave(fsys statefs.FS, pair Pair, n int) (observed, error) {
	var seen observed
	gate := &pausingFS{FS: fsys, at: n, paused: make(chan struct{}), resume: make(chan struct{})}
	aDone := make(chan error, 1)
	go func() { aDone <- r.s.Ops[pair.A](gate) }()
	select {
	case err := <-aDone:
		return seen, err
	case <-gate.paused:
		seen.paused = true
	}
	waiting := &waitingFS{FS: fsys, blocked: make(chan struct{}, 1)}
	bDone := make(chan error, 1)
	go func() { bDone <- r.s.Ops[pair.B](waiting) }()
	var err error
	bFinished := false
	select {
	case err = <-bDone:
		bFinished = true
	case <-waiting.blocked:
	}
	if bFinished && err == nil {
		seen.middle, err = r.s.State(fsys)
	}
	close(gate.resume)
	if aErr := <-aDone; err == nil {
		err = aErr
	}
	if !bFinished {
		if bErr := <-bDone; err == nil {
			err = bErr
		}
	}
	if err != nil {
		return seen, err
	}
	seen.final, err = r.s.State(fsys)
	return seen, err
}
