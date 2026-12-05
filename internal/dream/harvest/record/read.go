package record

import (
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"

	"github.com/spf13/afero"

	"github.com/usadamasa/agents-daemon/internal/dream"
	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// LoadForProject は harvest ディレクトリ配下の全 jsonl から、
// cwd_project が指定 canonical と一致するセッションだけを読み込む。
// ディレクトリが存在しない場合は空スライスと nil error を返す (未 harvest 状態を許容)。
//
// 同じ session_id の record が 2 つの日付のファイルにあるとき (ts の無い record を日付の境目の前後で書いたとき) は、
// 日付の新しいファイルの record を 1 件だけ返す。
func LoadForProject(fsys statefs.FS, harvestDir, project string) ([]Record, error) {
	var out []Record
	index := map[string]int{}
	err := afero.Walk(fsys, harvestDir, func(path string, info fs.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() {
			return nil
		}
		if filepath.Ext(path) != ".jsonl" {
			return nil
		}
		recs, err := readProjectFile(fsys, path, project)
		if err != nil {
			return err
		}
		// Walk は名前の順 (YYYY-MM-DD の昇順) に回るので、後に読んだ record で置き換える。
		for _, rec := range recs {
			if i, ok := index[rec.SessionID]; ok {
				out[i] = rec
				continue
			}
			index[rec.SessionID] = len(out)
			out = append(out, rec)
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	return out, nil
}

// readProjectFile は 1 つの harvest jsonl から project 一致 record を返す。
func readProjectFile(fsys statefs.FS, path, project string) ([]Record, error) {
	f, err := fsys.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	var out []Record
	scanner := dream.NewScanner(f)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		var rec Record
		if err := json.Unmarshal(line, &rec); err != nil {
			continue
		}
		if rec.CWDProject != project {
			continue
		}
		out = append(out, rec)
	}
	return out, scanner.Err()
}
