package session

import (
	"context"
	"os"
	"testing"
	"time"
)

func TestStopReachesTheRecorder(t *testing.T) {
	t.Setenv("REX_DICTATE_STATE_DIR", t.TempDir())
	if a, err := Stop(false, ""); a != nil || err != nil {
		t.Fatalf("nothing is recording: %v %v", a, err)
	}
	if err := Claim(Active{Mode: "generic", Recording: true}); err != nil {
		t.Fatal(err)
	}
	defer Release()
	if cur, ok := Current(); !ok || cur.PID != os.Getpid() {
		t.Fatalf("current: %+v %v", cur, ok)
	}
	got := make(chan Control, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Watch(ctx, func(c Control) { got <- c })
	if a, err := Stop(true, "email"); a == nil || err != nil {
		t.Fatalf("stop: %v %v", a, err)
	}
	select {
	case c := <-got:
		if c.Action != ActStopSubmit || c.Mode != "email" {
			t.Fatalf("control: %+v", c)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the recorder never saw the stop")
	}
	if err := Claim(Active{}); err != nil {
		t.Fatal("the same process may claim again")
	}
}
