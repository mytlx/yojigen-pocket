package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// FetchModels 从服务商接口拉取可用模型列表，去重排序后返回。
func FetchModels(ctx context.Context, cfg Config) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	var endpoint string
	headers := map[string]string{}
	switch cfg.Provider {
	case OpenAI:
		base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
		if base == "" {
			return nil, errors.New("请先填写接口地址")
		}
		endpoint = base + "/models"
		if cfg.APIKey != "" {
			headers["Authorization"] = "Bearer " + cfg.APIKey
		}
	case Gemini:
		base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
		if base == "" {
			base = "https://generativelanguage.googleapis.com"
		}
		if cfg.APIKey == "" {
			return nil, errors.New("请先填写 API 密钥")
		}
		endpoint = base + "/v1beta/models"
		headers["x-goog-api-key"] = cfg.APIKey
	case Claude:
		base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
		if base == "" {
			base = "https://api.anthropic.com"
		}
		if cfg.APIKey == "" {
			return nil, errors.New("请先填写 API 密钥")
		}
		endpoint = base + "/v1/models"
		headers["x-api-key"] = cfg.APIKey
		headers["anthropic-version"] = "2023-06-01"
	default:
		return nil, fmt.Errorf("不支持的接口：%s", cfg.Provider)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接失败：%w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(raw, &e) == nil && e.Error.Message != "" {
			return nil, fmt.Errorf("拉取失败（%d）：%s", resp.StatusCode, e.Error.Message)
		}
		return nil, fmt.Errorf("拉取失败（%d）：%s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}

	seen := map[string]struct{}{}
	add := func(id string) {
		id = strings.TrimSpace(id)
		if id != "" {
			seen[id] = struct{}{}
		}
	}
	if cfg.Provider == Gemini {
		var body struct {
			Models []struct {
				Name                       string   `json:"name"`
				SupportedGenerationMethods []string `json:"supportedGenerationMethods"`
			} `json:"models"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			return nil, fmt.Errorf("解析模型列表失败：%w", err)
		}
		for _, m := range body.Models {
			if len(m.SupportedGenerationMethods) > 0 && !slices.Contains(m.SupportedGenerationMethods, "generateContent") {
				continue
			}
			add(strings.TrimPrefix(m.Name, "models/"))
		}
	} else {
		var body struct {
			Data []struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err := json.Unmarshal(raw, &body); err != nil {
			return nil, fmt.Errorf("解析模型列表失败：%w", err)
		}
		for _, m := range body.Data {
			add(m.ID)
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	slices.Sort(out)
	return out, nil
}
