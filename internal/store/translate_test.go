package store

import "testing"

// 旧配置只有 provider：原来选的排第一，其他几个跟在后面，都能同时配置。
func TestTranslateServicesMigration(t *testing.T) {
	c, err := ParseConfig([]byte(`{"translate":{"provider":"youdao","youdaoAppKey":"app"}}`))
	if err != nil {
		t.Fatal(err)
	}
	cfg := c.Translate
	if s := cfg.Services; len(s) != 2 || s[0] != (TranslateService{"youdao", true}) || s[1] != (TranslateService{"baidu", true}) || cfg.YoudaoAppKey != "app" || !cfg.DictFirst || cfg.Study.Provider != "auto" || cfg.Study.Own.Kind != "openai" || cfg.AutoRun != "pause" {
		t.Errorf("旧配置：%+v", cfg)
	}
	c, err = ParseConfig([]byte(`{"translate":{"provider":"claude","services":[{"id":"baidu","on":false},{"id":"nope","on":true},{"id":"openai","on":true},{"id":"baidu","on":true}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	cfg = c.Translate
	if s := cfg.Services; len(s) != 3 || s[0] != (TranslateService{"baidu", false}) || s[1].ID != "openai" || s[2].ID != "youdao" || cfg.Provider != "baidu" {
		t.Errorf("要去掉重复和不认识的、保留未迁移前的旧顺序并补上传统服务：%+v", cfg)
	}
}

// 精读单独的接口和翻译的互不影响。
func TestStudyOwnAPI(t *testing.T) {
	c, err := ParseConfig([]byte(`{"translate":{"autoRun":"off","openai":{"baseUrl":"https://a/v1","model":"qwen-mt-plus"},"study":{"provider":"own","own":{"kind":"openai","baseUrl":"https://b/v1","model":"big"}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	cfg := c.Translate
	if cfg.Study.Provider != "own" || cfg.Study.Own.BaseURL != "https://b/v1" || cfg.Study.Own.Model != "big" || cfg.OpenAI.Model != "qwen-mt-plus" || cfg.AutoRun != "off" {
		t.Errorf("%+v", cfg)
	}
}
