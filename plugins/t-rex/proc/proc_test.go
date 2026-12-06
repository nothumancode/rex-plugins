package proc

import (
	"os"
	"testing"
)

func TestAlive(t *testing.T) {
	if !Alive(os.Getpid()) {
		t.Fatal("this process should be alive")
	}
	if Alive(0) || Alive(-1) {
		t.Fatal("no such process")
	}
}
