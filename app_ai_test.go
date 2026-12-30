package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"yojigen-pocket/internal/llm"
	"yojigen-pocket/internal/store"
	"yojigen-pocket/internal/translate"
)

type memSecrets map[string][]byte

func (m memSecrets) Get(name string) ([]byte, error) {
	if v, ok := m[name]; ok {
		return v, nil
	}
	return nil, errors.New("not found")
}

func (m memSecrets) Set(name string, value []byte) error {
	m[name] = append([]byte(nil), value...)
	return nil
}

func (m memSecrets) Delete(name string) error {
	delete(m, name)
	return nil
}

func TestMigrateAIConfigAndIdempotent(t *testing.T) {
	prev := secrets
	mem := memSecrets{
		translate.KeyClaude: []byte("sk-ant-old"),
		translate.KeyStudy:  []byte("sk-study-old"),
	}
	secrets = mem
	defer func() { secrets = prev }()

	cs := store.NewConfigStore(filepath.Join(t.TempDir(), "config.json"))
	_ = cs.Update(func(c *store.Config) {
		c.AI = store.AIConfig{}
		c.Translate.Services = []store.TranslateService{
			{ID: "openai", On: true},
			{ID: "claude", On: false},
			{ID: "youdao", On: true},
			{ID: "baidu", On: true},
		}
		c.Translate.OpenAI = store.LLMConfig{BaseURL: "http://192.168.1.50:11434/v1", Model: "qwen3:1.7b", NoThink: true}
		c.Translate.Claude = store.LLMConfig{Model: "claude-opus-5-5"}
		c.Translate.Study = store.StudyConfig{
			Provider: "own",
			Own:      store.StudyAPI{Kind: "openai", LLMConfig: store.LLMConfig{BaseURL: "https://api.deepseek.com/v1", Model: "deepseek-chat"}},
		}
		c.OCR.Engine = "openai"
	})

	a := &App{config: cs}
	a.migrateAIConfig()

	cfg := cs.Get()
	if !cfg.AI.Migrated {
		t.Fatal("Migrated 应为 true")
	}
	if len(cfg.AI.Providers) != 3 {
		t.Fatalf("应迁移 3 个模型条目，得到 %+v", cfg.AI.Providers)
	}
	oa, ok := cfg.AI.Find("ai-openai")
	if !ok || oa.Kind != llm.OpenAI || !oa.NoThink || !oa.Vision || oa.Name != "Ollama (qwen3:1.7b)" {
		t.Fatalf("OpenAI/Ollama 迁移不对：%+v", oa)
	}
	if _, ok := cfg.AI.Find("ai-claude"); !ok || string(mem[store.AIKeyName("ai-claude")]) != "sk-ant-old" {
		t.Fatalf("Claude 密钥未迁移")
	}
	if _, ok := cfg.AI.Find("ai-study"); !ok || string(mem[store.AIKeyName("ai-study")]) != "sk-study-old" {
		t.Fatalf("Study 独立模型或密钥未迁移")
	}
	var svcIDs []string
	for _, s := range cfg.Translate.Services {
		svcIDs = append(svcIDs, s.ID)
	}
	if got := strings.Join(svcIDs, ","); got != "ai-openai,ai-claude,youdao,baidu" {
		t.Fatalf("翻译顺序未重映射：%s", got)
	}
	if cfg.Translate.Services[1].On {
		t.Fatalf("原有停用状态应保留")
	}
	if got := strings.Join(cfg.Translate.Study.Providers, ","); got != "ai-study" {
		t.Fatalf("精读顺序不对：%s", got)
	}
	if got := strings.Join(cfg.OCR.Engines, ","); got != "ai-openai,system" {
		t.Fatalf("OCR 引擎顺序不对：%s", got)
	}

	// 幂等性：用户删空模型池后重启，不得复活旧条目。
	_ = cs.Update(func(c *store.Config) {
		c.AI.Providers = nil
	})
	a.migrateAIConfig()
	if len(cs.Get().AI.Providers) != 0 {
		t.Fatalf("幂等迁移不应复活已删除的条目：%+v", cs.Get().AI.Providers)
	}
}
