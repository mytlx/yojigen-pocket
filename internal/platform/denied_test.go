package platform

import "testing"

func TestExplainDenied(t *testing.T) {
	cases := map[string]string{
		"29:52: execution error: Not authorized to send Apple events to System Events. (-1743)":            "automation",
		"执行错误：未获得授权将Apple事件发送给“访达”。 (-1743)":                                                               "automation",
		"execution error: System Events got an error: osascript is not allowed to send keystrokes. (1002)": "accessibility",
		"Access is denied.": "admin",
		"拒绝访问。":             "admin",
		"The requested operation requires elevation.": "admin",
		"exit status 1": "",
		"":              "",
	}
	for out, want := range cases {
		got := ""
		if d := ExplainDenied(out); d != nil {
			got = d.Kind
			if d.Hint == "" || d.Error() != d.Hint {
				t.Errorf("%q：没有说明", out)
			}
		}
		if got != want {
			t.Errorf("ExplainDenied(%q) = %q，应该是 %q", out, got, want)
		}
	}
}

func TestAutomationDoesNotPanic(t *testing.T) {
	// 只是查，不弹框。结果看这台机器的授权，不断言。
	t.Logf("访达：%d，System Events：%d", Automation("com.apple.finder"), Automation("com.apple.systemevents"))
	if Automation("") != AutomationUnknown {
		t.Error("没有标识时应该是查不了")
	}
}
