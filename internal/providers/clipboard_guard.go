package providers

import (
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// SensitiveRule 描述一类可识别并自动打码的敏感内容规则。
type SensitiveRule struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// SensitiveRules 是内置的全部敏感内容规则（按检测优先级排列）。
var SensitiveRules = []SensitiveRule{
	{ID: "api_key", Label: "密钥 / Token"},
	{ID: "jwt", Label: "JWT 令牌"},
	{ID: "otp", Label: "验证码"},
	{ID: "bank_card", Label: "银行卡号"},
	{ID: "id_card", Label: "身份证号"},
	{ID: "phone", Label: "手机号"},
}

const maxGuardScanBytes = 32 << 10

var (
	reAPIKey = regexp.MustCompile(`(?m)(?:` +
		`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----` +
		`|AKIA[0-9A-Z]{16}` +
		`|sk-(?:proj-|ant-)?[A-Za-z0-9_-]{20,}` +
		`|(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}` +
		`|github_pat_[A-Za-z0-9_]{20,}` +
		`|xox[baprs]-[A-Za-z0-9-]{10,}` +
		`|(?i:Bearer\s+[A-Za-z0-9._~+/=-]{20,})` +
		`)`)
	reGuardJWT   = regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]*`)
	reOTPOnly    = regexp.MustCompile(`^\d{6}$`)
	reOTPContext = regexp.MustCompile(`(?i)(?:验证码|校验码|动态码|安全码|\botp\b|verification\s+code|passcode)[^\d]{0,12}(\d{4,8})\b`)
	reBankCand   = regexp.MustCompile(`(?:\d[ -]?){15,18}\d`)
	reIDCard     = regexp.MustCompile(`(?i)\b([1-9]\d{5}(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dX])\b`)
	rePhone      = regexp.MustCompile(`(?:^|[^\d])(1[3-9]\d{9})(?:$|[^\d])`)
	reColorVal   = regexp.MustCompile(`(?i)^(#(?:[0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})|(?:rgb|hsl)a?\(\s*[\d.]+%?(?:\s*[,\s]\s*[\d.]+%?){2}(?:\s*[,/]\s*[\d.]+%?)?\s*\))$`)
	reTSDigits   = regexp.MustCompile(`^\d{10}(\d{3})?$`)
)

// DetectSensitive 检测 text 是否命中 enabledRules 中的敏感内容规则。
func DetectSensitive(text string, enabledRules []string) (ruleID, label string, ok bool) {
	if len(enabledRules) == 0 {
		return "", "", false
	}
	trimmed := strings.TrimSpace(text)
	if trimmed == "" || len(trimmed) > maxGuardScanBytes {
		return "", "", false
	}
	for _, r := range SensitiveRules {
		if !slices.Contains(enabledRules, r.ID) {
			continue
		}
		if matchesSensitiveRule(r.ID, trimmed) {
			return r.ID, r.Label, true
		}
	}
	return "", "", false
}

func matchesSensitiveRule(id, text string) bool {
	switch id {
	case "api_key":
		return reAPIKey.MatchString(text)
	case "jwt":
		return reGuardJWT.MatchString(text)
	case "otp":
		return reOTPOnly.MatchString(text) || reOTPContext.MatchString(text)
	case "bank_card":
		for _, cand := range reBankCand.FindAllString(text, 8) {
			digits := stripDigits(cand)
			if len(digits) >= 16 && len(digits) <= 19 && luhnValid(digits) {
				return true
			}
		}
		return false
	case "id_card":
		for _, m := range reIDCard.FindAllStringSubmatch(text, 8) {
			if len(m) >= 2 && chineseIDValid(strings.ToUpper(m[1])) {
				return true
			}
		}
		return false
	case "phone":
		// 短文本或清晰分隔的手机号才算敏感，避免误伤包含 11 位数字的大段日志/订单号。
		if len([]rune(text)) > 240 && strings.Count(text, "\n") > 3 {
			return false
		}
		return rePhone.MatchString(text)
	}
	return false
}

func stripDigits(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func luhnValid(digits string) bool {
	sum := 0
	alt := false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if d < 0 || d > 9 {
			return false
		}
		if alt {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		alt = !alt
	}
	return sum > 0 && sum%10 == 0
}

var (
	idWeights = [...]int{7, 9, 10, 5, 8, 4, 2, 1, 6, 3, 7, 9, 10, 5, 8, 4, 2}
	idChecks  = [...]byte{'1', '0', 'X', '9', '8', '7', '6', '5', '4', '3', '2'}
)

func chineseIDValid(id string) bool {
	if len(id) != 18 {
		return false
	}
	sum := 0
	for i := range 17 {
		d := id[i] - '0'
		if d > 9 {
			return false
		}
		sum += int(d) * idWeights[i]
	}
	return id[17] == idChecks[sum%11]
}

// MaskText 将敏感文本生成用于界面展示的脱敏字符串（不改变原始存储和复制内容）。
func MaskText(text string) string {
	t := strings.TrimSpace(text)
	if t == "" {
		return "••••••"
	}
	if strings.Contains(t, "\n") || strings.Contains(t, "PRIVATE KEY") {
		return "••••••（已打码）"
	}
	r := []rune(t)
	n := len(r)
	switch {
	case n <= 8:
		return "••••••"
	case n == 11 && rePhone.MatchString(t):
		return string(r[:3]) + "••••" + string(r[7:])
	default:
		return string(r[:4]) + "••••••" + string(r[n-4:])
	}
}

var trackingExactParams = map[string]bool{
	"spm":              true,
	"spm_id_from":      true,
	"from_spmid":       true,
	"bsource":          true,
	"fbclid":           true,
	"gclid":            true,
	"yclid":            true,
	"msclkid":          true,
	"igshid":           true,
	"mc_cid":           true,
	"mc_eid":           true,
	"ref_src":          true,
	"vd_source":        true,
	"share_source":     true,
	"share_medium":     true,
	"share_plat":       true,
	"share_tag":        true,
	"share_session_id": true,
	"si":               true,
	"_hsenc":           true,
	"_hsmi":            true,
}

func isTrackingParam(key string) bool {
	k := strings.ToLower(key)
	return strings.HasPrefix(k, "utm_") || trackingExactParams[k]
}

// CleanTrackingURL 去除 http/https 链接里的常见追踪参数；仅在确实移除了至少一项时返回 ok=true。
func CleanTrackingURL(raw string) (cleaned string, removed int, ok bool) {
	t := strings.TrimSpace(raw)
	if len(t) > 4096 || strings.ContainsAny(t, " \t\r\n") {
		return "", 0, false
	}
	if !strings.HasPrefix(strings.ToLower(t), "http://") && !strings.HasPrefix(strings.ToLower(t), "https://") {
		return "", 0, false
	}
	u, err := url.Parse(t)
	if err != nil || u.Host == "" || u.RawQuery == "" {
		return "", 0, false
	}
	q := u.Query()
	for k := range q {
		if isTrackingParam(k) {
			removed += len(q[k])
			q.Del(k)
		}
	}
	if removed == 0 {
		return "", 0, false
	}
	u.RawQuery = q.Encode()
	return u.String(), removed, true
}

// TimestampHint 识别 10 位（秒）或 13 位（毫秒）Unix 时间戳（2000–2100 年），返回本地时间字符串。
func TimestampHint(text string) (string, bool) {
	t := strings.TrimSpace(text)
	if !reTSDigits.MatchString(t) {
		return "", false
	}
	n, err := strconv.ParseInt(t, 10, 64)
	if err != nil {
		return "", false
	}
	var tm time.Time
	if len(t) == 13 {
		tm = time.UnixMilli(n)
	} else {
		tm = time.Unix(n, 0)
	}
	y := tm.Year()
	if y < 2000 || y > 2100 {
		return "", false
	}
	return tm.Local().Format("2006-01-02 15:04:05"), true
}

// ColorHint 识别常见颜色字面量（Hex / rgb / hsl）。
func ColorHint(text string) (string, bool) {
	t := strings.TrimSpace(text)
	if len(t) > 40 || !reColorVal.MatchString(t) {
		return "", false
	}
	return t, true
}
