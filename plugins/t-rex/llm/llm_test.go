package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"rex-plugins/t-rex/config"
)

// A model that refuses "none" gets the lowest effort it names instead.
func TestEffortFallback(t *testing.T) {
	var sent []any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		sent = append(sent, body["reasoning_effort"])
		if body["reasoning_effort"] == "none" {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"message":"Unsupported value: 'reasoning_effort' does not support 'none' with this model. Supported values are: 'low', 'medium', 'high', and 'xhigh'.","param":"reasoning_effort"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"}}]}`))
	}))
	defer srv.Close()
	out, err := Chat(context.Background(), config.Provider{BaseURL: srv.URL}, "k", []Message{{Role: "user", Content: "hi"}}, Options{Model: "m", ReasoningEffort: "none"})
	if err != nil || out != "ok" || len(sent) != 2 || sent[1] != "low" {
		t.Fatalf("out=%q err=%v sent=%v", out, err, sent)
	}
}

// A model that takes no reasoning_effort at all gets none.
func TestEffortDropped(t *testing.T) {
	var sent []any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		sent = append(sent, body["reasoning_effort"])
		if _, ok := body["reasoning_effort"]; ok {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"error":{"message":"Unrecognized request argument supplied: reasoning_effort"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":[{"type":"text","text":"ok"}]}}]}`))
	}))
	defer srv.Close()
	out, err := Chat(context.Background(), config.Provider{BaseURL: srv.URL}, "k", nil, Options{Model: "m", ReasoningEffort: "low"})
	if err != nil || out != "ok" || len(sent) != 2 || sent[1] != nil {
		t.Fatalf("out=%q err=%v sent=%v", out, err, sent)
	}
}
