package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestStreamValidation(t *testing.T) {
	_, err := Stream(context.Background(), Config{Provider: OpenAI, BaseURL: "http://127.0.0.1"}, Request{Text: "hi"}, nil)
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("missing key/model err = %v, want ErrNotConfigured", err)
	}
	_, err = Stream(context.Background(), Config{Provider: "unknown", APIKey: "k", Model: "m"}, Request{Text: "hi"}, nil)
	if err == nil || !strings.Contains(err.Error(), "不支持") {
		t.Fatalf("unknown provider err = %v", err)
	}
	_, err = Stream(context.Background(), Config{Provider: OpenAI, APIKey: "k", Model: "m"}, Request{Text: "hi"}, nil)
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("openai missing baseURL err = %v, want ErrNotConfigured", err)
	}
}

func TestStreamOpenAISuccessAndCumulativeDelta(t *testing.T) {
	var gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		gotAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"你好"}}]}`)
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"你好，世界"}}]}`)
		fmt.Fprintln(w, `data: [DONE]`)
	}))
	defer srv.Close()

	prev := HTTPClient
	HTTPClient = srv.Client()
	defer func() { HTTPClient = prev }()

	var deltas []string
	full, err := Stream(context.Background(), Config{
		Provider: OpenAI,
		BaseURL:  srv.URL + "/v1/",
		Model:    "demo-model",
		APIKey:   "sk-test",
	}, Request{
		System:   "be concise",
		Text:     "hello",
		ImagePNG: []byte{0x89, 0x50, 0x4e, 0x47},
		Extra:    map[string]any{"translation_options": map[string]string{"target_lang": "zh"}},
	}, func(d string) {
		deltas = append(deltas, d)
	})
	if err != nil {
		t.Fatalf("Stream failed: %v", err)
	}
	if full != "你好，世界" {
		t.Fatalf("full = %q, want %q", full, "你好，世界")
	}
	if strings.Join(deltas, "|") != "你好|，世界" {
		t.Fatalf("deltas = %v, want incremental dedup", deltas)
	}
	if gotAuth != "Bearer sk-test" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if gotBody["model"] != "demo-model" {
		t.Fatalf("model = %v", gotBody["model"])
	}
}

func TestStreamOpenAIErrorAndStreamError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer bad" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid api key"}}`))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"part"}}]}`)
		fmt.Fprintln(w, `data: {"error":{"message":"rate limit hit"}}`)
	}))
	defer srv.Close()

	prev := HTTPClient
	HTTPClient = srv.Client()
	defer func() { HTTPClient = prev }()

	_, err := Stream(context.Background(), Config{
		Provider: OpenAI, BaseURL: srv.URL, Model: "m", APIKey: "bad",
	}, Request{Text: "hi"}, nil)
	if err == nil || !strings.Contains(err.Error(), "invalid api key") {
		t.Fatalf("401 err = %v", err)
	}

	partial, err := Stream(context.Background(), Config{
		Provider: OpenAI, BaseURL: srv.URL, Model: "m", APIKey: "good",
	}, Request{Text: "hi"}, nil)
	if partial != "part" || err == nil || !strings.Contains(err.Error(), "rate limit hit") {
		t.Fatalf("stream error: partial=%q err=%v", partial, err)
	}
}

func TestModelCapabilityHelpers(t *testing.T) {
	if !supportsEffort("claude-sonnet-4-6") || supportsEffort("claude-3-haiku") {
		t.Fatal("supportsEffort mismatch")
	}
	if !supportsFallbacks("claude-opus-5") || supportsFallbacks("claude-sonnet-4-6") {
		t.Fatal("supportsFallbacks mismatch")
	}
}
