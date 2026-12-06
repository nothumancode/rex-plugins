package proc

import (
	"os"
	"testing"
	"time"
)

func TestParseElapsed(t *testing.T) {
	for in, want := range map[string]time.Duration{
		"00:05":       5 * time.Second,
		"01:02:03":    time.Hour + 2*time.Minute + 3*time.Second,
		"2-00:00:01":  48*time.Hour + time.Second,
		"10-10:10:10": 10*24*time.Hour + 10*time.Hour + 10*time.Minute + 10*time.Second,
	} {
		if got, ok := ParseElapsed(in); !ok || got != want {
			t.Errorf("%s: got %v %v, want %v", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "5", "a:b", "1-2-3:4"} {
		if _, ok := ParseElapsed(bad); ok {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestStartedSelf(t *testing.T) {
	start, ok := Started(os.Getpid())
	if !ok {
		t.Skip("no ps here")
	}
	if d := time.Since(start); d < 0 || d > 10*time.Minute {
		t.Fatalf("this test started %v ago?", d)
	}
}
