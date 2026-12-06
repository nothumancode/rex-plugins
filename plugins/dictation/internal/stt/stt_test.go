package stt

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"rex-plugins/t-rex/config"
)

func TestOpenAIMultipart(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("request: %s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			t.Fatal(err)
		}
		data, _ := io.ReadAll(f)
		if string(data) != "RIFF" || r.FormValue("model") != "m" || r.FormValue("prompt") != "hint" || r.FormValue("language") != "" || r.FormValue("keywords[]") != "" {
			t.Errorf("form: model=%q prompt=%q file=%q", r.FormValue("model"), r.FormValue("prompt"), data)
		}
		_, _ = w.Write([]byte(`{"text":"  hello  "}`))
	}))
	defer srv.Close()
	got, err := Transcribe(context.Background(), config.Provider{BaseURL: srv.URL + "/v1/"}, "k",
		Request{Audio: []byte("RIFF"), Model: "m", Prompt: "hint", Keywords: []string{"Rex"}})
	if err != nil || got != "hello" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestContextFields(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Fatal(err)
		}
		kw := r.MultipartForm.Value["keywords[]"]
		if len(kw) != 2 || kw[0] != "Claude Code" || kw[1] != "a b" || r.FormValue("languages[]") != "en" || r.FormValue("language") != "" {
			t.Errorf("fields: %v", r.MultipartForm.Value)
		}
		_, _ = w.Write([]byte(`{"text":"ok","languages":[{"code":"en"}]}`))
	}))
	defer srv.Close()
	_, err := Transcribe(context.Background(), config.Provider{BaseURL: srv.URL}, "k", Request{
		Audio: []byte("x"), Model: "openai/gpt-transcribe", Languages: []string{"en"},
		Keywords: []string{"Claude Code", "claude code", " <a\nb> ", ""},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !Contextual("gpt-live-transcribe") || Contextual("gpt-4o-mini-transcribe") || Contextual("whisper-1") {
		t.Error("Contextual")
	}
}

func TestVercel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v4/ai/transcription-model" || r.Header.Get("ai-model-id") != "openai/gpt-4o-mini-transcribe" {
			t.Errorf("request: %s model %q", r.URL.Path, r.Header.Get("ai-model-id"))
		}
		var body struct {
			Audio           string                    `json:"audio"`
			MediaType       string                    `json:"mediaType"`
			ProviderOptions map[string]map[string]any `json:"providerOptions"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		audio, _ := base64.StdEncoding.DecodeString(body.Audio)
		if string(audio) != "RIFF" || body.MediaType != "audio/wav" || body.ProviderOptions["openai"]["language"] != "en" {
			t.Errorf("body: %+v", body)
		}
		_, _ = w.Write([]byte(`{"text":"hi","segments":[]}`))
	}))
	defer srv.Close()
	got, err := Transcribe(context.Background(), config.Provider{BaseURL: srv.URL + "/v1", STTAPI: "vercel"}, "k",
		Request{Audio: []byte("RIFF"), Model: "openai/gpt-4o-mini-transcribe", Languages: []string{"en"}})
	if err != nil || got != "hi" {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestErrorMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		_, _ = w.Write([]byte(`{"error":{"message":"Incorrect API key"}}`))
	}))
	defer srv.Close()
	_, err := Transcribe(context.Background(), config.Provider{BaseURL: srv.URL}, "k", Request{Audio: []byte("x")})
	if err == nil || err.Error() != "transcription: 401 Unauthorized: Incorrect API key" {
		t.Fatalf("error: %v", err)
	}
}
