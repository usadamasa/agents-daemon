package turnfailure

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
)

const ingestSeeds = 60

// hookEvent は 1 回の hook の入力。effect は受け付けたときの記録への作用で、"fail" は StopFailure の記録を置く、
// "clear" は消す、"reject" は受け付けない (error を返して何も変えない)。errName は StopFailure の error の欄。
type hookEvent struct {
	session string
	input   string
	effect  string
	errName string
}

func randomHookEvent(r *rand.Rand, sessions []string) hookEvent {
	sid := sessions[r.IntN(len(sessions))]
	switch r.IntN(7) {
	case 0, 1:
		errName := []string{"rate_limit", "overloaded", "", "server_error"}[r.IntN(4)]
		return hookEvent{sid, fmt.Sprintf(`{"session_id":%q,"hook_event_name":"StopFailure","error":%q}`, sid, errName), "fail", errName}
	case 2:
		return hookEvent{sid, fmt.Sprintf(`{"session_id":%q,"hook_event_name":"Stop"}`, sid), "clear", ""}
	case 3:
		return hookEvent{sid, fmt.Sprintf(`{"session_id":%q,"hook_event_name":"UserPromptSubmit"}`, sid), "clear", ""}
	case 4:
		return hookEvent{sid, fmt.Sprintf(`{"session_id":%q,"hook_event_name":"Notification"}`, sid), "reject", ""}
	case 5:
		return hookEvent{sid, `{"session_id":"` + sid, "reject", ""}
	default:
		return hookEvent{sid, fmt.Sprintf(`{"session_id":%q,"hook_event_name":"SessionStart","error":"rate_limit"}`, sid), "reject", ""}
	}
}

// どんな hook の並びを当てても、各 session に記録が残るのは、その session に最後に当たった (受け付けた) hook が
// StopFailure のときだけで、残る記録はその StopFailure のもの (error が空なら unknown、観測時刻はそのときの時刻)。
// 受け付けない hook と壊れた入力は、どの session の記録も変えない。別の session の hook も変えない。
func TestIngest_記録は最後のhookがStopFailureのときだけ残る(t *testing.T) {
	sessions := []string{"s1", "s2", "s3"}
	type want struct {
		err string
		at  time.Time
	}
	for seed := range ingestSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), 65)) // #nosec G115 -- seed は非負
		s := New(t.TempDir())
		last := map[string]*want{}
		var applied []string
		at := now
		for step := range 1 + r.IntN(20) {
			ev := randomHookEvent(r, sessions)
			at = at.Add(time.Second)
			err := s.Ingest([]byte(ev.input), at)
			applied = append(applied, ev.input)
			if (err == nil) == (ev.effect == "reject") {
				t.Fatalf("seed %d step %d: Ingest(%s) error = %v (effect %s)", seed, step, ev.input, err, ev.effect)
			}
			switch ev.effect {
			case "fail":
				errName := ev.errName
				if errName == "" {
					errName = "unknown"
				}
				last[ev.session] = &want{errName, at}
			case "clear":
				last[ev.session] = nil
			}
			for _, sid := range sessions {
				got, lerr := s.Load(sid)
				if lerr != nil {
					t.Fatalf("seed %d step %d: Load(%s) error = %v", seed, step, sid, lerr)
				}
				w := last[sid]
				switch {
				case w == nil && got != nil:
					t.Fatalf("seed %d step %d: %s の最後の hook が StopFailure でないのに記録 %+v が残る\n入力: %q", seed, step, sid, got, applied)
				case w != nil && (got == nil || got.Error != w.err || !got.ObservedAt.Equal(w.at)):
					t.Fatalf("seed %d step %d: %s の記録 = %+v, want error=%s at=%v\n入力: %q", seed, step, sid, got, w.err, w.at, applied)
				}
			}
		}
	}
}
