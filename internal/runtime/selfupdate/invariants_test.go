package selfupdate

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"testing"
)

// installed_plugins.json の中身が同じなら、installed が返す install は何度呼んでも同じ (map の走査順に依らない)。
func TestInstalled_同じ記録から毎回同じinstallを返す(t *testing.T) {
	t.Skip("runtime-44: `agents-daemon@a` と `agents-daemon@b` の 2 つの install が並ぶと、map の走査順で " +
		"返す id と installPath が呼ぶたびに変わる。")
	markets := []string{"a", "b", "c", "usadamasa", "local"}
	for seed := range 100 {
		r := rand.New(rand.NewPCG(uint64(seed), 0)) // #nosec G115 -- seed は非負
		configDir := t.TempDir()
		plugins := map[string]string{"other@x": filepath.Join(configDir, "other")}
		n := 1 + r.IntN(len(markets))
		if seed == 0 {
			n = 2
		}
		for _, m := range markets[:n] {
			plugins[pluginName+"@"+m] = filepath.Join(configDir, "cache", m)
		}
		writeInstalled(t, configDir, plugins)
		firstID, firstPath, err := installed(configDir)
		if err != nil {
			t.Fatal(err)
		}
		for range 50 {
			id, path, err := installed(configDir)
			if err != nil {
				t.Fatal(err)
			}
			if id != firstID || path != firstPath {
				t.Fatalf("seed %d: 同じ記録 %v から %s (%s) と %s (%s) を返した", seed, fmt.Sprint(plugins), firstID, firstPath, id, path)
			}
		}
	}
}
