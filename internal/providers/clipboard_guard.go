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
	reOTPContext     = regexp.MustCompile(`(?i)(?:验证码|校验码|动态码|安全码|\botp\b|verification\s+code|passcode)[^\d]{0,12}(\d{4,8})\b`)
	reBankCand       = regexp.MustCompile(`\d(?:[ -]?\d){14,18}`)
	reBankPositive   = regexp.MustCompile(`(?i)(?:银行卡|借记卡|储蓄卡|信用卡|工资卡|一类卡|二类卡|卡号|银联|bank\s*card|credit\s*card|debit\s*card|card\s*(?:no\.?|num(?:ber)?)|unionpay|visa|mastercard|amex)`)
	reBankNegative   = regexp.MustCompile(`(?i)(?:订单|单号|运单|快递|物流|凭证|发票|税号|流水|交易号|商户号|批次|编号|编码|工单|合同|科目|资产|条码|物料|货号|车架|保单|imei|iccid|isbn|sku|sap|erp|order|invoice|voucher|tracking|waybill|trace|span|request|session|serial|doc(?:no|num)?|bill|ticket|txid|hash|uuid|guid|account_?id|user_?id|org_?id)`)
	reEmbeddedDate   = regexp.MustCompile(`20(?:1\d|2\d|3[0-5])(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])`)
	reIDCard         = regexp.MustCompile(`(?i)\b([1-9]\d{5}(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dX])\b`)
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
		return containsSmartBankCard(text)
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

// containsSmartBankCard 智能识别真实银行卡号，过滤 ERP 凭证号、订单号、时间戳、运单号、表格导出等误报。
func containsSmartBankCard(text string) bool {
	// URL 路径/查询串里的长数字串几乎不可能是银行卡号。
	low := strings.ToLower(text)
	if !strings.ContainsAny(text, " \t\r\n") && (strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://")) {
		return false
	}
	hasGlobalPositive := reBankPositive.MatchString(text)
	// 多行表格（含 Tab）或大段日志，除非明确出现银行卡语义关键词，否则不当成银行卡打码。
	if !hasGlobalPositive {
		if strings.Contains(text, "\t") || (len([]rune(text)) > 240 && strings.Count(text, "\n") > 3) {
			return false
		}
	}
	locs := reBankCand.FindAllStringIndex(text, 12)
	for _, loc := range locs {
		if !validBankBoundary(text, loc[0], loc[1]) {
			continue
		}
		raw := text[loc[0]:loc[1]]
		if !validBankFormat(raw) {
			continue
		}
		digits := stripDigits(raw)
		if !validBankBINAndLength(digits) || !luhnValid(digits) {
			continue
		}
		if isDegenerateCardDigits(digits) {
			continue
		}
		beforeCtx, afterCtx := surroundingContext(text, loc[0], loc[1], 36, 16)
		nearPositive := reBankPositive.MatchString(beforeCtx) || reBankPositive.MatchString(afterCtx)
		if !nearPositive {
			if reBankNegative.MatchString(beforeCtx) {
				continue
			}
			// 原始串里直接嵌有连续近期日期（如 20261226）的多半是订单/凭证/流水号，而非银行卡号。
			if reEmbeddedDate.MatchString(raw) {
				continue
			}
		}
		return true
	}
	return false
}

// validBankBoundary 要求候选卡号前后不能紧贴字母、数字、下划线、点或路径斜杠，防止截断更长编号或文件名。
func validBankBoundary(text string, start, end int) bool {
	isBadEdge := func(r rune) bool {
		return unicode.IsDigit(r) || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			r == '_' || r == '.' || r == '/' || r == '\\'
	}
	if start > 0 {
		prefix := []rune(text[:start])
		if isBadEdge(prefix[len(prefix)-1]) {
			return false
		}
	}
	if end < len(text) {
		for _, r := range text[end:] {
			if isBadEdge(r) {
				return false
			}
			break
		}
	}
	return true
}

