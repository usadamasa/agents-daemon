package selfupdate

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"testing"
)

// installed_plugins.json の中身が同じなら、installed が返す install (か error) は何度呼んでも同じ (map の走査順に依らない)。
// install が複数あれば、どれも選ばず error を返す。
func TestInstalled_同じ記録から毎回同じinstallを返す(t *testing.T) {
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
		firstID, firstPath, firstErr := installed(configDir)
		if (firstErr != nil) != (n > 1) {
			t.Fatalf("seed %d: install %d 個の記録で error = %v", seed, n, firstErr)
		}
		for range 50 {
			id, path, err := installed(configDir)
			if fmt.Sprint(err) != fmt.Sprint(firstErr) {
				t.Fatalf("seed %d: 同じ記録 %v から error %v と %v を返した", seed, fmt.Sprint(plugins), firstErr, err)
			}
			if id != firstID || path != firstPath {
				t.Fatalf("seed %d: 同じ記録 %v から %s (%s) と %s (%s) を返した", seed, fmt.Sprint(plugins), firstID, firstPath, id, path)
			}
		}
	}
}
