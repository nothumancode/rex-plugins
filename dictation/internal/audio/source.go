package audio

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"time"
)

// Source is something that produces speech: the microphone, or a file played
// back in real time for testing.
type Source interface {
	// Start begins delivering audio. Each chunk is reported to onChunk.
	Start(onChunk func([]int16)) error
	// Stop ends it and returns everything recorded.
	Stop() []int16
	// Name describes the source.
	Name() string
}

// ErrNoMic means this machine has no microphone to record from.
var ErrNoMic = errors.New("no microphone is connected: plug one in or connect a headset, then try again")

// permissionHint says where the operating system lets programs use the
// microphone.
func permissionHint() string {
	switch runtime.GOOS {
	case "darwin":
		return "is microphone access allowed for Rex in System Settings > Privacy & Security > Microphone?"
	case "windows":
		return "is \"Let desktop apps access your microphone\" on in Settings > Privacy & security > Microphone?"
	}
	return "is the input device free, and is PipeWire, PulseAudio or ALSA set up for it?"
}

// File plays a WAV file as if it were being spoken, for trying rex-dictate
// without a microphone.
type File struct {
	Path    string
	samples []int16
	pos     int
	mu      sync.Mutex
	stop    chan struct{}
	done    chan struct{}
}

func (f *File) Name() string { return "file " + f.Path }

func (f *File) Start(onChunk func([]int16)) error {
	data, err := os.ReadFile(f.Path)
	if err != nil {
		return err
	}
	all, err := DecodeWAV(data)
	if err != nil {
		return fmt.Errorf("%s: %w", f.Path, err)
	}
	f.stop, f.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(f.done)
		chunk := SampleRate / 20
		tick := time.NewTicker(50 * time.Millisecond)
		defer tick.Stop()
		for i := 0; i < len(all); i += chunk {
			select {
			case <-f.stop:
				return
			case <-tick.C:
			}
			c := all[i:min(i+chunk, len(all))]
			f.mu.Lock()
			f.samples = append(f.samples, c...)
			f.mu.Unlock()
			if onChunk != nil {
				onChunk(c)
			}
		}
		// Then silence, as a person would leave after speaking.
		for {
			select {
			case <-f.stop:
				return
			case <-tick.C:
			}
			c := make([]int16, chunk)
			f.mu.Lock()
			f.samples = append(f.samples, c...)
			f.mu.Unlock()
			if onChunk != nil {
				onChunk(c)
			}
		}
	}()
	return nil
}

func (f *File) Stop() []int16 {
	if f.stop != nil {
		close(f.stop)
		<-f.done
		f.stop = nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.samples
}
