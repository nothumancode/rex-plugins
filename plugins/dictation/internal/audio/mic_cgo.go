//go:build cgo

package audio

import (
	"fmt"
	"strings"
	"sync"
	"unsafe"

	"github.com/gen2brain/malgo"
)

// MicSupported reports whether this build can record from a microphone.
const MicSupported = true

// backends are the real audio systems, in miniaudio's order; each is tried
// only where it exists. Leaving out the null backend keeps a machine whose
// audio libraries can't be loaded from looking as if it had a microphone.
var backends = []malgo.Backend{
	malgo.BackendWasapi, malgo.BackendDsound, malgo.BackendWinmm,
	malgo.BackendCoreaudio,
	malgo.BackendSndio, malgo.BackendAudio4, malgo.BackendOss,
	malgo.BackendPulseaudio, malgo.BackendAlsa, malgo.BackendJack,
	malgo.BackendAaudio, malgo.BackendOpensl,
}

// Mic records the default input device.
type Mic struct {
	mu      sync.Mutex
	ctx     *malgo.AllocatedContext
	dev     *malgo.Device
	samples []int16
	name    string
}

func NewMic() *Mic { return &Mic{} }

func (m *Mic) Name() string { return m.name }

func (m *Mic) Start(onChunk func([]int16)) error {
	ctx, err := malgo.InitContext(backends, malgo.ContextConfig{}, nil)
	if err != nil {
		return fmt.Errorf("audio: %w", err)
	}
	devices, err := ctx.Devices(malgo.Capture)
	if err != nil || len(devices) == 0 {
		_ = ctx.Uninit()
		ctx.Free()
		return ErrNoMic
	}
	m.name = devices[0].Name()
	for _, d := range devices {
		if d.IsDefault != 0 {
			m.name = d.Name()
		}
	}
	m.name = strings.TrimRight(m.name, "\x00")
	cfg := malgo.DefaultDeviceConfig(malgo.Capture)
	cfg.Capture.Format = malgo.FormatS16
	cfg.Capture.Channels = 1
	cfg.SampleRate = SampleRate
	cfg.PeriodSizeInMilliseconds = 50
	cfg.Alsa.NoMMap = 1
	callbacks := malgo.DeviceCallbacks{
		Data: func(_, input []byte, frames uint32) {
			if frames == 0 || len(input) < 2 {
				return
			}
			n := len(input) / 2
			chunk := make([]int16, n)
			copy(chunk, unsafe.Slice((*int16)(unsafe.Pointer(&input[0])), n))
			m.mu.Lock()
			m.samples = append(m.samples, chunk...)
			m.mu.Unlock()
			if onChunk != nil {
				onChunk(chunk)
			}
		},
	}
	dev, err := malgo.InitDevice(ctx.Context, cfg, callbacks)
	if err != nil {
		_ = ctx.Uninit()
		ctx.Free()
		return fmt.Errorf("audio: cannot open %s: %w", m.name, err)
	}
	if err := dev.Start(); err != nil {
		dev.Uninit()
		_ = ctx.Uninit()
		ctx.Free()
		return fmt.Errorf("audio: cannot start %s: %w (%s)", m.name, err, permissionHint())
	}
	m.ctx, m.dev = ctx, dev
	return nil
}

func (m *Mic) Stop() []int16 {
	if m.dev != nil {
		_ = m.dev.Stop()
		m.dev.Uninit()
		m.dev = nil
	}
	if m.ctx != nil {
		_ = m.ctx.Uninit()
		m.ctx.Free()
		m.ctx = nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.samples
}

// Devices lists the input devices and names the default one.
func Devices() (names []string, def string, err error) {
	ctx, err := malgo.InitContext(backends, malgo.ContextConfig{}, nil)
	if err != nil {
		return nil, "", fmt.Errorf("audio: %w", err)
	}
	defer func() { _ = ctx.Uninit(); ctx.Free() }()
	devices, err := ctx.Devices(malgo.Capture)
	if err != nil {
		return nil, "", err
	}
	for _, d := range devices {
		n := strings.TrimRight(d.Name(), "\x00")
		names = append(names, n)
		if d.IsDefault != 0 {
			def = n
		}
	}
	if def == "" && len(names) > 0 {
		def = names[0]
	}
	return names, def, nil
}
