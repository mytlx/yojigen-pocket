package main

import (
	"slices"
	"strings"

	"yojigen-pocket/internal/llm"
	"yojigen-pocket/internal/store"
	"yojigen-pocket/internal/translate"
)

func (a *App) aiLLMConfig(p store.AIProvider) llm.Config {
	return translate.LLMConfigFor(p, a.secret)
}

func smartOpenAIName(baseURL, model string) string {
	lower := strings.ToLower(baseURL)
	if strings.Contains(lower, ":11434") || strings.Contains(lower, "ollama") {
		if model != "" {
			return "Ollama (" + model + ")"
		}
		return "本地 Ollama"
	}
	if strings.Contains(lower, "deepseek") {
		return "DeepSeek"
	}
	if strings.Contains(lower, "dashscope") {
		return "通义千问"
	}
	if strings.Contains(lower, "api.openai.com") {
		return "OpenAI"
	}
	if model != "" {
		return model
	}
	return "OpenAI 兼容"
}

func copySecret(from, to string) {
	if from == "" || to == "" || from == to {
		return
	}
	if raw, err := secrets.Get(from); err == nil && len(raw) > 0 {
		_ = secrets.Set(to, raw)
	}
}

// migrateAIConfig 将旧版分散在 translate.claude / translate.openai / translate.study.own / ocr.engine
// 的接口与密钥一次性迁移至统一的 ai.providers 模型池。幂等且不会在用户删空模型池后复活旧条目。
func (a *App) migrateAIConfig() {
	cfg := a.config.Get()
	if cfg.AI.Migrated || len(cfg.AI.Providers) > 0 {
		if !cfg.AI.Migrated {
			_ = a.config.Update(func(c *store.Config) {
				c.AI.Migrated = true
			})
		}
		return
	}

	var providers []store.AIProvider
	hasOpenAI := false
	hasClaude := false
	createdStudyID := ""

	t := cfg.Translate
	oldOAKey := a.secret(translate.KeyOpenAI)
	if strings.TrimSpace(t.OpenAI.BaseURL) != "" || strings.TrimSpace(t.OpenAI.Model) != "" || oldOAKey != "" {
		id := "ai-openai"
		p := store.AIProvider{
			ID:      id,
			Name:    smartOpenAIName(t.OpenAI.BaseURL, t.OpenAI.Model),
			Kind:    llm.OpenAI,
			BaseURL: strings.TrimSpace(t.OpenAI.BaseURL),
			Model:   strings.TrimSpace(t.OpenAI.Model),
			NoThink: t.OpenAI.NoThink,
		}
		if cfg.OCR.Engine == llm.OpenAI {
			p.Vision = true
		}
		providers = append(providers, p)
		copySecret(translate.KeyOpenAI, store.AIKeyName(id))
		hasOpenAI = true
	}

	oldCLKey := a.secret(translate.KeyClaude)
	if oldCLKey != "" || strings.TrimSpace(t.Claude.BaseURL) != "" {
		id := "ai-claude"
		model := strings.TrimSpace(t.Claude.Model)
		if model == "" {
			model = store.DefaultClaudeModel
		}
		providers = append(providers, store.AIProvider{
			ID:      id,
			Name:    "Claude",
			Kind:    llm.Claude,
			BaseURL: strings.TrimSpace(t.Claude.BaseURL),
			Model:   model,
			Vision:  true,
		})
		copySecret(translate.KeyClaude, store.AIKeyName(id))
		hasClaude = true
	}

	// 迁移 AI 精读配置
	var studyProviders []string
	switch t.Study.Provider {
	case "own":
		own := t.Study.Own
		oldStudyKey := a.secret(translate.KeyStudy)
		if strings.TrimSpace(own.Model) != "" || strings.TrimSpace(own.BaseURL) != "" || oldStudyKey != "" {
			id := "ai-study"
			kind := own.Kind
			if kind != llm.Claude {
				kind = llm.OpenAI
			}
			name := "AI 精读"
			if kind == llm.OpenAI && (own.BaseURL != "" || own.Model != "") {
				name = smartOpenAIName(own.BaseURL, own.Model) + "（精读）"
			} else if kind == llm.Claude {
				name = "Claude（精读）"
			}
			providers = append(providers, store.AIProvider{
				ID:      id,
				Name:    name,
				Kind:    kind,
				BaseURL: strings.TrimSpace(own.BaseURL),
				Model:   strings.TrimSpace(own.Model),
				NoThink: own.NoThink,
			})
			copySecret(translate.KeyStudy, store.AIKeyName(id))
			createdStudyID = id
			studyProviders = []string{id}
		}
	case llm.OpenAI:
		if hasOpenAI {
			if m := strings.TrimSpace(t.Study.Model); m != "" && m != strings.TrimSpace(t.OpenAI.Model) {
				id := "ai-study"
				providers = append(providers, store.AIProvider{
					ID:      id,
					Name:    smartOpenAIName(t.OpenAI.BaseURL, m),
					Kind:    llm.OpenAI,
					BaseURL: strings.TrimSpace(t.OpenAI.BaseURL),
					Model:   m,
					NoThink: t.OpenAI.NoThink,
				})
				copySecret(translate.KeyOpenAI, store.AIKeyName(id))
				createdStudyID = id
				studyProviders = []string{id}
			} else {
				studyProviders = []string{"ai-openai"}
			}
		}
	case llm.Claude:
		if hasClaude {
			if m := strings.TrimSpace(t.Study.Model); m != "" && m != strings.TrimSpace(t.Claude.Model) {
				id := "ai-study"
				providers = append(providers, store.AIProvider{
					ID:      id,
					Name:    "Claude（精读）",
					Kind:    llm.Claude,
					BaseURL: strings.TrimSpace(t.Claude.BaseURL),
					Model:   m,
					Vision:  true,
				})
				copySecret(translate.KeyClaude, store.AIKeyName(id))
				createdStudyID = id
				studyProviders = []string{id}
			} else {
				studyProviders = []string{"ai-claude"}
			}
		}
	}
	_ = createdStudyID

	// 重映射翻译服务顺序
	var newServices []store.TranslateService
	seen := map[string]bool{}
	pushSvc := func(id string, on bool) {
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		newServices = append(newServices, store.TranslateService{ID: id, On: on})
	}
	for _, s := range t.Services {
		switch s.ID {
		case llm.OpenAI:
			if hasOpenAI {
				pushSvc("ai-openai", s.On)
			}
		case llm.Claude:
			if hasClaude {
				pushSvc("ai-claude", s.On)
			}
		case "youdao", "baidu":
			pushSvc(s.ID, s.On)
		}
	}
	for _, id := range []string{"youdao", "baidu"} {
		pushSvc(id, true)
	}

	// 迁移 OCR 引擎顺序
	var ocrEngines []string
	switch cfg.OCR.Engine {
	case llm.Claude:
		if hasClaude {
			ocrEngines = []string{"ai-claude", "system"}
		}
	case llm.OpenAI:
		if hasOpenAI {
			ocrEngines = []string{"ai-openai", "system"}
		}
	}
	if len(ocrEngines) == 0 {
		ocrEngines = []string{"system"}
	}

	_ = a.config.Update(func(c *store.Config) {
		c.AI.Migrated = true
		c.AI.Providers = providers
		c.Translate.Services = newServices
		if len(studyProviders) > 0 {
			c.Translate.Study.Providers = studyProviders
		}
		if len(c.OCR.Engines) == 0 {
			c.OCR.Engines = ocrEngines
		}
		// 保持有道/百度顺序一致
		for _, id := range []string{"youdao", "baidu"} {
			if !slices.ContainsFunc(c.Translate.Services, func(s store.TranslateService) bool { return s.ID == id }) {
				c.Translate.Services = append(c.Translate.Services, store.TranslateService{ID: id, On: true})
			}
		}
	})
}
