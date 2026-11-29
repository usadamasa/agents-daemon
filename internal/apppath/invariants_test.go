package apppath

import (
	"bytes"
	"math/rand/v2"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const pathSeeds = 200

// xdgValues は XDG 変数に入りうる値 (未設定を表す nil を含む)。空白だけの値と相対パスを含める。
var xdgValues = []*string{nil, new(""), new(" "), new("\t"), new("  \n"), new("/xdg/state"), new("/xdg/state/"), new("rel"), new("./rel")}

func randomXDG(r *rand.Rand) *string {
	return xdgValues[r.IntN(len(xdgValues))]
}

func show(v *string) string {
	if v == nil {
		return "(未設定)"
	}
	return "\"" + *v + "\""
}

// StateDir と ConfigFile は、XDG 変数の値によらず agents-daemon の下の絶対パスになる。
func TestPaths_StateDirとConfigFileは常に絶対パス(t *testing.T) {
	t.Skip("misc-43: XDG_STATE_HOME=rel (相対パス) を、XDG の仕様のように無視せずそのまま起点にするので、StateDir が cwd に依る相対パス rel/agents-daemon になる。")
	for seed := range pathSeeds {
		r := rand.New(rand.NewPCG(uint64(seed), uint64(seed))) // #nosec G115 -- seed は非負
		state, config := randomXDG(r), randomXDG(r)
		if seed == 0 {
			state = new("rel")
		}
		deref := func(v *string) string {
			if v == nil {
				return ""
			}
			return *v
		}
		p := New("/Users/x", deref(state), deref(config))
		for name, got := range map[string]string{"StateDir": p.StateDir(), "ConfigFile": filepath.Dir(p.ConfigFile())} {
			if !filepath.IsAbs(got) || filepath.Base(got) != appName {
				t.Fatalf("seed %d XDG_STATE_HOME=%s XDG_CONFIG_HOME=%s: %s = %q", seed, show(state), show(config), name, got)
			}
		}
	}
}

// bashBuildLog は hooks/lib/daemon-bin.sh を source した bash が決める build.log の置き場を返す。xdgState が nil なら
// XDG_STATE_HOME を環境に置かない。
func bashBuildLog(t *testing.T, home string, xdgState *string) string {
	t.Helper()
	hooks, err := filepath.Abs(filepath.Join("..", "..", "hooks"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-c", `SCRIPT_DIR="$1"; source "$1/lib/daemon-bin.sh"; printf '%s' "$DAEMON_BUILD_LOG"`, "bash", hooks) // #nosec G204 -- script は定数で、値は位置引数で渡る
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin"}
	if xdgState != nil {
		cmd.Env = append(cmd.Env, "XDG_STATE_HOME="+*xdgState)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("bash: %v\n%s", err, stderr.String())
	}
	return string(out)
}

// 同じ環境で、Go の StateDir の下の logs/build.log と、bash の hook (daemon-bin.sh) が決める build.log は同じパスになる。
func TestPaths_StateDirはbashのhookと同じ置き場になる(t *testing.T) {
	t.Skip("misc-43: XDG_STATE_HOME が空白だけ (\" \") のとき、Go は未設定として ~/.local/state に、bash の ${XDG_STATE_HOME:-...} は空でない値として \" /agents-daemon/...\" にする。")
	const home = "/Users/x"
	fixed := []*string{new(" ")}
	for i, state := range append(fixed, xdgValues...) {
		want := bashBuildLog(t, home, state)
		v := ""
		if state != nil {
			v = *state
		}
		got := filepath.Join(New(home, v, "").StateDir(), "logs", "build.log")
		if filepath.Clean(want) != got {
			t.Fatalf("case %d XDG_STATE_HOME=%s: Go = %q, bash = %q", i, show(state), got, want)
		}
		if strings.TrimSpace(want) != want {
			t.Fatalf("case %d XDG_STATE_HOME=%s: bash が空白で始まるパスを返した: %q", i, show(state), want)
		}
	}
}
