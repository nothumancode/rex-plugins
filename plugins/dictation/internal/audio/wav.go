// Package audio records the microphone and prepares speech for transcription.
// Audio is 16 kHz mono signed 16-bit PCM throughout, which every
// transcription model accepts.
package audio

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

const (
	SampleRate = 16000
	frameMS    = 20
	frameLen   = SampleRate * frameMS / 1000
)

// EncodeWAV wraps PCM samples in a WAV file.
func EncodeWAV(samples []int16) []byte {
	var b bytes.Buffer
	dataLen := uint32(len(samples) * 2)
	b.WriteString("RIFF")
	_ = binary.Write(&b, binary.LittleEndian, 36+dataLen)
	b.WriteString("WAVEfmt ")
	_ = binary.Write(&b, binary.LittleEndian, uint32(16))
	_ = binary.Write(&b, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(&b, binary.LittleEndian, uint16(1)) // mono
	_ = binary.Write(&b, binary.LittleEndian, uint32(SampleRate))
	_ = binary.Write(&b, binary.LittleEndian, uint32(SampleRate*2))
	_ = binary.Write(&b, binary.LittleEndian, uint16(2))
	_ = binary.Write(&b, binary.LittleEndian, uint16(16))
	b.WriteString("data")
	_ = binary.Write(&b, binary.LittleEndian, dataLen)
	_ = binary.Write(&b, binary.LittleEndian, samples)
	return b.Bytes()
}

// DecodeWAV reads a 16-bit PCM WAV file, mixing channels to mono and
// resampling to 16 kHz.
func DecodeWAV(data []byte) ([]int16, error) {
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, errors.New("not a WAV file")
	}
	var channels, bits uint16
	var rate uint32
	var pcm []byte
	for off := 12; off+8 <= len(data); {
		id := string(data[off : off+4])
		size := int(binary.LittleEndian.Uint32(data[off+4 : off+8]))
		body := off + 8
		end := body + size
		if end > len(data) {
			end = len(data)
		}
		switch id {
		case "fmt ":
			if end-body < 16 {
				return nil, errors.New("short fmt chunk")
			}
			if f := binary.LittleEndian.Uint16(data[body:]); f != 1 && f != 0xFFFE {
				return nil, fmt.Errorf("WAV format %d is not PCM", f)
			}
			channels = binary.LittleEndian.Uint16(data[body+2:])
			rate = binary.LittleEndian.Uint32(data[body+4:])
			bits = binary.LittleEndian.Uint16(data[body+14:])
		case "data":
			pcm = data[body:end]
		}
		off = body + size + size%2
	}
	if channels == 0 || pcm == nil {
		return nil, errors.New("WAV file has no audio")
	}
	if bits != 16 {
		return nil, fmt.Errorf("WAV file is %d-bit; only 16-bit PCM is read", bits)
	}
	n := len(pcm) / 2 / int(channels)
	mono := make([]int16, n)
	for i := 0; i < n; i++ {
		sum := 0
		for c := 0; c < int(channels); c++ {
			sum += int(int16(binary.LittleEndian.Uint16(pcm[(i*int(channels)+c)*2:])))
		}
		mono[i] = int16(sum / int(channels))
	}
	return Resample(mono, int(rate)), nil
}

// Resample converts to 16 kHz by linear interpolation.
func Resample(in []int16, rate int) []int16 {
	if rate == SampleRate || rate <= 0 || len(in) == 0 {
		return in
	}
	n := int(int64(len(in)) * SampleRate / int64(rate))
	out := make([]int16, n)
	step := float64(rate) / SampleRate
	for i := range out {
		pos := float64(i) * step
		j := int(pos)
		if j+1 >= len(in) {
			out[i] = in[len(in)-1]
			continue
		}
		frac := pos - float64(j)
		out[i] = int16(float64(in[j])*(1-frac) + float64(in[j+1])*frac)
	}
	return out
}

// Level is the loudness of samples in dBFS, from -100 (silence) to 0.
func Level(samples []int16) float64 {
	if len(samples) == 0 {
		return -100
	}
	var sum float64
	for _, s := range samples {
		v := float64(s) / 32768
		sum += v * v
	}
	rms := math.Sqrt(sum / float64(len(samples)))
	if rms <= 0 {
		return -100
	}
	return math.Max(-100, 20*math.Log10(rms))
}

// Speech finds where speech starts and ends, by comparing each 20 ms frame
// with the recording's own noise floor. ok is false when nothing in the
// recording stands out as speech.
func Speech(samples []int16) (start, end int, ok bool) {
	frames := len(samples) / frameLen
	if frames == 0 {
		return 0, 0, false
	}
	levels := make([]float64, frames)
	for i := range levels {
		levels[i] = Level(samples[i*frameLen : (i+1)*frameLen])
	}
	threshold := SpeechThreshold(levels)
	first, last, loud := -1, -1, 0
	for i, l := range levels {
		if l >= threshold {
			if first < 0 {
				first = i
			}
			last = i
			loud++
		}
	}
	// A cough or a click is not speech: ask for at least 120 ms of it.
	if first < 0 || loud*frameMS < 120 {
		return 0, 0, false
	}
	return first * frameLen, (last + 1) * frameLen, true
}

// SpeechThreshold is the level above which a frame counts as speech: well
// above the quietest tenth of the recording, and never below -50 dBFS.
func SpeechThreshold(levels []float64) float64 {
	if len(levels) == 0 {
		return -50
	}
	sorted := append([]float64(nil), levels...)
	for i := 1; i < len(sorted); i++ {
		for j := i; j > 0 && sorted[j] < sorted[j-1]; j-- {
			sorted[j], sorted[j-1] = sorted[j-1], sorted[j]
		}
	}
	floor := sorted[len(sorted)/10]
	return math.Max(floor+12, -50)
}

// Trim cuts silence from both ends, keeping a little padding so words are
// not clipped. ok is false when there is no speech at all.
func Trim(samples []int16) ([]int16, bool) {
	start, end, ok := Speech(samples)
	if !ok {
		return nil, false
	}
	pad := SampleRate * 300 / 1000
	start = max(0, start-pad)
	end = min(len(samples), end+pad)
	return samples[start:end], true
}

// Duration is how long the samples last, in seconds.
func Duration(samples []int16) float64 { return float64(len(samples)) / SampleRate }
