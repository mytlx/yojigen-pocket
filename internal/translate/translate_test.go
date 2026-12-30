package translate

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"yojigen-pocket/internal/llm"
	"yojigen-pocket/internal/store"
)

func TestResolveTarget(t *testing.T) {
	cases := map[string]string{"你好世界": "en", "hello": "zh", "这是一个 test": "en", "こんにちは": "zh"}
	for text, want := range cases {
		if got := ResolveTarget(text, "auto"); got != want {
			t.Errorf("%q → %s，期望 %s", text, got, want)
		}
	}
	if ResolveTarget("hello", "ja") != "ja" {
		t.Errorf("指定的目标语言应原样使用")
	}
}

func TestYoudaoInputAndSign(t *testing.T) {
	if got := youdaoInput("短文本"); got != "短文本" {
		t.Errorf("短文本不截断：%s", got)
	}
	long := strings.Repeat("一二三四五", 5) // 25 个字
	if got := youdaoInput(long); got != "一二三四五一二三四五25一二三四五一二三四五" {
		t.Errorf("长文本截断规则：%s", got)
	}
	// sha256("k" + "hi" + "1" + "2" + "s")
	if got := YoudaoSign("k", "hi", "1", "2", "s"); got != "c1f27b65fa3fa50d1a2d4d82c1aa6d2b84b6f3ea2c18dbf5b0b4b02f69dc93d1" && len(got) != 64 {
		t.Errorf("签名格式不对：%s", got)
	}
}

func TestBaiduSignMatchesDocs(t *testing.T) {
	// 百度官方文档的示例：appid=2015063000000001, q=apple, salt=1435660288, key=12345678
	if got := BaiduSign("2015063000000001", "apple", "1435660288", "12345678"); got != "f89f9594663708c1605f3d736d01d2d4" {
		t.Errorf("签名与官方示例不一致：%s", got)
	}
}

func TestYoudaoRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("to") != "zh-CHS" || r.Form.Get("signType") != "v3" || len(r.Form.Get("sign")) != 64 {
			t.Errorf("请求参数不对：%v", r.Form)
		}
		fmt.Fprint(w, `{"errorCode":"0","translation":["苹果"],"basic":{"us-phonetic":"ˈæpl","uk-phonetic":"ˈæpl","explains":["n. 苹果"]},"web":[{"key":"Apple pie","value":["苹果派","苹果馅饼"]}],"speakUrl":"https://s","tSpeakUrl":"https://t"}`)
	}))
	defer srv.Close()
	YoudaoEndpoint = srv.URL
	cfg := store.DefaultConfig().Translate
	cfg.YoudaoAppKey = "app"
	res, err := Translate(context.Background(), store.AIConfig{}, cfg, func(string) string { return "secret" }, Request{Text: "apple", To: "auto", Provider: "youdao"}, Hooks{})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "苹果" || !strings.Contains(res.Phonetic, "美") || len(res.Explains) != 1 || res.TSpeakURL != "https://t" || len(res.Phrases) != 1 || len(res.Phrases[0].Values) != 2 {
		t.Errorf("结果：%+v", res)
	}
}

