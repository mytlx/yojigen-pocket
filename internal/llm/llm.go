// Package llm 调用大模型接口：Claude、OpenAI 兼容接口（DeepSeek、通义千问、Kimi、Ollama 等）与 Gemini 均走标准库 HTTP 流式调用。
// 翻译和截图识别共用这里。请求走全局网络代理设置，和网页一致。
package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"yojigen-pocket/internal/netcfg"
)

// Provider 是大模型接口的种类。
const (
	Claude = "claude"
	OpenAI = "openai"
	Gemini = "gemini"
)

// Config 是一次调用用到的接口设置。
type Config struct {
	Provider string
	BaseURL  string
	Model    string
	APIKey   string
	NoThink  bool // OpenAI 兼容接口关闭思考模式（Ollama reasoning_effort: "none" + Qwen3 /no_think）
}

// NeedsAPIKey 报告一套大模型配置是否必须填写 API 密钥。
// 本地与局域网自建服务（Ollama、llama.cpp、vLLM 等）通常不需要密钥。
func NeedsAPIKey(cfg Config) bool {
	if cfg.Provider != OpenAI {
		return true
	}
	return !isLocalBaseURL(cfg.BaseURL)
}

func isLocalBaseURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || strings.HasSuffix(host, ".local") {
		return true
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
	}
	return u.Scheme == "http" && !strings.Contains(host, ".")
}

// Request 是一次调用的内容。
type Request struct {
	System   string
	Text     string
	ImagePNG []byte // 有图片时一起发送（截图识别）
	// Careful 让 Claude 多花些功夫（AI 精读）；默认用低 effort 换更快的响应（翻译、识别）。
	Careful bool
	// Extra 是 OpenAI 兼容接口请求体里的额外字段（翻译专用模型的参数）。
	Extra map[string]any
}

// ErrNotConfigured 表示还没有填写密钥或模型。
var ErrNotConfigured = errors.New("还没有配置大模型接口：请在「设置 → AI 模型」里填写")

// HTTPClient 是所有接口请求共用的客户端，走全局网络代理设置。测试时可替换。
var HTTPClient = &http.Client{Transport: netcfg.Transport()}

// Stream 发出请求，并把生成的文字片段逐段交给 onDelta，返回完整文字。
func Stream(ctx context.Context, cfg Config, req Request, onDelta func(string)) (string, error) {
	if cfg.Model == "" || (NeedsAPIKey(cfg) && cfg.APIKey == "") {
		return "", ErrNotConfigured
	}
	if onDelta == nil {
		onDelta = func(string) {}
	}
	switch cfg.Provider {
	case Claude:
		return streamClaude(ctx, cfg, req, onDelta)
	case OpenAI:
		return streamOpenAI(ctx, cfg, req, onDelta)
	case Gemini:
		return streamGemini(ctx, cfg, req, onDelta)
	}
	return "", fmt.Errorf("不支持的接口：%s", cfg.Provider)
}

// supportsEffort 判断模型是否接受 effort 参数（较早的模型会返回 400）。
func supportsEffort(model string) bool {
	for _, p := range []string{"claude-opus-5", "claude-sonnet-5", "claude-haiku-5", "claude-fable-5", "claude-mythos-5",
		"claude-opus-4-6", "claude-opus-4-7", "claude-opus-4-8", "claude-sonnet-4-6"} {
		if strings.HasPrefix(model, p) {
			return true
		}
	}
	return false
}

// supportsFallbacks 判断模型是否支持服务端的拒答兜底。
func supportsFallbacks(model string) bool {
	switch model {
	case "claude-fable-5-2", "claude-fable-5-1", "claude-opus-5-5", "claude-opus-5", "claude-sonnet-5-5":
		return true
	}
	return false
}

