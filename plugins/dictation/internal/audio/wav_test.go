package audio

import (
	"math"
	"testing"
)

func tone(seconds float64, amp float64) []int16 {
	n := int(seconds * SampleRate)
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(amp * 32767 * math.Sin(2*math.Pi*220*float64(i)/SampleRate))
	}
	return out
}

func TestWAVRoundTrip(t *testing.T) {
	in := tone(0.5, 0.3)
	out, err := DecodeWAV(EncodeWAV(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != len(in) || out[100] != in[100] {
		t.Fatalf("round trip changed the audio: %d vs %d samples", len(out), len(in))
	}
}

func TestResample(t *testing.T) {
	in := make([]int16, 48000)
	if got := len(Resample(in, 48000)); got != SampleRate {
		t.Fatalf("48 kHz second resampled to %d samples", got)
	}
}

func TestTrimFindsSpeech(t *testing.T) {
	var s []int16
	s = append(s, make([]int16, SampleRate)...)   // 1 s silence
	s = append(s, tone(1, 0.3)...)                // 1 s "speech"
	s = append(s, make([]int16, 2*SampleRate)...) // 2 s silence
	out, ok := Trim(s)
	if !ok {
		t.Fatal("speech not found")
	}
	if d := Duration(out); d < 1.4 || d > 1.8 {
		t.Fatalf("trimmed to %.2fs, want about 1.6s (1s plus padding)", d)
	}
}

func TestSilenceIsNotSpeech(t *testing.T) {
	quiet := make([]int16, 3*SampleRate)
	for i := range quiet {
		quiet[i] = int16(i%7 - 3) // a faint hiss
	}
	if _, ok := Trim(quiet); ok {
		t.Fatal("silence was taken for speech")
	}
	click := append(make([]int16, SampleRate), tone(0.04, 0.5)...)
	click = append(click, make([]int16, SampleRate)...)
	if _, ok := Trim(click); ok {
		t.Fatal("a 40 ms click was taken for speech")
	}
}
