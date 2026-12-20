package worklog

// models/work の Work.tla から作った入力と答え (WorkGen.tla) で、実物の Store を動かす。操作 1 つごとの前後の状態と、
// 操作 2 つを重ねたときの途中と最後の状態が、モデルの答えと同じことを見る。

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/usadamasa/agents-daemon/internal/modeltest"
	"github.com/usadamasa/agents-daemon/internal/statefile"
	"github.com/usadamasa/agents-daemon/internal/statefs"
	"github.com/usadamasa/agents-daemon/internal/statefs/statefsmem"
)

// modelNow は操作の時刻。メモリ上の FS は書いた時刻に実時刻を付けるので、保持期間の判定も実時刻で行う。
var modelNow = time.Now()

func modelStore(fsys statefs.FS) Store {
	s := NewFS(fsys, "/state")
	s.repoKey = func(cwd string) string { return cwd }
	return s
}

func modelPath(s Store) string { return filepath.Join(s.Dir, "s1.json") }

// workState は記録を Work.tla の work と expired にする。モデルに無い欄は落とす。
func workState(fsys statefs.FS) (modeltest.State, error) {
	s := modelStore(fsys)
	rec, present := s.Get("s1")
	expired := false
	if present {
		info, err := fsys.Stat(modelPath(s))
		if err != nil {
			return nil, err
		}
		expired = modelNow.Sub(info.ModTime()) > Retention
	}
	subject := "none"
	if rec.Subject != "" {
		subject = rec.Origin
	}
	tla := func(b bool) string { return strings.ToUpper(strconv.FormatBool(b)) }
	return modeltest.State{
		"present": tla(present), "subject": subject, "inferred": tla(rec.Inferred != ""), "ended": tla(Ended(rec)),
		"turns": strconv.Itoa(rec.Turns), "expired": tla(expired),
	}, nil
}

func ingest(event string, fields ...string) func(Store) error {
	return func(s Store) error {
		_, err := s.Ingest(hook(event, fields...), modelNow)
		return err
	}
}

// edit は `work set`。記録が無ければ失敗して何も変えないのが、モデルの答えと同じ動き。
func edit(change Change) func(Store) error {
	return func(s Store) error {
		_, err := s.Set("s1", change, modelNow)
		if err != nil && strings.Contains(err.Error(), "作業の記録が無い") {
			return nil
		}
		return err
	}
}

var workOps = map[string]func(Store) error{
	"start":  ingest("SessionStart", `"source": "startup"`),
	"resume": ingest("SessionStart", `"source": "resume"`),
	"prompt": ingest("UserPromptSubmit", `"prompt": "次"`),
	"stop":   ingest("Stop", `"last_assistant_message": "済"`),
	"end":    ingest("SessionEnd", `"reason": "other"`),
	"infer":  edit(Change{Inferred: new("推定")}),
	"human":  edit(Change{Subject: new("人の題")}),
	"prune": func(s Store) error {
		_, err := s.Prune(modelNow)
		return err
	},
	"expire": func(s Store) error { return s.Touch([]string{"s1"}, modelNow.Add(-Retention-time.Hour)) },
}

// workSubject は実物の Store。wrap は操作が使う FS を包む。
func workSubject(wrap func(statefs.FS) statefs.FS) modeltest.Subject {
	ops := map[string]func(statefs.FS) error{}
	for name, op := range workOps {
		ops[name] = func(fsys statefs.FS) error { return op(modelStore(wrap(fsys))) }
	}
	return modeltest.Subject{New: statefsmem.New, Ops: ops, State: workState}
}

func workModel(t *testing.T) modeltest.Model {
	t.Helper()
	m, err := modeltest.Generate(filepath.Join("..", "..", "models", "work"), "WorkGen")
	if err != nil {
		t.Fatal(err)
	}
	// モデルから操作が落ちると、その操作は確かめたことにならない。
	seen := map[string]bool{}
	for _, step := range m.Steps {
		seen[step.Op] = true
	}
	for op := range workOps {
		if !seen[op] {
			t.Errorf("モデルの書き出しに操作 %s が無い", op)
		}
	}
	return m
}

// lockFree は排他の無い FS。読んだ後の書き込みを守らない実装の代わりにする。
type lockFree struct{ statefs.FS }

type unheld struct{}

func (unheld) Unlock() error { return nil }

func (lockFree) Lock(string, statefs.Mode) (statefs.Held, error) { return unheld{}, nil }

func (lockFree) TryLock(string) (statefs.Held, error) { return unheld{}, nil }

func TestStore_モデルの答えどおりに動く(t *testing.T) {
	m := workModel(t)
	t.Run("実物のStore", func(t *testing.T) {
		diffs, err := modeltest.Replay(m, workSubject(func(fsys statefs.FS) statefs.FS { return fsys }))
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range diffs {
			t.Error(d)
		}
	})
	// 比べ方が甘いと、どの実装も通る。更新を失う実装を落とすことを確かめる。
	t.Run("更新を失う実装は落ちる", func(t *testing.T) {
		diffs, err := modeltest.Replay(m, workSubject(func(fsys statefs.FS) statefs.FS { return lockFree{fsys} }))
		if err != nil {
			t.Fatal(err)
		}
		if len(diffs) == 0 {
			t.Error("排他の無い実装がモデルの答えどおりに動いた")
		}
	})
}

// モデルに無い欄は、どの操作でも、その操作が書くもののほかは変わらない。
func TestStore_操作は自分の欄のほかを変えない(t *testing.T) {
	owned := map[string][]string{
		"start": nil, "expire": nil, "prune": nil,
		"resume": {"EndedAt", "EndReason"},
		"prompt": {"Turns", "PromptedAt", "Subject", "Origin"},
		"stop":   {"Summary", "StoppedAt"},
		"end":    {"EndedAt", "EndReason"},
		"infer":  {"Inferred"},
		"human":  {"Subject", "Origin"},
	}
	at := modelNow.Add(-time.Hour)
	before := Record{
		SessionID: "s1", StartedAt: at, UpdatedAt: at, PromptedAt: &at, StoppedAt: &at, EndedAt: &at, EndReason: "other",
		Subject: "題", Origin: OriginPrompt, Inferred: "前の推定", Summary: "前の要約", Turns: 3, Compactions: 2,
		CWD: "/w", Repo: "/w", Prs: []string{"pr:o/r#1"},
	}
	for name, op := range workOps {
		t.Run(name, func(t *testing.T) {
			s := modelStore(statefsmem.New())
			if err := statefile.WriteJSONAtomic(s.FS, modelPath(s), ".work.*", before); err != nil {
				t.Fatal(err)
			}
			if err := op(s); err != nil {
				t.Fatal(err)
			}
			after := mustGet(t, s, "s1")
			want, got := fields(t, before), fields(t, after)
			for _, f := range append(owned[name], "UpdatedAt") {
				delete(want, f)
				delete(got, f)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("%s の後 = %v, want %v", name, got, want)
			}
		})
	}
}

// fields は記録の欄の名前から JSON の値を引く。
func fields(t *testing.T, rec Record) map[string]string {
	t.Helper()
	out := map[string]string{}
	v := reflect.ValueOf(rec)
	for i := range v.NumField() {
		data, err := json.Marshal(v.Field(i).Interface())
		if err != nil {
			t.Fatal(err)
		}
		out[v.Type().Field(i).Name] = string(data)
	}
	return out
}
