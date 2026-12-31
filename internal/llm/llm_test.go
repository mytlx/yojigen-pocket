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
		gotBody = nil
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

func TestStreamClaudeSuccessAndHeaders(t *testing.T) {
	var gotPath, gotKey, gotVer, gotBeta string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotKey = r.Header.Get("Authorization")
		gotVer = r.Header.Get("anthropic-version")
		gotBeta = r.Header.Get("anthropic-beta")
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `event: content_block_delta`)
		fmt.Fprintln(w, `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"你好"}}`)
		fmt.Fprintln(w, `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"Claude"}}`)
		fmt.Fprintln(w, `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}`)
		fmt.Fprintln(w, `data: {"type":"message_stop"}`)
	}))
	defer srv.Close()

	prev := HTTPClient
	HTTPClient = srv.Client()
	defer func() { HTTPClient = prev }()

	var deltas []string
	full, err := Stream(context.Background(), Config{
		Provider: Claude,
		BaseURL:  srv.URL + "/v1",
		Model:    "claude-opus-5",
		APIKey:   "sk-ant-ok",
	}, Request{
		System:   "be brief",
		Text:     "hi",
		ImagePNG: []byte{0x89, 0x50, 0x4e, 0x47},
		Careful:  true,
	}, func(d string) {
		deltas = append(deltas, d)
	})
	if err != nil {
		t.Fatalf("Claude stream failed: %v", err)
	}
	if full != "你好Claude" || strings.Join(deltas, "|") != "你好|Claude" {
		t.Fatalf("unexpected claude output: full=%q deltas=%v", full, deltas)
	}
	if gotPath != "/v1/messages" {
		t.Fatalf("path = %q, want /v1/messages", gotPath)
	}
	if gotKey != "Bearer sk-ant-ok" || gotVer != "2023-06-01" || gotBeta != "server-side-fallback-2026-07-01" {
		t.Fatalf("unexpected headers: key=%q ver=%q beta=%q", gotKey, gotVer, gotBeta)
	}
	if gotBody["max_tokens"] != float64(32000) || gotBody["fallbacks"] != "default" {
		t.Fatalf("unexpected params: %#v", gotBody)
	}
	outCfg, _ := gotBody["output_config"].(map[string]any)
	if outCfg == nil || outCfg["effort"] != "medium" {
		t.Fatalf("expected output_config.effort=medium, got %#v", gotBody["output_config"])
	}
	sysBlocks, _ := gotBody["system"].([]any)
	if len(sysBlocks) != 1 {
		t.Fatalf("expected 1 system block, got %#v", gotBody["system"])
	}
	msgs, _ := gotBody["messages"].([]any)
	msg0, _ := msgs[0].(map[string]any)
	content, _ := msg0["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("expected image+text blocks, got %#v", content)
	}

	// 普通模型不带 beta/fallbacks，常规模式 effort=low，BaseURL 不含 /v1 时自动补齐。
	_, err = Stream(context.Background(), Config{
		Provider: Claude,
		BaseURL:  srv.URL,
		Model:    "claude-sonnet-4-6",
		APIKey:   "sk-ant-ok",
	}, Request{Text: "ping"}, nil)
	if err != nil {
		t.Fatalf("Claude stream (sonnet-4-6) failed: %v", err)
	}
	if gotPath != "/v1/messages" || gotBeta != "" {
		t.Fatalf("unexpected path/beta for sonnet-4-6: path=%q beta=%q", gotPath, gotBeta)
	}
	outCfg, _ = gotBody["output_config"].(map[string]any)
	if outCfg == nil || outCfg["effort"] != "low" || gotBody["max_tokens"] != float64(16000) {
		t.Fatalf("unexpected default params: %#v", gotBody)
	}
	if _, has := gotBody["fallbacks"]; has {
		t.Fatalf("unexpected fallbacks field: %#v", gotBody)
	}
}

func TestStreamClaudeRefusalAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") {
		case "401":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"invalid x-api-key"}}`))
		case "404":
			w.WriteHeader(http.StatusNotFound)
		case "429":
			w.WriteHeader(http.StatusTooManyRequests)
		case "400":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"message":"bad model param"}}`))
		case "500":
			w.WriteHeader(http.StatusInternalServerError)
		case "stream-err":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintln(w, `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"half"}}`)
			fmt.Fprintln(w, `data: {"type":"error","error":{"message":"overloaded"}}`)
		case "refusal":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintln(w, `data: {"type":"content_block_delta","delta":{"type":"text_delta","text":"sorry"}}`)
			fmt.Fprintln(w, `data: {"type":"message_delta","delta":{"stop_reason":"refusal"}}`)
			fmt.Fprintln(w, `data: {"type":"message_stop"}`)
		}
	}))
	defer srv.Close()

	prev := HTTPClient
	HTTPClient = srv.Client()
	defer func() { HTTPClient = prev }()

	cases := []struct {
		key  string
		want string
	}{
		{"401", "密钥无效"},
		{"404", "找不到这个模型"},
		{"429", "请求太频繁"},
		{"400", "bad model param"},
		{"500", "暂时不可用"},
		{"stream-err", "overloaded"},
		{"refusal", "模型拒绝了这个请求"},
	}
	for _, c := range cases {
		_, err := Stream(context.Background(), Config{
			Provider: Claude, BaseURL: srv.URL, Model: "claude-sonnet-4-6", APIKey: c.key,
		}, Request{Text: "hi"}, nil)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("key=%s err=%v, want substring %q", c.key, err, c.want)
		}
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

func TestNeedsAPIKey(t *testing.T) {
	cases := []struct {
		cfg  Config
		want bool
	}{
		{Config{Provider: Claude, BaseURL: "http://127.0.0.1:8080"}, true},
		{Config{Provider: OpenAI, BaseURL: "https://api.openai.com/v1"}, true},
		{Config{Provider: OpenAI, BaseURL: "https://api.deepseek.com/v1"}, true},
		{Config{Provider: OpenAI, BaseURL: "https://a/v1"}, true},
		{Config{Provider: OpenAI, BaseURL: "http://localhost:11434/v1"}, false},
		{Config{Provider: OpenAI, BaseURL: "http://127.0.0.1:11434/v1"}, false},
		{Config{Provider: OpenAI, BaseURL: "http://192.168.1.50:11434/v1"}, false},
		{Config{Provider: OpenAI, BaseURL: "http://10.0.0.8:11434/v1"}, false},
		{Config{Provider: OpenAI, BaseURL: "http://fedora.local:11434/v1"}, false},
		{Config{Provider: OpenAI, BaseURL: "http://ollama:11434/v1"}, false},
	}
	for _, c := range cases {
		if got := NeedsAPIKey(c.cfg); got != c.want {
			t.Errorf("NeedsAPIKey(%+v) = %v, want %v", c.cfg, got, c.want)
		}
	}
}

func TestStreamOpenAINoThinkAndEmptyThinkFilter(t *testing.T) {
	var gotBody map[string]any
	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		chunks := []string{
			`data: {"choices":[{"delta":{"content":"<think>"}}]}`,
			`data: {"choices":[{"delta":{"content":"\n\n</think>\n\n"}}]}`,
			`data: {"choices":[{"delta":{"content":"你好"}}]}`,
			`data: {"choices":[{"delta":{"content":"世界"}}]}`,
			`data: [DONE]`,
		}
		for _, ch := range chunks {
			fmt.Fprintln(w, ch)
		}
	}))
	defer srv.Close()

	var streamed strings.Builder
	full, err := Stream(context.Background(), Config{
		Provider: OpenAI,
		BaseURL:  srv.URL + "/v1",
		Model:    "qwen3:1.7b",
		NoThink:  true,
	}, Request{System: "你是助手", Text: "解释 hello"}, func(s string) {
		streamed.WriteString(s)
	})
	if err != nil {
		t.Fatalf("本地免密钥请求应成功：%v", err)
	}
	if gotAuth != "" {
		t.Errorf("空密钥不应发送 Authorization 头，得到 %q", gotAuth)
	}
	if gotBody["reasoning_effort"] != "none" {
		t.Errorf("NoThink 应发送 reasoning_effort=none，得到 %v", gotBody["reasoning_effort"])
	}
	msgs, _ := gotBody["messages"].([]any)
	if len(msgs) == 0 {
		t.Fatalf("缺少 messages：%v", gotBody)
	}
	sysMsg, _ := msgs[0].(map[string]any)
	if sys, _ := sysMsg["content"].(string); !strings.Contains(sys, "/no_think") {
		t.Errorf("qwen3 NoThink 应在 system 附加 /no_think，得到 %q", sys)
	}
	if full != "你好世界" || streamed.String() != "你好世界" {
		t.Errorf("空 <think> 块应被过滤：full=%q streamed=%q", full, streamed.String())
	}
}