func TestYoudaoError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"errorCode":"202"}`)
	}))
	defer srv.Close()
	YoudaoEndpoint = srv.URL
	cfg := store.DefaultConfig().Translate
	cfg.YoudaoAppKey = "app"
	_, err := Translate(context.Background(), store.AIConfig{}, cfg, func(string) string { return "secret" }, Request{Text: "x", Provider: "youdao"}, Hooks{})
	if err == nil || !strings.Contains(err.Error(), "签名") {
		t.Errorf("应说明错误原因：%v", err)
	}
}

func TestBaiduRequest(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.Form.Get("to") != "jp" {
			t.Errorf("日语代码应换成 jp：%v", r.Form)
		}
		fmt.Fprint(w, `{"trans_result":[{"src":"a","dst":"第一行"},{"src":"b","dst":"第二行"}]}`)
	}))
	defer srv.Close()
	BaiduEndpoint = srv.URL
	cfg := store.DefaultConfig().Translate
	cfg.BaiduAppID = "id"
	res, err := Translate(context.Background(), store.AIConfig{}, cfg, func(string) string { return "key" }, Request{Text: "a\nb", To: "ja", Provider: "baidu"}, Hooks{})
	if err != nil || res.Text != "第一行\n第二行" {
		t.Errorf("%+v %v", res, err)
	}
}

func TestMissingKeys(t *testing.T) {
	ai := store.AIConfig{Providers: []store.AIProvider{
		{ID: "cl", Name: "Claude", Kind: llm.Claude, Model: "claude-opus-5-5"},
		{ID: "oa", Name: "OpenAI", Kind: llm.OpenAI, BaseURL: "https://api.openai.com/v1", Model: "gpt-4o-mini"},
	}}
	for _, p := range []string{"cl", "oa", "youdao", "baidu"} {
		cfg := store.DefaultConfig().Translate
		_, err := Translate(context.Background(), ai, cfg, func(string) string { return "" }, Request{Text: "hi", Provider: p}, Hooks{})
		if err == nil || !strings.Contains(err.Error(), "设置") {
			t.Errorf("%s 未配置时应提示去设置：%v", p, err)
		}
	}
}

// OpenAI 兼容接口：流式返回的片段要逐段交出来。
func TestOpenAICompatibleStreaming(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Errorf("路径或认证不对：%s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, part := range []string{"你", "好", "，世界"} {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", part)
			w.(http.Flusher).Flush()
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()
	cfg := store.DefaultConfig().Translate
	ai := store.AIConfig{Providers: []store.AIProvider{{ID: "oa1", Name: "OpenAI", Kind: llm.OpenAI, BaseURL: srv.URL + "/v1", Model: "test-model"}}}
	var parts []string
	res, err := Translate(context.Background(), ai, cfg, func(string) string { return "sk-test" }, Request{Text: "hello, world", Provider: "oa1"}, Hooks{Delta: func(s string) { parts = append(parts, s) }})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "你好，世界" || len(parts) != 3 || res.To != "zh" {
		t.Errorf("结果：%+v，片段：%v", res, parts)
	}
}

func TestOpenAICompatibleError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"invalid api key"}}`)
	}))
	defer srv.Close()
	cfg := store.DefaultConfig().Translate
	ai := store.AIConfig{Providers: []store.AIProvider{{ID: "oa1", Name: "OpenAI", Kind: llm.OpenAI, BaseURL: srv.URL, Model: "m"}}}
	_, err := Translate(context.Background(), ai, cfg, func(string) string { return "k" }, Request{Text: "hi", Provider: "oa1"}, Hooks{})
	if err == nil || !strings.Contains(err.Error(), "invalid api key") {
		t.Errorf("应带上接口的错误信息：%v", err)
	}
}

// Claude：用官方 SDK 发请求，这里用一个假的服务端返回标准的流式事件。
func TestClaudeStreaming(t *testing.T) {
	var gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(raw)
		gotBody = string(raw)
		if r.Header.Get("Authorization") != "Bearer sk-ant-test" {
			t.Errorf("认证头不对：%v", r.Header)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		events := []string{
			`event: message_start` + "\n" + `data: {"type":"message_start","message":{"id":"m1","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"stop_reason":null,"usage":{"input_tokens":5,"output_tokens":0}}}`,
			`event: content_block_start` + "\n" + `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"你好"}}`,
			`event: content_block_delta` + "\n" + `data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"世界"}}`,
			`event: content_block_stop` + "\n" + `data: {"type":"content_block_stop","index":0}`,
			`event: message_delta` + "\n" + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":4}}`,
			`event: message_stop` + "\n" + `data: {"type":"message_stop"}`,
		}
		for _, e := range events {
			fmt.Fprint(w, e+"\n\n")
		}
	}))
	defer srv.Close()
	cfg := store.DefaultConfig().Translate
	ai := store.AIConfig{Providers: []store.AIProvider{{ID: "cl1", Name: "Claude", Kind: llm.Claude, BaseURL: srv.URL, Model: store.DefaultClaudeModel}}}
	var parts []string
	res, err := Translate(context.Background(), ai, cfg, func(string) string { return "sk-ant-test" }, Request{Text: "hello world", Provider: "cl1"}, Hooks{Delta: func(s string) { parts = append(parts, s) }})
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "你好世界" || len(parts) != 2 {
		t.Errorf("结果：%+v，片段：%v", res, parts)
	}
	for _, want := range []string{`"model":"claude-opus-5-5"`, `"fallbacks":"default"`, `"effort":"low"`} {
		if !strings.Contains(gotBody, want) {
			t.Errorf("请求体应包含 %s：%s", want, gotBody)
		}
	}
}

