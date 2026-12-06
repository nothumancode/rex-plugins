// Package llm calls an OpenAI-compatible chat completions API.
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"rex-plugins/t-rex/config"
)

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type Options struct {
	Model           string
	ReasoningEffort string
	Temperature     *float64
}

var client = &http.Client{Timeout: 10 * time.Minute}

// Chat sends the messages and returns the reply's text. It tries once more
// after a rate limit, a server error, or a dropped connection. When the model
// refuses the reasoning effort, it uses one the model names as supported, or
// none at all, so one setting can serve models with different ranges.
func Chat(ctx context.Context, p config.Provider, key string, msgs []Message, o Options) (string, error) {
	body := map[string]any{"model": o.Model, "messages": msgs}
	if o.ReasoningEffort != "" {
		body["reasoning_effort"] = o.ReasoningEffort
	}
	if o.Temperature != nil {
		body["temperature"] = *o.Temperature
	}
	u := strings.TrimRight(p.BaseURL, "/") + "/chat/completions"
	var last error
	adjusted := false
	for attempt := 0; attempt < 2; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return "", ctx.Err()
			case <-time.After(700 * time.Millisecond):
			}
		}
		data, err := json.Marshal(body)
		if err != nil {
			return "", err
		}
		text, retry, err := once(ctx, u, p, key, data)
		if err == nil {
			return text, nil
		}
		last = err
		var re *effortError
		if errors.As(err, &re) && !adjusted {
			adjusted = true
			if re.supported != "" {
				body["reasoning_effort"] = re.supported
			} else {
				delete(body, "reasoning_effort")
			}
			attempt--
			continue
		}
		if !retry || ctx.Err() != nil {
			break
		}
	}
	return "", last
}

// effortError is a refusal of the reasoning_effort value.
type effortError struct {
	error
	supported string // the lowest value the model says it supports, if any
}

var supportedRE = regexp.MustCompile(`(?i)supported values are:?\s*'([a-z]+)'`)

func once(ctx context.Context, u string, p config.Provider, key string, data []byte) (string, bool, error) {
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(data))
	if err != nil {
		return "", false, err
	}
	hr.Header.Set("Content-Type", "application/json")
	if key != "" {
		hr.Header.Set("Authorization", "Bearer "+key)
	}
	for k, v := range p.Headers {
		hr.Header.Set(k, v)
	}
	resp, err := client.Do(hr)
	if err != nil {
		return "", !errors.Is(err, context.Canceled), fmt.Errorf("llm: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", true, fmt.Errorf("llm: %w", err)
	}
	if resp.StatusCode/100 != 2 {
		retry := resp.StatusCode == 429 || resp.StatusCode >= 500
		err := fmt.Errorf("llm: %s: %s", resp.Status, APIError(raw))
		if resp.StatusCode == 400 && bytes.Contains(raw, []byte("reasoning_effort")) && bytes.Contains(data, []byte(`"reasoning_effort"`)) {
			e := &effortError{error: err}
			if m := supportedRE.FindSubmatch(raw); m != nil {
				e.supported = string(m[1])
			}
			return "", false, e
		}
		return "", retry, err
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content any `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || len(out.Choices) == 0 {
		return "", false, fmt.Errorf("llm: unexpected reply: %.200s", raw)
	}
	return contentText(out.Choices[0].Message.Content), false, nil
}

// contentText accepts content as a string or as a list of text parts.
func contentText(c any) string {
	switch v := c.(type) {
	case string:
		return v
	case []any:
		var b strings.Builder
		for _, part := range v {
			if m, ok := part.(map[string]any); ok {
				if t, ok := m["text"].(string); ok {
					b.WriteString(t)
				}
			}
		}
		return b.String()
	}
	return ""
}

// APIError pulls the message out of an OpenAI-style error body.
func APIError(data []byte) string {
	var e struct {
		Error any `json:"error"`
	}
	if json.Unmarshal(data, &e) == nil && e.Error != nil {
		switch v := e.Error.(type) {
		case string:
			return v
		case map[string]any:
			if m, ok := v["message"].(string); ok {
				return m
			}
		}
	}
	s := strings.TrimSpace(string(data))
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}