func TestStreamGeminiSuccessNoThinkAndError(t *testing.T) {
	var gotKey string
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-goog-api-key")
		gotPath = r.URL.Path + "?" + r.URL.RawQuery
		if gotKey == "bad" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"API key not valid"}}`))
			return
		}
		gotBody = nil
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintln(w, `data: {"candidates":[{"content":{"parts":[{"text":"thinking...","thought":true}]}}]}`)
		fmt.Fprintln(w, `data: {"candidates":[{"content":{"parts":[{"text":"你好"}]}}]}`)
		fmt.Fprintln(w, `data: {"candidates":[{"content":{"parts":[{"text":"Gemini"}]}}]}`)
	}))
	defer srv.Close()

	prev := HTTPClient
	HTTPClient = srv.Client()
	defer func() { HTTPClient = prev }()

	var deltas []string
	full, err := Stream(context.Background(), Config{
		Provider: Gemini,
		BaseURL:  srv.URL,
		Model:    "gemini-2.5-flash",
		APIKey:   "gem-ok",
		NoThink:  true,
	}, Request{
		System:   "be brief",
		Text:     "hi",
		ImagePNG: []byte{0x89, 0x50, 0x4e, 0x47},
	}, func(s string) {
		deltas = append(deltas, s)
	})
	if err != nil {
		t.Fatalf("Gemini stream failed: %v", err)
	}
	if full != "你好Gemini" || strings.Join(deltas, "|") != "你好|Gemini" {
		t.Fatalf("unexpected gemini output: full=%q deltas=%v", full, deltas)
	}
	if gotPath != "/v1beta/models/gemini-2.5-flash:streamGenerateContent?alt=sse" {
		t.Fatalf("unexpected path: %s", gotPath)
	}
	genCfg, _ := gotBody["generationConfig"].(map[string]any)
	thinkCfg, _ := genCfg["thinkingConfig"].(map[string]any)
	if thinkCfg == nil || thinkCfg["thinkingBudget"] != float64(0) {
		t.Fatalf("expected thinkingBudget=0, got %#v", gotBody["generationConfig"])
	}

	_, err = Stream(context.Background(), Config{
		Provider: Gemini, BaseURL: srv.URL, Model: "gemini-2.5-flash", APIKey: "bad",
	}, Request{Text: "hi"}, nil)
	if err == nil || !strings.Contains(err.Error(), "密钥无效") {
		t.Fatalf("expected friendly 401 error, got %v", err)
	}
}

func TestFetchModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			if r.Header.Get("x-api-key") != "" {
				if r.Header.Get("anthropic-version") != "2023-06-01" {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				_, _ = w.Write([]byte(`{"data":[{"id":"claude-opus-5-5"},{"id":"claude-haiku-5-5"}]}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":[{"id":"qwen3:1.7b"},{"id":"bge-m3"},{"id":"qwen3:1.7b"}]}`))
		case "/v1beta/models":
			if r.Header.Get("x-goog-api-key") != "gem-k" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"models":[{"name":"models/gemini-2.5-flash","supportedGenerationMethods":["generateContent"]},{"name":"models/text-embedding-004","supportedGenerationMethods":["embedContent"]}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	prev := HTTPClient
	HTTPClient = srv.Client()
	defer func() { HTTPClient = prev }()

	oa, err := FetchModels(context.Background(), Config{Provider: OpenAI, BaseURL: srv.URL + "/v1"})
	if err != nil || strings.Join(oa, ",") != "bge-m3,qwen3:1.7b" {
		t.Fatalf("OpenAI FetchModels got %v err=%v", oa, err)
	}
	cl, err := FetchModels(context.Background(), Config{Provider: Claude, BaseURL: srv.URL, APIKey: "sk-ant"})
	if err != nil || strings.Join(cl, ",") != "claude-haiku-5-5,claude-opus-5-5" {
		t.Fatalf("Claude FetchModels got %v err=%v", cl, err)
	}
	gm, err := FetchModels(context.Background(), Config{Provider: Gemini, BaseURL: srv.URL, APIKey: "gem-k"})
	if err != nil || strings.Join(gm, ",") != "gemini-2.5-flash" {
		t.Fatalf("Gemini FetchModels got %v err=%v", gm, err)
	}
}
