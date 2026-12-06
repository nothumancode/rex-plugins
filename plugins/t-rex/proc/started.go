package proc

import (
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Started returns when the process started, to the second, from ps's
// elapsed time, which macOS, Linux and the BSDs all print the same way.
func Started(pid int) (time.Time, bool) {
	if runtime.GOOS == "windows" || pid <= 0 {
		return time.Time{}, false
	}
	now := time.Now()
	out, err := exec.Command("ps", "-o", "etime=", "-p", strconv.Itoa(pid)).Output()
	if err != nil {
		return time.Time{}, false
	}
	d, ok := ParseElapsed(strings.TrimSpace(string(out)))
	if !ok {
		return time.Time{}, false
	}
	return now.Add(-d), true
}

// ParseElapsed reads ps's etime, [[dd-]hh:]mm:ss.
func ParseElapsed(s string) (time.Duration, bool) {
	var days int
	if d, rest, ok := strings.Cut(s, "-"); ok {
		n, err := strconv.Atoi(d)
		if err != nil {
			return 0, false
		}
		days, s = n, rest
	}
	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	secs := 0
	for _, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return 0, false
		}
		secs = secs*60 + n
	}
	return time.Duration(days*86400+secs) * time.Second, true
}
