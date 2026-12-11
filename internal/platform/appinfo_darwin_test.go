package platform

import "testing"

func TestParseAppInfo(t *testing.T) {
	got := parseAppInfo("\"LSDisplayName\"=\"Google Chrome\"\n\"LSBundlePath\"=\"/Applications/Google Chrome.app\"\n")
	if got.Name != "Google Chrome" || got.Path != "/Applications/Google Chrome.app" {
		t.Errorf("%+v", got)
	}
	if got := parseAppInfo("\"LSDisplayName\"=\"访达\""); got.Name != "访达" || got.Path != "" {
		t.Errorf("%+v", got)
	}
	if got := parseAppInfo(""); got != (App{}) {
		t.Errorf("%+v", got)
	}
}
