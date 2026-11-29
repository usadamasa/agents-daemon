//go:build !darwin

package daemonstate

import "time"

// ProcessStartTime は macOS 以外では起動時刻を読まず、ok を false で返す。daemon を動かすのは macOS だけで、ほかの OS
// (CI の Linux) では pid の使い回しを起動時刻で見分けない。
func ProcessStartTime(int) (time.Time, bool) {
	return time.Time{}, false
}
