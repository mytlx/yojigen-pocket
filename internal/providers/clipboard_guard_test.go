package providers

import (
	"strings"
	"testing"
)

func TestDetectSensitive(t *testing.T) {
	all := []string{"api_key", "jwt", "otp", "bank_card", "id_card", "phone"}

	// === 1. API Key / Token / 密钥 / 连接串 / 密码（拼接构造合成样例，避免触发仓库 Secret Scanning） ===
	for _, sample := range []string{
		"sk-proj-" + "1234567890abcdefghijklmnop",
		"sk-ant-api03-" + "abcdefghijklmnopqrstuvwxyz0123456789",
		"AIzaSy" + "DaGmWKa4JsXZ-HjGw7ISLn_3namBGewQe",
		"LTAI" + "5t9xYzAbCdEfGhIjKlMn",
		"AKID" + "z8krbsJ5yKBZQpn74WFkmLPx3EXAMPLE",
		"ASIA" + "IOSFODNN7EXAMPLE",
		"glpat-" + "xYzAbCdEfGhIjKlMnOpQ",
		"hf_" + "aBcDeFgHiJkLmNoPqRsTuVwXyZ123456",
		"gsk_" + "1234567890abcdefghijklmnopqrstuv",
		"sk_live_" + "51H7xYzAbCdEfGhIjKlMnOpQrStUv",
		"npm_" + "1234567890abcdefghijklmnopqrstuvwxyz",
		"-----BEGIN PGP " + "PRIVATE KEY BLOCK-----\nabc\n-----END PGP PRIVATE KEY BLOCK-----",
		"Authorization: Basic " + "dXNlcjpzZWNyZXRwYXNzMTIz",
		"postgres://admin:" + "S3cr3tP@ss!@db.example.com:5432/app",
		"redis://default:" + "MyRedisPass99@10.0.0.8:6379/0",
		"OPENAI_API_KEY=" + "9f8e7d6c5b4a3210fedcba987654",
		`{"client_secret": "` + `k9M2pQ7xL4vN8wR1tY6z"}`,
		"阿里云密钥：" + "aB3dE5fG7hI9jK1lM3nO",
		"登录密码：" + "Abc@2026!",
		"WiFi密码 " + "88997766",
		"DB_PASSWORD=" + "myStrongPass99",
		"https://open.feishu.cn/open-apis/bot/v2/hook/" + "12345678-1234-1234-1234-1234567890ab",
		"1234567890abcdef1234567890abcdef." + "AbCdEfGhIjKlMnOp", // 智谱 BigModel API Key
		"Cookie: SESSDATA=" + "9f8e7d6c5b4a3210fedcba987654",
	} {
		if id, _, ok := DetectSensitive(sample, all); !ok || id != "api_key" {
			t.Errorf("expected api_key for %q, got (%q, %v)", sample, id, ok)
		}
	}
	// 非密钥/占位符/普通代码不应误报 api_key
	for _, benign := range []string{
		"password=your_password",
		"api_key = placeholder",
		"token = null",
		"密码不能为空",
		"password: req.Password",
		"postgres://user:password@localhost:5432/demo",
		"secret_name = production",
	} {
		if id, _, ok := DetectSensitive(benign, []string{"api_key"}); ok {
			t.Errorf("false positive api_key for %q (rule=%q)", benign, id)
		}
	}

	// === 2. JWT ===
	for _, jwtSample := range []string{
		"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.abc123",
		"eyJhbGciOiJub25lIn0.eyJhIjoxfQ.", // 超短 payload {"a":1}
	} {
		if id, _, ok := DetectSensitive(jwtSample, all); !ok || id != "jwt" {
			t.Errorf("expected jwt for %q, got (%q, %v)", jwtSample, id, ok)
		}
	}

	// === 3. 验证码 OTP ===
	for _, otpSample := range []string{
		"482910",
		"482 910",
		"G-482910",
		"您的验证码是 839201，5分钟内有效",
		"【支付宝】839201（登录验证码，请勿泄露）",
		"482910 是您的微信登录验证码",
		"Your GitHub verification code is: 839201",
		"839201 is your Google verification code",
		"【银行】本次动态密码为：7294，有效期10分钟",
		"您的登录验证码：A3K9B2",
	} {
		if id, _, ok := DetectSensitive(otpSample, all); !ok || id != "otp" {
			t.Errorf("expected otp for %q, got (%q, %v)", otpSample, id, ok)
		}
	}
	// 仅开启 jwt 时不命中 otp；普通年份/数字不误报 otp
	if _, _, ok := DetectSensitive("482910", []string{"jwt"}); ok {
		t.Errorf("should not detect otp when otp rule disabled")
	}
	if _, _, ok := DetectSensitive("2026年工作总结", []string{"otp"}); ok {
		t.Errorf("should not detect year as otp")
	}
	if _, _, ok := DetectSensitive("验证码有效期为 3600 秒", []string{"otp"}); ok {
		t.Errorf("should not detect duration seconds as otp")
	}

	// === 4. 银行卡号（含不间断空格、国内老卡 BIN 与上下文放宽） ===
	for _, card := range []string{
		"4532 0151 1283 0366",
		"4532\u00a00151\u00a01283\u00a00366", // 银行 App 复制的不间断空格
		"6222 0210 0148 3927 510",
		"3782-822463-10005",
		"报销信息\n收款银行卡号：6222021001483927510\n开户行：工行",
		"工资卡号：9400281946273819208", // 明确上下文下支持地方银行/非标老卡
		"银行卡号：9558801001483927512", // 明确上下文下支持非 Luhn 老工行卡
	} {
		if id, _, ok := DetectSensitive(card, []string{"bank_card"}); !ok || id != "bank_card" {
			t.Errorf("expected bank_card for %q, got (%q, %v)", card, id, ok)
		}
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

	// === 5. 身份证号（含紧贴中文、空格分段、全角 X、非法日期/省份过滤） ===
	for _, idSample := range []string{
		"11010519491231002X",
		"身份证号11010519491231002x请核对",
		"110105 19491231 002X",
		"110105 1949 1231 002Ｘ",
	} {
		if id, _, ok := DetectSensitive(idSample, all); !ok || id != "id_card" {
			t.Errorf("expected id_card for %q, got (%q, %v)", idSample, id, ok)
		}
	}
	for _, badID := range []string{
		"99010519491231002X", // 非法省份代码 99
		"110105199002300028", // 2 月 30 日不存在
	} {
		if id, _, ok := DetectSensitive(badID, []string{"id_card"}); ok {
			t.Errorf("false positive id_card for %q (rule=%q)", badID, id)
		}
	}

	// === 6. 手机号（含 +86、空格/横杠分隔、macOS 通讯录 BiDi 不可见字符） ===
	for _, phoneSample := range []string{
		"13812345678",
		"138 1234 5678",
		"138-1234-5678",
		"+86 138 1234 5678",
		"+8613812345678",
		"0086-138-1234-5678",
		"\u202d138\u00a01234\u00a05678\u202c", // Apple 通讯录复制带 BiDi + NBSP
		"１３８１２３４５６７８",                     // 全角数字手机号
		"请联系我13812345678谢谢",
	} {
		if id, _, ok := DetectSensitive(phoneSample, all); !ok || id != "phone" {
			t.Errorf("expected phone for %q, got (%q, %v)", phoneSample, id, ok)
		}
	}
	for _, nonPhone := range []string{
		"https://example.com/u/13812345678",
		"a13812345678b",
		"138123456789",
	} {
		if id, _, ok := DetectSensitive(nonPhone, []string{"phone"}); ok {
			t.Errorf("false positive phone for %q (rule=%q)", nonPhone, id)
		}
	}
}

func TestMaskText(t *testing.T) {
	if got := MaskText("482910"); got != "••••••" {
		t.Errorf("short otp mask = %q", got)
	}
	if got := MaskText("13812345678"); got != "138••••5678" {
		t.Errorf("phone mask = %q", got)
	}
	if got := MaskText("+86 138-1234-5678"); got != "138••••5678" {
		t.Errorf("formatted phone mask = %q", got)
	}
	if got := MaskText("+852 9123 4567"); got != "+852 ••••4567" {
		t.Errorf("HK phone mask = %q", got)
	}
	if got := MaskText("+1 (415) 555-0199"); got != "+1 ••••0199" {
		t.Errorf("US phone mask = %q", got)
	}
	if got := MaskText("sk-proj-1234567890abcd"); got != "sk-p••••••abcd" {
		t.Errorf("token mask = %q", got)
	}
	if got := MaskText("-----BEGIN RSA PRIVATE KEY-----\nabc\n-----END RSA PRIVATE KEY-----"); !strings.Contains(got, "已打码") {
		t.Errorf("private key mask = %q", got)
	}
}

func TestDetectSensitiveInternational(t *testing.T) {
	all := []string{"api_key", "jwt", "otp", "bank_card", "id_card", "phone"}

	// === 1. Diners Club 14 位 & 欧洲 IBAN ===
	for _, sample := range []string{
		"3056 930902 5904",
		"30569309025904",
		"DE89 3704 0044 0532 0130 00",
		"GB29 NWBK 6016 1331 9268 19",
		"FR76 3000 6000 0112 3456 7890 189",
		"CH93 0076 2011 6238 5295 7",
	} {
		if id, _, ok := DetectSensitive(sample, all); !ok || id != "bank_card" {
			t.Errorf("expected bank_card for %q, got (%q, %v)", sample, id, ok)
		}
	}
	for _, bad := range []string{
		"DE88 3704 0044 0532 0130 00", // IBAN 校验位错误
		"DE89 3704 0044 0532 0130",    // IBAN 长度错误
		"30569309025905",              // Diners Club 14 位 Luhn 错误
	} {
		if id, _, ok := DetectSensitive(bad, []string{"bank_card"}); ok {
			t.Errorf("false positive bank_card for %q (rule=%q)", bad, id)
		}
	}

	// === 2. 港澳台与欧美日韩新加身份证件 + 护照 ===
	for _, sample := range []string{
		"A123456(3)",                 // 香港 HKID 单字母
		"AB123456(9)",                // 香港 HKID 双字母
		"A123456789",                 // 台湾身份证
		"1/234567/8",                 // 澳门 BIR 斜杠格式
		"5123456(7)",                 // 澳门 BIR 括号格式
		"澳门居民身份证：12345678",            // 澳门 BIR 带上下文
		"123-45-6789",                // 美国 SSN
		"SSN: 234 56 7890",           // 美国 SSN 带上下文
		"JH 12 34 56 C",              // 英国 NINO（HMRC 合法前缀）
		"AB123456A",                  // 英国 NINO 紧凑格式
		"S1234567D",                  // 新加坡 NRIC S
		"T1234567J",                  // 新加坡 NRIC T
		"M1234567K",                  // 新加坡 FIN M（2022+）
		"4829-1736-5045",             // 日本 My Number 4-4-4
		"マイナンバー：482917365045",       // 日本 My Number 带上下文
		"900101-1234568",             // 韩国 RRN（2020 前含校验位）
		"210515-3123456",             // 韩国 RRN（2020 后新号）
		"146-454-285",                // 加拿大 SIN
		"护照号：E12345678",              // 中国护照
		"Passport No: G54321987",     // 英文上下文护照
		"P<CHNZHANG<<SAN<<<<<<<<<<<<<<<<<<<<<<<<<<<<<", // ICAO MRZ
	} {
		if id, _, ok := DetectSensitive(sample, []string{"id_card"}); !ok || id != "id_card" {
			t.Errorf("expected id_card for %q, got (%q, %v)", sample, id, ok)
		}
	}
	for _, bad := range []string{
		"A123456(4)",          // HKID 校验位错
		"A123456788",          // 台湾身份证校验位错
		"000-12-3456",         // 非法美国 SSN 区段
		"666-12-3456",         // 非法美国 SSN 666
		"Order: 123-45-6789",  // 订单号上下文排除 SSN
		"GB 12 34 56 A",       // 英国 NINO 禁用前缀 GB
		"M1234567Z",           // 新加坡 FIN M 校验位错
		"4829-1736-5046",      // 日本 My Number 校验位错
		"046-454-286",         // 加拿大 SIN 0 开头非法
		"900230-1234568",      // 韩国 RRN 非法日期 2 月 30 日
	} {
		if id, _, ok := DetectSensitive(bad, []string{"id_card"}); ok {
			t.Errorf("false positive id_card for %q (rule=%q)", bad, id)
		}
	}

	// === 3. 港澳台与国际区号手机号 ===
	for _, sample := range []string{
		"+852 9123 4567",
		"+853 6612 3456",
		"+886 912-345-678",
		"0912-345-678",
		"+1 (415) 555-0199",
		"+1-650-253-0000",
		"+44 7700 900077",
		"+81 90-1234-5678",
		"090-1234-5678",
		"+82 10-1234-5678",
		"010-1234-5678",
		"+65 9123 4567",
		"+49 151 23456789",
		"+33 6 12 34 56 78",
		"+61 412 345 678",
	} {
		if id, _, ok := DetectSensitive(sample, []string{"phone"}); !ok || id != "phone" {
			t.Errorf("expected phone for %q, got (%q, %v)", sample, id, ok)
		}
	}
	for _, bad := range []string{
		"+1234",
		"+999 1234 5678", // 非法国际区号
		"https://example.com/+85291234567",
	} {
		if id, _, ok := DetectSensitive(bad, []string{"phone"}); ok {
			t.Errorf("false positive phone for %q (rule=%q)", bad, id)
		}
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