// validBankFormat 检查分隔符格式：要么纯数字，要么使用单一分隔符（空格或横杠）且符合常见卡号分段。
func validBankFormat(raw string) bool {
	hasSpace := strings.ContainsRune(raw, ' ')
	hasDash := strings.ContainsRune(raw, '-')
	if !hasSpace && !hasDash {
		return true
	}
	if hasSpace && hasDash {
		return false
	}
	sep := " "
	if hasDash {
		sep = "-"
	}
	parts := strings.Split(raw, sep)
	lens := make([]int, len(parts))
	for i, p := range parts {
		if len(p) == 0 {
			return false
		}
		lens[i] = len(p)
	}
	// 常见银行卡号分段模式：4-4-4-4 / 4-4-4-4-1..3 / 4-4-4-6..7 / 4-6-5 (Amex) / 6-4-4-4..5 / 6-10..13
	if len(lens) == 4 && lens[0] == 4 && lens[1] == 4 && lens[2] == 4 && lens[3] >= 4 && lens[3] <= 7 {
		return true
	}
	if len(lens) == 5 && lens[0] == 4 && lens[1] == 4 && lens[2] == 4 && lens[3] == 4 && lens[4] >= 1 && lens[4] <= 3 {
		return true
	}
	if len(lens) == 3 && lens[0] == 4 && lens[1] == 6 && lens[2] == 5 {
		return true
	}
	if len(lens) == 2 && lens[0] == 6 && lens[1] >= 10 && lens[1] <= 13 {
		return true
	}
	if len(lens) == 4 && lens[0] == 6 && lens[1] == 4 && lens[2] == 4 && (lens[3] == 4 || lens[3] == 5) {
		return true
	}
	return false
}

// validBankBINAndLength 按 ISO/IEC 7812 卡组织 BIN 前缀与发卡长度精确校验。
func validBankBINAndLength(d string) bool {
	n := len(d)
	if n < 15 || n > 19 {
		return false
	}
	p2, _ := strconv.Atoi(d[:2])
	p4, _ := strconv.Atoi(d[:4])
	switch {
	case strings.HasPrefix(d, "62"):
		// 银联（UnionPay）：16–19 位
		return n >= 16 && n <= 19
	case d[0] == '4':
		// Visa：16 位或 19 位
		return n == 16 || n == 19
	case (p2 >= 51 && p2 <= 55) || (p4 >= 2221 && p4 <= 2720):
		// Mastercard：严格 16 位
		return n == 16
	case p2 == 34 || p2 == 37:
		// American Express：严格 15 位
		return n == 15
	case p4 >= 3528 && p4 <= 3589:
		// JCB：16–19 位
		return n >= 16 && n <= 19
	case p4 == 6011 || (p2 == 65) || (d[:3] >= "644" && d[:3] <= "649"):
		// Discover：16–19 位
		return n >= 16 && n <= 19
	case p4 == 9558:
		// 工行老 95588 借记卡：19 位
		return n == 19
	case p4 == 6013 || p4 == 6014 || p4 == 6029 || p4 == 6033 || p4 == 6036 || p4 == 6037:
		// 国内早期银联/商业银行标准 BIN：16–19 位
		return n >= 16 && n <= 19
	}
	return false
}

// isDegenerateCardDigits 过滤测试号、全零填充的科目号/编号及超长顺子号。
func isDegenerateCardDigits(d string) bool {
	uniq := [10]bool{}
	uniqCount := 0
	sameRun := 1
	ascRun := 1
	descRun := 1
	for i := 0; i < len(d); i++ {
		c := d[i] - '0'
		if !uniq[c] {
			uniq[c] = true
			uniqCount++
		}
		if i > 0 {
			prev := d[i-1] - '0'
			if c == prev {
				sameRun++
				if sameRun >= 6 {
					return true
				}
			} else {
				sameRun = 1
			}
			if c == prev+1 {
				ascRun++
				if ascRun >= 7 {
					return true
				}
			} else {
				ascRun = 1
			}
			if prev == c+1 {
				descRun++
				if descRun >= 7 {
					return true
				}
			} else {
				descRun = 1
			}
		}
	}
	return uniqCount < 4
}

func surroundingContext(text string, start, end, beforeRunes, afterRunes int) (string, string) {
	pre := []rune(text[:start])
	if len(pre) > beforeRunes {
		pre = pre[len(pre)-beforeRunes:]
	}
	post := []rune(text[end:])
	if len(post) > afterRunes {
		post = post[:afterRunes]
	}
	return string(pre), string(post)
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
