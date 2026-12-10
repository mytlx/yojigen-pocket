package store

import "testing"

// 旧配置只有 provider：原来选的排第一，其他几个跟在后面，都能同时配置。
func TestTranslateServicesMigration(t *testing.T) {
	c, err := ParseConfig([]byte(`{"translate":{"provider":"youdao","youdaoAppKey":"app"}}`))
	if err != nil {
		t.Fatal(err)
	}
	cfg := c.Translate
	if s := cfg.Services; len(s) != 4 || s[0] != (TranslateService{"youdao", true}) || cfg.YoudaoAppKey != "app" || !cfg.DictFirst || cfg.Study.Provider != "auto" {
		t.Errorf("旧配置：%+v", cfg)
	}
	c, err = ParseConfig([]byte(`{"translate":{"provider":"claude","services":[{"id":"baidu","on":false},{"id":"nope","on":true},{"id":"openai","on":true},{"id":"baidu","on":true}]}}`))
	if err != nil {
		t.Fatal(err)
	}
	cfg = c.Translate
	if s := cfg.Services; len(s) != 4 || s[0] != (TranslateService{"baidu", false}) || s[1].ID != "openai" || cfg.Provider != "baidu" {
		t.Errorf("要去掉重复和不认识的、保留顺序：%+v", cfg)
	}
}
