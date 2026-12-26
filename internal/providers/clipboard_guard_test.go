package providers

import (
	"strings"
	"testing"
)

func TestDetectSensitive(t *testing.T) {
	all := []string{"api_key", "jwt", "otp", "bank_card", "id_card", "phone"}

	if id, _, ok := DetectSensitive("sk-proj-1234567890abcdefghijklmnop", all); !ok || id != "api_key" {
		t.Errorf("expected api_key, got (%q, %v)", id, ok)
	}
	if id, _, ok := DetectSensitive("eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.abc123", all); !ok || id != "jwt" {
		t.Errorf("expected jwt, got (%q, %v)", id, ok)
	}
	if id, _, ok := DetectSensitive("482910", all); !ok || id != "otp" {
		t.Errorf("expected otp for 6 digits, got (%q, %v)", id, ok)
	}
	if id, _, ok := DetectSensitive("您的验证码是 839201，5分钟内有效", all); !ok || id != "otp" {
		t.Errorf("expected otp in context, got (%q, %v)", id, ok)
	}
	// 合法 Luhn 测试卡号（Visa / 银联 / Amex）
	if id, _, ok := DetectSensitive("4532 0151 1283 0366", all); !ok || id != "bank_card" {
		t.Errorf("expected bank_card for Visa, got (%q, %v)", id, ok)
	}
	if id, _, ok := DetectSensitive("6222 0210 0148 3927 510", all); !ok || id != "bank_card" {
		t.Errorf("expected bank_card for UnionPay 19-digit, got (%q, %v)", id, ok)
	}
	if id, _, ok := DetectSensitive("3782-822463-10005", all); !ok || id != "bank_card" {
		t.Errorf("expected bank_card for Amex 15-digit, got (%q, %v)", id, ok)
	}
	// 非法 Luhn
	if _, _, ok := DetectSensitive("4532 0151 1283 0367", all); ok {
		t.Errorf("expected invalid Luhn not detected as bank_card")
	}
	// 常见误报场景：SAP 凭证号/含日期单号/超长数字截断/非卡组织前缀/带订单上下文/表格行/URL/低熵科目号
	for _, nonCard := range []string{
		"541034499320261226",                    // 18 位含日期，Mastercard 只能 16 位
		"62202612260001234",                     // 含 20261226 日期且无银行卡上下文
		"1002000000123456",                      // 1 开头非银行卡 BIN
		"45320151128303661234",                  // 20 位超长编号，禁止截断子串
		"订单号：4532015112830366",                // 明确是订单号
		"凭证编号 6222021001483927510",             // 明确是凭证编号
		"https://example.com/p/4532015112830366", // URL 路径数字
		"6222020000000005",                      // 连续 6 个以上 0（低熵测试/科目号）
		"1001\t4532015112830366\t凭证",           // 表格 TSV 粘贴
	} {
		if id, _, ok := DetectSensitive(nonCard, []string{"bank_card"}); ok {
			t.Errorf("false positive bank_card for %q (rule=%q)", nonCard, id)
		}
	}
	// 明确带「银行卡」上下文时，即使在多行文本中也能正确识别真实卡号
	if id, _, ok := DetectSensitive("报销信息\n收款银行卡号：6222021001483927510\n开户行：工行", []string{"bank_card"}); !ok || id != "bank_card" {
		t.Errorf("expected bank_card with explicit context, got (%q, %v)", id, ok)
	}
	// 合法校验位测试身份证号（11010519491231002X）
	if id, _, ok := DetectSensitive("11010519491231002X", all); !ok || id != "id_card" {
		t.Errorf("expected id_card, got (%q, %v)", id, ok)
	}
	if id, _, ok := DetectSensitive("13812345678", all); !ok || id != "phone" {
		t.Errorf("expected phone, got (%q, %v)", id, ok)
	}
	// 仅开启 jwt 时不命中 otp
	if _, _, ok := DetectSensitive("482910", []string{"jwt"}); ok {
		t.Errorf("should not detect otp when otp rule disabled")
	}
}

func TestMaskText(t *testing.T) {
	if got := MaskText("482910"); got != "••••••" {
		t.Errorf("short otp mask = %q", got)
	}
	if got := MaskText("13812345678"); got != "138••••5678" {
		t.Errorf("phone mask = %q", got)
	}
	if got := MaskText("sk-proj-1234567890abcd"); got != "sk-p••••••abcd" {
		t.Errorf("token mask = %q", got)
	}
	if got := MaskText("-----BEGIN RSA PRIVATE KEY-----\nabc\n-----END RSA PRIVATE KEY-----"); !strings.Contains(got, "已打码") {
		t.Errorf("private key mask = %q", got)
	}
}

func TestCleanTrackingURL(t *testing.T) {
	clean, removed, ok := CleanTrackingURL("https://example.com/post?id=42&utm_source=x&utm_medium=social&fbclid=abc#top")
	if !ok || removed != 3 {
		t.Fatalf("expected removed=3 ok=true, got (%q, %d, %v)", clean, removed, ok)
	}
	if !strings.Contains(clean, "id=42") || strings.Contains(clean, "utm_") || strings.Contains(clean, "fbclid") || !strings.HasSuffix(clean, "#top") {
		t.Errorf("unexpected cleaned URL: %q", clean)
	}
	if _, _, ok := CleanTrackingURL("https://example.com/post?id=42"); ok {
		t.Errorf("URL without tracking params should return ok=false")
	}
	biliClean, biliRemoved, biliOK := CleanTrackingURL("https://www.bilibili.com/video/BV1YW4y1W7nJ/?spm_id_from=333.337.search-card.all.click&vd_source=783d13d8067acb36b131d9f7685253b9")
	if !biliOK || biliRemoved != 2 || biliClean != "https://www.bilibili.com/video/BV1YW4y1W7nJ/" {
		t.Errorf("unexpected bilibili cleaned URL: (%q, %d, %v)", biliClean, biliRemoved, biliOK)
	}
}

func TestTimestampAndColorHints(t *testing.T) {
	if ts, ok := TimestampHint("1700000000"); !ok || !strings.HasPrefix(ts, "2023-") {
		t.Errorf("unexpected 10-digit timestamp hint: (%q, %v)", ts, ok)
	}
	if ts, ok := TimestampHint("1700000000000"); !ok || !strings.HasPrefix(ts, "2023-") {
		t.Errorf("unexpected 13-digit timestamp hint: (%q, %v)", ts, ok)
	}
	if _, ok := TimestampHint("12345"); ok {
		t.Errorf("short number should not match timestamp")
	}
	if col, ok := ColorHint("#2f6bff"); !ok || col != "#2f6bff" {
		t.Errorf("unexpected color hint: (%q, %v)", col, ok)
	}
}
