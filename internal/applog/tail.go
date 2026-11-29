package applog

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// TailLogLines は path の末尾 n 行を返す。ファイルが存在しない場合は
// (まだログが無い、あるいは daemon が動いていない) 空スライスを返す。
func TailLogLines(path string, n int) ([]string, error) {
	f, err := os.Open(path) // #nosec G304 -- 呼び出し元が固定パスを渡す
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("ログファイルを開けません: %w", err)
	}
	defer func() { _ = f.Close() }()

	// 行の長さに上限を置かない (長い reason を持つ events.log の行でも末尾を返す)。
	var lines []string
	r := bufio.NewReader(f)
	for {
		line, err := r.ReadString('\n')
		if line != "" {
			line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
			lines = append(lines, line)
			if len(lines) > n {
				lines = lines[1:]
			}
		}
		if errors.Is(err, io.EOF) {
			return lines, nil
		}
		if err != nil {
			return nil, fmt.Errorf("ログファイルの読み込みに失敗: %w", err)
		}
	}
}
