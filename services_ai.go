package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"yojigen-pocket/internal/llm"
	"yojigen-pocket/internal/store"
)

// AI 是统一的 AI 模型池服务，管理各模型的系统凭据密钥、拉取可用模型列表和连通性测试。
type AI struct{ a *App }

func validAIID(id string) bool {
	id = strings.TrimSpace(id)
	if id == "" || len(id) > 80 {
		return false
	}
	return !strings.ContainsAny(id, "/\\:\r\n\t ")
}

// KeyStatus 返回每个 AI 模型条目是否已保存 API 密钥（不返回密钥内容本身）。
func (s *AI) KeyStatus() map[string]bool {
	out := map[string]bool{}
	for _, p := range s.a.config.Get().AI.Providers {
		out[p.ID] = s.a.secret(store.AIKeyName(p.ID)) != ""
	}
	return out
}

// SetKey 保存或清除指定 AI 模型条目的 API 密钥（存储在系统凭据管理器里）。
func (s *AI) SetKey(id, value string) error {
	if !validAIID(id) {
		return errors.New("无效的模型 ID")
	}
	name := store.AIKeyName(strings.TrimSpace(id))
	value = strings.TrimSpace(value)
	if value == "" {
		return secrets.Delete(name)
	}
	return secrets.Set(name, []byte(value))
}

// CopyKey 在系统凭据管理器中把源模型条目的 API 密钥复制给新条目。
func (s *AI) CopyKey(fromID, toID string) error {
	if !validAIID(fromID) || !validAIID(toID) {
		return errors.New("无效的模型 ID")
	}
	raw, err := secrets.Get(store.AIKeyName(strings.TrimSpace(fromID)))
	if err != nil || len(raw) == 0 {
		return nil
	}
	return secrets.Set(store.AIKeyName(strings.TrimSpace(toID)), raw)
}

// DeleteKey 删除指定 AI 模型条目在系统凭据管理器中的 API 密钥。
func (s *AI) DeleteKey(id string) error {
	if !validAIID(id) {
		return errors.New("无效的模型 ID")
	}
	return secrets.Delete(store.AIKeyName(strings.TrimSpace(id)))
}

// Test 测试指定 AI 模型条目的连通性，返回耗时和简短响应。
func (s *AI) Test(ctx context.Context, id string) (string, error) {
	p, ok := s.a.config.Get().AI.Find(id)
	if !ok {
		return "", errors.New("找不到这个 AI 模型条目")
	}
	cfg := s.a.aiLLMConfig(p)
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	start := time.Now()
	out, err := llm.Stream(ctx, cfg, llm.Request{Text: "Reply with OK only."}, nil)
	if err != nil {
		return "", err
	}
	ms := time.Since(start).Milliseconds()
	reply := strings.TrimSpace(out)
	if len([]rune(reply)) > 24 {
		reply = string([]rune(reply)[:24]) + "…"
	}
	if reply == "" {
		return fmt.Sprintf("连接成功（%d ms）", ms), nil
	}
	return fmt.Sprintf("连接成功（%d ms）· %s", ms, reply), nil
}

// FetchModels 从指定 AI 模型条目对应的服务商接口拉取可用模型列表。
func (s *AI) FetchModels(ctx context.Context, id string) ([]string, error) {
	p, ok := s.a.config.Get().AI.Find(id)
	if !ok {
		return nil, errors.New("找不到这个 AI 模型条目")
	}
	return llm.FetchModels(ctx, s.a.aiLLMConfig(p))
}