func streamClaude(ctx context.Context, cfg Config, req Request, onDelta func(string)) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = "https://api.anthropic.com"
	}
	endpoint := base + "/v1/messages"
	if strings.HasSuffix(base, "/v1") {
		endpoint = base + "/messages"
	}

	blocks := make([]map[string]any, 0, 2)
	if len(req.ImagePNG) > 0 {
		blocks = append(blocks, map[string]any{
			"type": "image",
			"source": map[string]string{
				"type":       "base64",
				"media_type": "image/png",
				"data":       base64.StdEncoding.EncodeToString(req.ImagePNG),
			},
		})
	}
	blocks = append(blocks, map[string]any{"type": "text", "text": req.Text})

	maxTokens := 16000
	if req.Careful {
		maxTokens = 32000
	}
	payload := map[string]any{
		"model":      cfg.Model,
		"max_tokens": maxTokens,
		"stream":     true,
		"messages":   []map[string]any{{"role": "user", "content": blocks}},
	}
	if req.System != "" {
		payload["system"] = []map[string]string{{"type": "text", "text": req.System}}
	}
	// 翻译和识别是简单任务，用低 effort 换更快的响应；精读要讲词源和语法，用中等。
	if supportsEffort(cfg.Model) {
		effort := "low"
		if req.Careful {
			effort = "medium"
		}
		payload["output_config"] = map[string]string{"effort": effort}
	}
	// 服务端兜底：模型拒答时由服务端换一个推荐的模型重答，避免误拒变成不可用。
	useFallbacks := supportsFallbacks(cfg.Model)
	if useFallbacks {
		payload["fallbacks"] = "default"
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")
	if useFallbacks {
		httpReq.Header.Set("anthropic-beta", "server-side-fallback-2026-07-01")
	}

	resp, err := HTTPClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("调用 Claude 失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", describeClaudeHTTPStatus(resp.StatusCode, raw)
	}

	var out strings.Builder
	var stopReason string
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "" || data == "[DONE]" {
			continue
		}
		var ev struct {
			Type  string `json:"type"`
			Delta struct {
				Type       string `json:"type"`
				Text       string `json:"text"`
				StopReason string `json:"stop_reason"`
			} `json:"delta"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "content_block_delta":
			if ev.Delta.Type == "text_delta" && ev.Delta.Text != "" {
				out.WriteString(ev.Delta.Text)
				onDelta(ev.Delta.Text)
			}
		case "message_delta":
			if ev.Delta.StopReason != "" {
				stopReason = ev.Delta.StopReason
			}
		case "error":
			msg := data
			if ev.Error != nil && ev.Error.Message != "" {
				msg = ev.Error.Message
			}
			return out.String(), fmt.Errorf("调用 Claude 失败：%s", msg)
		case "message_stop":
			goto done
		}
	}
done:
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		return out.String(), fmt.Errorf("调用 Claude 失败：%w", err)
	}
	if err := ctx.Err(); err != nil {
		return out.String(), fmt.Errorf("调用 Claude 失败：%w", err)
	}
	if stopReason == "refusal" {
		return out.String(), errors.New("模型拒绝了这个请求，换个说法或换个模型再试")
	}
	return out.String(), nil
}

func describeClaudeHTTPStatus(statusCode int, raw []byte) error {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	msg := strings.TrimSpace(string(raw))
	if json.Unmarshal(raw, &e) == nil && e.Error.Message != "" {
		msg = e.Error.Message
	}
	switch statusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return errors.New("Claude 密钥无效或没有权限")
	case http.StatusNotFound:
		return errors.New("找不到这个模型，检查模型名称")
	case http.StatusTooManyRequests:
		return errors.New("请求太频繁或额度不足，稍后再试")
	case http.StatusBadRequest:
		return fmt.Errorf("请求被拒绝：%s", msg)
	}
	if statusCode >= 500 {
		return errors.New("Claude 服务暂时不可用，稍后再试")
	}
	return fmt.Errorf("调用 Claude 失败：HTTP %d %s", statusCode, msg)
}

func streamOpenAI(ctx context.Context, cfg Config, req Request, onDelta func(string)) (string, error) {
	base := strings.TrimRight(cfg.BaseURL, "/")
	if base == "" {
		return "", ErrNotConfigured
	}
	var user any = req.Text
	if len(req.ImagePNG) > 0 {
		user = []map[string]any{
			{"type": "image_url", "image_url": map[string]string{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(req.ImagePNG)}},
			{"type": "text", "text": req.Text},
		}
	}
	messages := []map[string]any{}
	systemText := req.System
	if cfg.NoThink && strings.Contains(strings.ToLower(cfg.Model), "qwen3") &&
		!strings.Contains(systemText, "/no_think") && !strings.Contains(req.Text, "/no_think") {
		if systemText == "" {
			systemText = "/no_think"
		} else {
			systemText += "\n/no_think"
		}
	}
	if systemText != "" {
		messages = append(messages, map[string]any{"role": "system", "content": systemText})
	}
	messages = append(messages, map[string]any{"role": "user", "content": user})
	payload := map[string]any{"model": cfg.Model, "stream": true, "messages": messages}
	if cfg.NoThink {
		payload["reasoning_effort"] = "none"
	}
	maps.Copy(payload, req.Extra)
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := HTTPClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("连接失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil && e.Error.Message != "" {
			return "", fmt.Errorf("接口返回 %d：%s", resp.StatusCode, e.Error.Message)
		}
		return "", fmt.Errorf("接口返回 %d：%s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out strings.Builder
	stripEmptyThink := cfg.NoThink
	var pending strings.Builder
	emitText := func(text string) {
		if text == "" {
			return
		}
		if stripEmptyThink {
			pending.WriteString(text)
			s := pending.String()
			trimmed := strings.TrimLeft(s, " \t\r\n")
			if strings.HasPrefix("<think>", trimmed) {
				// 还可能是 <think> 前缀，继续等后续片段。
				return
			}
			if strings.HasPrefix(trimmed, "<think>") {
				end := strings.Index(trimmed, "</think>")
				if end < 0 {
					// 若还没闭合且内容非空白，说明模型实际输出了思考块，停止按空块缓冲直接放行。
					inner := trimmed[len("<think>"):]
					if strings.TrimSpace(inner) == "" {
						return
					}
					stripEmptyThink = false
					text = s
					pending.Reset()
				} else {
					inner := trimmed[len("<think>"):end]
					if strings.TrimSpace(inner) == "" {
						after := strings.TrimLeft(trimmed[end+len("</think>"):], " \t\r\n")
						if after == "" {
							pending.Reset()
							return
						}
						stripEmptyThink = false
						text = after
						pending.Reset()
					} else {
						stripEmptyThink = false
						text = s
						pending.Reset()
					}
				}
			} else {
				stripEmptyThink = false
				text = s
				pending.Reset()
			}
		}
		out.WriteString(text)
		onDelta(text)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(data), &chunk) != nil {
			continue
		}
		if chunk.Error != nil {
			return out.String(), errors.New(chunk.Error.Message)
		}
		for _, c := range chunk.Choices {
			text := c.Delta.Content
			// 有的翻译专用模型每一段给的是到目前为止的全文，不是新增的部分。
			if req.Extra != nil && out.Len() > 0 {
				text = strings.TrimPrefix(text, out.String())
			}
			emitText(text)
		}
	}
	if stripEmptyThink && pending.Len() > 0 {
		s := pending.String()
		if trimmed := strings.TrimSpace(s); trimmed != "" && !strings.HasPrefix(trimmed, "<think>") {
			out.WriteString(s)
			onDelta(s)
		}
	}
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		return out.String(), err
	}
	return out.String(), ctx.Err()
}

func streamGemini(ctx context.Context, cfg Config, req Request, onDelta func(string)) (string, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		base = "https://generativelanguage.googleapis.com"
	}
	parts := make([]map[string]any, 0, 2)
	if len(req.ImagePNG) > 0 {
		parts = append(parts, map[string]any{
			"inline_data": map[string]string{
				"mime_type": "image/png",
				"data":      base64.StdEncoding.EncodeToString(req.ImagePNG),
			},
		})
	}
	parts = append(parts, map[string]any{"text": req.Text})
	payload := map[string]any{
		"contents": []map[string]any{{"role": "user", "parts": parts}},
	}
	if req.System != "" {
		payload["system_instruction"] = map[string]any{
			"parts": []map[string]any{{"text": req.System}},
		}
	}
	if cfg.NoThink {
		payload["generationConfig"] = map[string]any{
			"thinkingConfig": map[string]any{"thinkingBudget": 0},
		}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	endpoint := fmt.Sprintf("%s/v1beta/models/%s:streamGenerateContent?alt=sse", base, url.PathEscape(cfg.Model))
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-goog-api-key", cfg.APIKey)
	resp, err := HTTPClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("连接失败：%w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		switch resp.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden:
			return "", errors.New("Gemini 密钥无效或没有权限")
		case http.StatusNotFound:
			return "", errors.New("找不到这个模型，检查模型名称")
		case http.StatusTooManyRequests:
			return "", errors.New("请求太频繁或额度不足，稍后再试")
		}
		if resp.StatusCode >= 500 {
			return "", errors.New("Gemini 服务暂时不可用，稍后再试")
		}
		if e.Error.Message != "" {
			return "", fmt.Errorf("接口返回 %d：%s", resp.StatusCode, e.Error.Message)
		}
		return "", fmt.Errorf("接口返回 %d：%s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	var out strings.Builder
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "" || data == "[DONE]" {
			continue
		}
		var chunk struct {
			Candidates []struct {
				Content struct {
					Parts []struct {
						Text    string `json:"text"`
						Thought bool   `json:"thought"`
					} `json:"parts"`
				} `json:"content"`
			} `json:"candidates"`
			Error *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal([]byte(data), &chunk) != nil {
			continue
		}
		if chunk.Error != nil {
			return out.String(), errors.New(chunk.Error.Message)
		}
		for _, cand := range chunk.Candidates {
			for _, p := range cand.Content.Parts {
				if p.Thought || p.Text == "" {
					continue
				}
				out.WriteString(p.Text)
				onDelta(p.Text)
			}
		}
	}
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		return out.String(), err
	}
	return out.String(), ctx.Err()
}
