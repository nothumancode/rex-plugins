// Package stt turns recorded speech into text through an OpenAI-compatible
// transcription API, or Vercel AI Gateway's transcription endpoint.
package stt

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"time"

	"rex-plugins/t-rex/config"
	"rex-plugins/t-rex/llm"
)

type Request struct {
	Audio     []byte // a WAV file
	Model     string
	Languages []string // expected languages, ISO-639-1
	Prompt    string   // what the recording is about, or spelling hints for older models
	Keywords  []string // literal terms that may be spoken, for models that take them
	MediaType string   // defaults to audio/wav
}

// Contextual reports whether the model takes the newer context fields:
// a free-form prompt, keywords, and a list of languages. gpt-transcribe
// and gpt-live-transcribe do; older models take one language and a prompt
// that reads as earlier speech.
func Contextual(model string) bool {
	base := model[strings.LastIndex(model, "/")+1:]
	return strings.HasPrefix(base, "gpt-transcribe") || strings.HasPrefix(base, "gpt-live-transcribe")
}

// Keyword cleans one keyword hint: the API rejects the whole request for a
// keyword with a line break, '<' or '>'.
func Keyword(k string) string {
	k = strings.Map(func(r rune) rune {
		switch r {
		case '<', '>', '\r', '\n', '\t':
			return ' '
		}
		return r
	}, k)
	return strings.Join(strings.Fields(k), " ")
}

// Transcribe sends the audio to the provider and returns the text it heard.
func Transcribe(ctx context.Context, p config.Provider, key string, req Request) (string, error) {
	if req.MediaType == "" {
		req.MediaType = "audio/wav"
	}
	if p.STTAPI == "vercel" {
		return vercel(ctx, p, key, req)
	}
	return openai(ctx, p, key, req)
}

func openai(ctx context.Context, p config.Provider, key string, req Request) (string, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	field := func(k, v string) {
		if v != "" {
			_ = w.WriteField(k, v)
		}
	}
	field("model", req.Model)
	field("prompt", req.Prompt)
	field("response_format", "json")
	if Contextual(req.Model) {
		seen := map[string]bool{}
		for _, k := range req.Keywords {
			if k = Keyword(k); k != "" && !seen[strings.ToLower(k)] && len(seen) < 100 {
				seen[strings.ToLower(k)] = true
				field("keywords[]", k)
			}
		}
		for _, l := range req.Languages {
			field("languages[]", l)
		}
	} else if len(req.Languages) == 1 {
		field("language", req.Languages[0])
	}
	fw, err := w.CreateFormFile("file", "speech.wav")
	if err != nil {
		return "", err
	}
	if _, err := fw.Write(req.Audio); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	u := strings.TrimRight(p.BaseURL, "/") + "/audio/transcriptions"
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, u, &body)
	if err != nil {
		return "", err
	}
	hr.Header.Set("Content-Type", w.FormDataContentType())
	return send(hr, p, key)
}

func vercel(ctx context.Context, p config.Provider, key string, req Request) (string, error) {
	u := p.STTURL
	if u == "" {
		base, err := url.Parse(p.BaseURL)
		if err != nil {
			return "", fmt.Errorf("base_url: %w", err)
		}
		base.Path = "/v4/ai/transcription-model"
		u = base.String()
	}
	payload := map[string]any{
		"audio":     base64.StdEncoding.EncodeToString(req.Audio),
		"mediaType": req.MediaType,
	}
	opts := map[string]any{}
	if len(req.Languages) == 1 {
		opts["language"] = req.Languages[0]
	}
	if req.Prompt != "" {
		opts["prompt"] = req.Prompt
	}
	if len(opts) > 0 {
		vendor, _, _ := strings.Cut(req.Model, "/")
		payload["providerOptions"] = map[string]any{vendor: opts}
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("ai-gateway-protocol-version", "0.0.1")
	hr.Header.Set("ai-transcription-model-specification-version", "4")
	hr.Header.Set("ai-model-id", req.Model)
	return send(hr, p, key)
}

var client = &http.Client{Timeout: 5 * time.Minute}

func send(hr *http.Request, p config.Provider, key string) (string, error) {
	if key != "" {
		hr.Header.Set("Authorization", "Bearer "+key)
	}
	for k, v := range p.Headers {
		hr.Header.Set(k, v)
	}
	resp, err := client.Do(hr)
	if err != nil {
		return "", fmt.Errorf("transcription: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", fmt.Errorf("transcription: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		return "", fmt.Errorf("transcription: %s: %s", resp.Status, llm.APIError(data))
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return "", fmt.Errorf("transcription: unexpected reply: %.200s", data)
	}
	return strings.TrimSpace(out.Text), nil
}