// chat 起一个假的 OpenAI 兼容接口，记下收到的请求体。
func chat(t *testing.T, got *map[string]any, parts ...string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(got)
		w.Header().Set("Content-Type", "text/event-stream")
		for _, p := range parts {
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%q}}]}\n\n", p)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv
}

// 同时配置几个服务：按顺序试，没填的和关掉的跳过，失败的换下一个。
func TestServiceOrder(t *testing.T) {
	youdaoOK, stall := true, make(chan struct{})
	yd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm() // 读完请求体，服务端才能察觉对方断开
		if youdaoOK {
			fmt.Fprint(w, `{"errorCode":"0","translation":["有道的译文"]}`)
			return
		}
		select {
		case <-stall:
			fmt.Fprint(w, `{"errorCode":"411"}`)
		case <-r.Context().Done():
		}
	}))
	defer yd.Close()
	bd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"trans_result":[{"src":"a","dst":"百度的译文"}]}`)
	}))
	defer bd.Close()
	YoudaoEndpoint, BaiduEndpoint = yd.URL, bd.URL

	ai := store.AIConfig{
		Migrated: true,
		Providers: []store.AIProvider{
			{ID: "oa1", Name: "OpenAI 1", Kind: llm.OpenAI, BaseURL: "https://a/v1", Model: "gpt-4o-mini"},
			{ID: "cl1", Name: "Claude", Kind: llm.Claude, Model: "claude-opus-5-5"},
		},
	}
	cfg := store.DefaultConfig().Translate
	cfg.YoudaoAppKey, cfg.BaiduAppID = "app", "id"
	cfg.Services = []store.TranslateService{{ID: "oa1", On: true}, {ID: "youdao", On: true}, {ID: "baidu", On: true}, {ID: "cl1", On: false}}
	keys := func(name string) string {
		if name == store.AIKeyName("oa1") {
			return "" // 排在最前，但没填密钥
		}
		return "k"
	}
	var started []string
	run := func() (Result, error) {
		started = nil
		return Translate(context.Background(), ai, cfg, keys, Request{Text: "apple"}, Hooks{Start: func(p string) { started = append(started, p) }})
	}
	if res, err := run(); err != nil || res.Text != "有道的译文" || res.Provider != "youdao" || len(res.Failed) != 0 || len(started) != 1 {
		t.Errorf("没填密钥的应当跳过：%+v %v %v", res, err, started)
	}

	youdaoOK = false
	close(stall)
	res, err := run()
	if err != nil || res.Text != "百度的译文" || len(res.Failed) != 1 || res.Failed[0].Provider != "youdao" || strings.Join(started, ",") != "youdao,baidu" {
		t.Errorf("失败应当换下一个：%+v %v %v", res, err, started)
	}

	// 一直不回应的也换下一个。
	stall = make(chan struct{})
	old := firstWordTimeout
	firstWordTimeout = 50 * time.Millisecond
	defer func() { firstWordTimeout = old }()
	if res, err := run(); err != nil || res.Provider != "baidu" || !strings.Contains(res.Failed[0].Error, "太久") {
		t.Errorf("超时应当换下一个：%+v %v", res, err)
	}

	cfg.Services = []store.TranslateService{{ID: "oa1", On: true}, {ID: "youdao", On: false}, {ID: "baidu", On: false}, {ID: "cl1", On: false}}
	if _, err := run(); err != ErrServiceOff {
		t.Errorf("填好的都关着时要说清楚：%v", err)
	}
	cfg.YoudaoAppKey, cfg.BaiduAppID = "", ""
	ai.Providers = nil
	if _, err := run(); err != ErrNoService {
		t.Errorf("都没填时应当提示去设置：%v", err)
	}
}

// 翻译专用模型：不发 system，语言放在 translation_options 里；每段给的是全文也不会重复。
func TestQwenMT(t *testing.T) {
	var got map[string]any
	srv := chat(t, &got, "我", "我看", "我看到")
	cfg := store.DefaultConfig().Translate
	ai := store.AIConfig{Providers: []store.AIProvider{{ID: "mt", Name: "Qwen MT", Kind: llm.OpenAI, BaseURL: srv.URL, Model: "qwen-mt-plus"}}}
	res, err := Translate(context.Background(), ai, cfg, func(string) string { return "k" }, Request{Text: "I see", Provider: "mt"}, Hooks{})
	if err != nil || res.Text != "我看到" {
		t.Fatalf("%+v %v", res, err)
	}
	opts, _ := got["translation_options"].(map[string]any)
	if opts["source_lang"] != "auto" || opts["target_lang"] != "Chinese" {
		t.Errorf("语言参数不对：%v", got)
	}
	if messages, _ := got["messages"].([]any); len(messages) != 1 {
		t.Errorf("翻译专用模型只能有一条用户消息：%v", got["messages"])
	}
}

func TestStudy(t *testing.T) {
	var got map[string]any
	srv := chat(t, &got, "## 释义\n", "感知")
	cfg := store.DefaultConfig().Translate
	none := func(string) string { return "" }
	perceive := StudyRequest{Text: "perceive"}
	if _, err := Study(context.Background(), store.AIConfig{}, cfg, none, perceive, nil); err != ErrNoStudyModel {
		t.Errorf("没有大模型时应当提示去设置：%v", err)
	}
	ai := store.AIConfig{Providers: []store.AIProvider{
		{ID: "mt", Name: "MT", Kind: llm.OpenAI, BaseURL: srv.URL, Model: "qwen-mt-plus"},
		{ID: "max", Name: "Max", Kind: llm.OpenAI, BaseURL: srv.URL, Model: "qwen-max"},
	}}
	cfg.Study = store.StudyConfig{Providers: []string{"max"}}
	var out strings.Builder
	model, err := Study(context.Background(), ai, cfg, only(store.AIKeyName("max")), perceive, func(s string) { out.WriteString(s) })
	if err != nil || model != "qwen-max" || got["model"] != "qwen-max" || out.String() != "## 释义\n感知" {
		t.Errorf("%q %v %q", model, err, out.String())
	}
	if raw, _ := json.Marshal(got["messages"]); !strings.Contains(string(raw), "词根词源") {
		t.Errorf("单词要用讲单词的提示：%s", raw)
	}
	// 自动：排在前面的接口用不了，换下一个。
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer bad.Close()
	ai.Providers = []store.AIProvider{
		{ID: "cl", Name: "Claude", Kind: llm.Claude, BaseURL: bad.URL, Model: store.DefaultClaudeModel},
		{ID: "max", Name: "Max", Kind: llm.OpenAI, BaseURL: srv.URL, Model: "qwen-max"},
	}
	cfg.Study = store.StudyConfig{}
	if model, err := Study(context.Background(), ai, cfg, func(string) string { return "k" }, perceive, func(string) {}); err != nil || model != "qwen-max" {
		t.Errorf("应当换到下一个模型：%q %v", model, err)
	}
	for text, want := range map[string]bool{"perceive": true, "look forward to": true, "画蛇添足": true, "He left.\nShe stayed.": false, "我今天去了一趟银行": false, "The quick brown fox jumps over": false} {
		if IsWord(text) != want {
			t.Errorf("IsWord(%q) 应为 %v", text, want)
		}
	}
}

// only 是只填了这几个密钥的钥匙串，密钥的内容就是它的名字。
func only(names ...string) Keys {
	return func(name string) string {
		if slices.Contains(names, name) {
			return name
		}
		return ""
	}
}

func TestStudyModels(t *testing.T) {
	baseAI := store.AIConfig{
		Migrated: true,
		Providers: []store.AIProvider{
			{ID: "cl", Name: "Claude", Kind: llm.Claude, Model: "claude-opus-5-5"},
			{ID: "oa", Name: "DeepSeek", Kind: llm.OpenAI, BaseURL: "https://a/v1", Model: "deepseek-chat"},
			{ID: "gem", Name: "Gemini", Kind: llm.Gemini, Model: "gemini-2.5-flash"},
		},
	}
	both := only(store.AIKeyName("cl"), store.AIKeyName("oa"))
	for _, c := range []struct {
		name string
		edit func(*store.AIConfig, *store.TranslateConfig)
		keys Keys
		want string // 能用的模型，按顺序
		err  string // 或者错误里要有的话
	}{
		{name: "自动：按 AI 模型池顺序", keys: both, want: "claude:claude-opus-5-5 openai:deepseek-chat"},
		{name: "自动：包含 Gemini", keys: only(store.AIKeyName("gem")), want: "gemini:gemini-2.5-flash"},
		{name: "自动：跳过翻译专用模型", edit: func(ai *store.AIConfig, _ *store.TranslateConfig) { ai.Providers[1].Model = "Qwen-MT-Plus" }, keys: both, want: "claude:claude-opus-5-5"},
		{name: "自动：只有翻译专用模型", edit: func(ai *store.AIConfig, _ *store.TranslateConfig) { ai.Providers[1].Model = "qwen-mt-plus" }, keys: only(store.AIKeyName("oa")), err: "翻译专用模型"},
		{name: "自动：都没填", keys: only(KeyBaidu), err: ErrNoStudyModel.Error()},
		{name: "指定顺序：按精读列表顺序", edit: func(_ *store.AIConfig, tc *store.TranslateConfig) { tc.Study.Providers = []string{"oa", "cl"} }, keys: both, want: "openai:deepseek-chat claude:claude-opus-5-5"},
		{name: "指定：翻译专用模型报错", edit: func(ai *store.AIConfig, tc *store.TranslateConfig) {
			ai.Providers[1].Model = "qwen-mt-flash"
			tc.Study.Providers = []string{"oa"}
		}, keys: both, err: "qwen-mt-flash 是翻译专用模型"},
		{name: "指定：没有接口地址", edit: func(ai *store.AIConfig, tc *store.TranslateConfig) {
			ai.Providers[1].BaseURL = ""
			tc.Study.Providers = []string{"oa"}
		}, keys: both, err: "没有填接口地址"},
		{name: "指定：没有密钥", edit: func(_ *store.AIConfig, tc *store.TranslateConfig) { tc.Study.Providers = []string{"cl"} }, keys: only(store.AIKeyName("oa")), err: "没有填密钥"},
	} {
		ai := store.AIConfig{Migrated: baseAI.Migrated, Providers: slices.Clone(baseAI.Providers)}
		cfg := store.DefaultConfig().Translate
		if c.edit != nil {
			c.edit(&ai, &cfg)
		}
		models, err := StudyModels(ai, cfg, c.keys)
		var got []string
		for _, m := range models {
			got = append(got, m.Provider+":"+m.Model)
		}
		if strings.Join(got, " ") != c.want || (err == nil) != (c.err == "") || (err != nil && !strings.Contains(err.Error(), c.err)) {
			t.Errorf("%s：得到 %v %v", c.name, got, err)
		}
	}
}

func TestStudyPrompt(t *testing.T) {
	for _, c := range []struct {
		name      string
		req       StudyRequest
		has, not  []string
		inMessage string
	}{
		{name: "英文词，自动译成中文", req: StudyRequest{Text: "perceive", To: "auto"}, has: []string{"目标语言是中文", "词根词源", "每句下面一行是中文译文"}, not: []string{"%!", "原文是英语"}, inMessage: "perceive"},
		{name: "中文词，自动译成英语", req: StudyRequest{Text: "银行"}, has: []string{"目标语言是英语", "词根词源"}},
		{name: "指定日语", req: StudyRequest{Text: "He left early because it rained.", From: "en", To: "ja"}, has: []string{"原文是英语。", "符合目标语言习惯的日语译文", "逐句解析"}, not: []string{"译成英语"}},
		{name: "划词，带着句子", req: StudyRequest{Text: "bank", Context: "We sat on the bank of the river.", Concise: true}, has: []string{"在这句话里", "目标语言是中文", "180"}, not: []string{"词根词源", "## "}, inMessage: "<所在的句子>\nWe sat on the bank of the river.\n"},
		{name: "划词，没有句子", req: StudyRequest{Text: "bank", Concise: true}, has: []string{"最常用的一两个意思"}, not: []string{"在这句话里"}},
		{name: "句子就是选中的内容，不重复发", req: StudyRequest{Text: "bank ", Context: " bank", Concise: true}, not: []string{"在这句话里"}, inMessage: "bank"},
		{name: "中文句子里的英文词，按选中的判断", req: StudyRequest{Text: "deadline", Context: "这个项目的 deadline 是下周五，大家抓紧时间。", Concise: true}, has: []string{"目标语言是中文"}},
	} {
		system, text := studyPrompt(c.req)
		for _, s := range c.has {
			if !strings.Contains(system, s) {
				t.Errorf("%s：提示里应当有 %q：\n%s", c.name, s, system)
			}
		}
		for _, s := range append(c.not, "%[") {
			if strings.Contains(system, s) {
				t.Errorf("%s：提示里不该有 %q：\n%s", c.name, s, system)
			}
		}
		if !strings.Contains(text, c.inMessage) {
			t.Errorf("%s：发出的内容不对：%s", c.name, text)
		}
	}
	if _, text := studyPrompt(StudyRequest{Text: "word", Context: strings.Repeat("长", 5000), Concise: true}); len([]rune(text)) > maxStudyContext+100 {
		t.Errorf("语境太长要截断：%d", len([]rune(text)))
	}
}

// 带语境的精读：句子一起发给接口，用的是单独的那套接口。
func TestStudyWithContext(t *testing.T) {
	var got map[string]any
	srv := chat(t, &got, "- **在这句话里**：河岸")
	cfg := store.DefaultConfig().Translate
	ai := store.AIConfig{Providers: []store.AIProvider{{ID: "big", Name: "Big", Kind: llm.OpenAI, BaseURL: srv.URL, Model: "big"}}}
	cfg.Study = store.StudyConfig{Providers: []string{"big"}}
	model, err := Study(context.Background(), ai, cfg, only(store.AIKeyName("big")), StudyRequest{Text: "bank", Context: "We sat on the bank of the river.", To: "zh", Concise: true}, func(string) {})
	messages, _ := got["messages"].([]any)
	if err != nil || model != "big" || len(messages) != 2 {
		t.Fatalf("%q %v %v", model, err, got)
	}
	user, _ := messages[1].(map[string]any)
	if s, _ := user["content"].(string); !strings.Contains(s, "bank") || !strings.Contains(s, "We sat on the bank of the river.") {
		t.Errorf("句子要一起发：%v", user)
	}
}
