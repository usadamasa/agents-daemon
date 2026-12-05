package eventlog

import (
	"errors"
	"time"

	"github.com/usadamasa/agents-daemon/internal/statefs"
)

// Log は FS の上の stateDir のログへ書く。
type Log struct {
	FS       statefs.FS
	StateDir string
}

// NewFS は fsys の上の stateDir のログへ書く Log を返す。
func NewFS(fsys statefs.FS, stateDir string) Log {
	return Log{FS: fsys, StateDir: stateDir}
}

// Record は OS の FS の stateDir のログへ出来事を 1 行書く (Log.Record)。
func Record(stateDir, session, event string, kv []string, now time.Time) error {
	return NewFS(statefs.OS(), stateDir).Record(session, event, kv, now)
}

// Record は出来事 event をログに 1 行書く。kv は key=value の並びで、先頭に session を添える (空なら
// 添えない)。
func (l Log) Record(session, event string, kv []string, now time.Time) error {
	if !validEvent(event) {
		return errors.New("出来事の名前は小文字、数字、. と - だけにする")
	}
	fields, err := parseFields(kv)
	if err != nil {
		return err
	}
	if session != "" {
		fields = append([]field{f("session", session)}, fields...)
	}
	l.write(func() time.Time { return now }, event, fields...)
	return nil
}
