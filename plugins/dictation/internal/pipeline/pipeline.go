// Package pipeline turns recorded speech into the text a mode asks for:
// transcription, spoken commands, then cleanup by a language model.
package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "rex-plugins/dictation" // its defaults
	"rex-plugins/dictation/internal/audio"
	"rex-plugins/dictation/internal/localstt"
	"rex-plugins/dictation/internal/stt"
	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/modes"
	"rex-plugins/t-rex/pane"
	"rex-plugins/t-rex/secret"
	"rex-plugins/t-rex/target"
	"rex-plugins/t-rex/transform"
)

// ErrNoSpeech means the recording held nothing that sounded like speech.
var ErrNoSpeech = errors.New("no speech heard")

type Stage string

const (
	Transcribing Stage = "transcribing"
	Cleaning     Stage = "cleaning"
)

type Result struct {
	Mode       string  `json:"mode"`
	Raw        string  `json:"raw"`
	Text       string  `json:"text"`
	Submit     bool    `json:"submit"`
	SpokenMode bool    `json:"spoken_mode,omitempty"`
	Seconds    float64 `json:"seconds"`
	STTMS      int64   `json:"stt_ms"`
	CleanupMS  int64   `json:"cleanup_ms"`
	Target     string  `json:"target,omitempty"`
}

type Runner struct {
	Cfg    *config.Config
	Modes  *modes.Set
	Target target.Info
	// OnStage is told when each stage starts.
	OnStage func(Stage, string)
}

// Prepare trims silence and encodes the recording for transcription.
func Prepare(samples []int16) ([]byte, float64, error) {
	trimmed, ok := audio.Trim(samples)
	if !ok {
		return nil, 0, ErrNoSpeech
	}
	return audio.EncodeWAV(trimmed), audio.Duration(trimmed), nil
}

// Transcribe turns a WAV recording into raw text.
func (r *Runner) Transcribe(ctx context.Context, wav []byte) (string, error) {
	t := r.Cfg.Transcription
	p, err := r.Cfg.ProviderFor(t.Provider)
	if err != nil {
		return "", err
	}
	if p.Managed {
		wait, cancel := context.WithTimeout(ctx, 10*time.Minute)
		err := localstt.WaitReady(wait, r.Cfg)
		cancel()
		if err != nil {
			return "", err
		}
	}
	key, err := secret.Key(ctx, t.Provider, p)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, transform.Seconds(t.TimeoutSeconds, 60))
	defer cancel()
	return stt.Transcribe(ctx, p, key, r.sttRequest(wav))
}

// sttRequest tells the transcriber what to expect. Models that take context
// get a description of the dictation and the words as keywords. Older ones
// get a glossary as their prompt. Naming the modes matters for those: with a
// bare word list, some dropped a spoken "email mode" at the start as noise.
func (r *Runner) sttRequest(wav []byte) stt.Request {
	t := r.Cfg.Transcription
	req := stt.Request{Audio: wav, Model: t.Model, Languages: Languages(t.Language)}
	var modes []string
	if r.Cfg.VoiceModeSwitch && r.Modes != nil {
		for _, m := range r.Modes.List() {
			modes = append(modes, strings.ToLower(m.Title)+" mode")
		}
	}
	if stt.Contextual(t.Model) {
		ctx := "Someone dictating into a terminal app: shell commands, prompts for AI coding agents, emails and messages."
		if len(modes) > 0 {
			ctx += ` They may start by naming a mode, such as "email mode", and end with "send it".`
		}
		if d := r.Target.Describe(); d != "" {
			ctx += " The text is going to " + d + "."
		}
		req.Prompt = ctx
		req.Keywords = append(append(r.Cfg.Words(), modes...), r.Cfg.SubmitPhrases...)
		return req
	}
	var parts []string
	if words := r.Cfg.Words(); len(words) > 0 {
		parts = append(parts, "Glossary: "+strings.Join(words, ", ")+".")
	}
	if len(modes) > 0 {
		parts = append(parts, "Modes: "+strings.Join(modes, ", ")+".")
	}
	req.Prompt = strings.Join(parts, " ")
	return req
}

// Languages splits the language setting, such as "en" or "en, fr".
func Languages(s string) []string {
	var out []string
	for _, l := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' }) {
		out = append(out, strings.ToLower(l))
	}
	return out
}

// Finish applies spoken commands to the raw text, then the mode's cleanup.
func (r *Runner) Finish(ctx context.Context, raw, mode string) (Result, error) {
	res := Result{Raw: raw, Mode: mode, Target: r.Target.Describe()}
	text := strings.TrimSpace(raw)
	if r.Cfg.VoiceModeSwitch {
		if name, rest, ok := SpokenMode(text, r.Modes.List()); ok {
			res.Mode, res.SpokenMode, text = name, true, rest
		}
	}
	text, res.Submit = SpokenSubmit(text, r.Cfg.SubmitPhrases)
	m, ok := r.Modes.Get(res.Mode)
	if !ok {
		return res, fmt.Errorf("no mode named %q", res.Mode)
	}
	res.Submit = res.Submit || m.Submit
	if text == "" || m.Raw {
		res.Text = text
		if r.Target.OneLine {
			res.Text = pane.Flatten(text)
		}
		return res, nil
	}
	if r.OnStage != nil {
		r.OnStage(Cleaning, m.Title)
	}
	start := time.Now()
	out, err := r.Clean(ctx, m, text)
	res.CleanupMS = time.Since(start).Milliseconds()
	if err != nil {
		return res, err
	}
	res.Text = out
	return res, nil
}

// Clean asks the model to reshape text as the mode says.
func (r *Runner) Clean(ctx context.Context, m modes.Mode, text string) (string, error) {
	return transform.Run(ctx, r.Cfg, m, r.Target, text, transform.Speech)
}

// Entry is one line of history.jsonl.
type Entry struct {
	Time time.Time `json:"time"`
	Result
	Error string `json:"error,omitempty"`
}

func HistoryPath() string   { return filepath.Join(config.DictationStateDir(), "history.jsonl") }
func LastAudioPath() string { return filepath.Join(config.DictationStateDir(), "last.wav") }

// Record appends to the history.
func Record(res Result, err error) {
	e := Entry{Time: time.Now(), Result: res}
	if err != nil {
		e.Error = err.Error()
	}
	data, merr := json.Marshal(e)
	if merr != nil {
		return
	}
	if os.MkdirAll(config.DictationStateDir(), 0o700) != nil {
		return
	}
	f, ferr := os.OpenFile(HistoryPath(), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if ferr != nil {
		return
	}
	defer f.Close()
	_, _ = f.Write(append(data, '\n'))
}

// SaveAudio keeps the last recording, so it can be processed again.
func SaveAudio(wav []byte) {
	if os.MkdirAll(config.DictationStateDir(), 0o700) == nil {
		_ = os.WriteFile(LastAudioPath(), wav, 0o600)
	}
}

// History returns the last n entries, newest last.
func History(n int) ([]Entry, error) {
	data, err := os.ReadFile(HistoryPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if n > 0 && len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	var out []Entry
	for _, l := range lines {
		var e Entry
		if json.Unmarshal([]byte(l), &e) == nil {
			out = append(out, e)
		}
	}
	return out, nil
}
