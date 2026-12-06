//go:build !cgo

package audio

import "errors"

// MicSupported reports whether this build can record from a microphone.
const MicSupported = false

var errNoCgo = errors.New("this build of rex-dictate cannot record (it was built without cgo); dictate with the keyboard's microphone instead")

// Mic is unavailable in a build without cgo.
type Mic struct{}

func NewMic() *Mic                       { return &Mic{} }
func (m *Mic) Name() string              { return "" }
func (m *Mic) Start(func([]int16)) error { return errNoCgo }
func (m *Mic) Stop() []int16             { return nil }

// Devices is unavailable in a build without cgo.
func Devices() ([]string, string, error) { return nil, "", errNoCgo }
