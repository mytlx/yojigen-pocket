package providers

import (
	"encoding/base64"
	"math"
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
	{ID: "bank_card", Label: "银行卡 / IBAN"},
	{ID: "id_card", Label: "身份证 / 证件"},
	{ID: "phone", Label: "手机号"},
}

const maxGuardScanBytes = 32 << 10

const otpKeywordExpr = `(?:验证码|校验码|动态码|安全码|确认码|登录码|短信码|认证码|随机码|动态密码|一次性密码|两步验证|二步验证|(?i:\botp\b|verification\s+code|security\s+code|login\s+code|auth(?:entication)?\s+code|confirm(?:ation)?\s+code|one[- ]time\s+(?:code|pass(?:word|code))|passcode|2fa\s+code|mfa\s+code))`

var (
	// 主流云厂商、AI 平台、代码托管、SaaS、私钥与认证头（参考 Gitleaks / TruffleHog 规则集）。
	reAPIKeyPrefix = regexp.MustCompile(`(?m)(?:` +
		`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----` +
		`|(?:^|[^A-Za-z0-9])(?:AKIA|ASIA|AIDA|AROA|AIPA|ANPA|ANVA)[0-9A-Z]{16}(?:$|[^A-Za-z0-9])` +
		`|(?:^|[^A-Za-z0-9])LTAI[0-9A-Za-z]{16,24}(?:$|[^A-Za-z0-9])` +
		`|(?:^|[^A-Za-z0-9])AKID[0-9A-Za-z]{28,40}(?:$|[^A-Za-z0-9])` +
		`|(?:^|[^A-Za-z0-9_-])AIza[0-9A-Za-z_-]{35}(?:$|[^A-Za-z0-9_-])` +
		`|(?:^|[^A-Za-z0-9_-])sk-(?:proj-|ant-(?:api\d{2}-)?|svcacct-|or-v1-|admin-)?[A-Za-z0-9_-]{20,}(?:$|[^A-Za-z0-9_-])` +
		`|(?:^|[^A-Za-z0-9_-])(?:gsk_[A-Za-z0-9]{20,}|xai-[A-Za-z0-9_-]{20,}|pplx-[A-Za-z0-9]{20,}|hf_[A-Za-z0-9]{20,}|r8_[A-Za-z0-9]{20,}|csk-[A-Za-z0-9]{20,})(?:$|[^A-Za-z0-9_-])` +
		`|(?:^|[^A-Za-z0-9_])(?:(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})(?:$|[^A-Za-z0-9_])` +
		`|(?:^|[^A-Za-z0-9_-])gl(?:pat|oas|rt|ft|imt)-[A-Za-z0-9_-]{20,}(?:$|[^A-Za-z0-9_-])` +
		`|(?:^|[^A-Za-z0-9_-])(?:xox[baprs]-[A-Za-z0-9-]{10,}|xapp-\d-[A-Za-z0-9-]{10,})(?:$|[^A-Za-z0-9_-])` +
		`|(?:^|[^A-Za-z0-9_-])(?:(?:sk|rk)_(?:live|test)_[A-Za-z0-9]{20,}|whsec_[A-Za-z0-9]{20,})(?:$|[^A-Za-z0-9_-])` +
		`|(?:^|[^A-Za-z0-9_-])(?:npm_[A-Za-z0-9]{30,}|pypi-[A-Za-z0-9_-]{30,}|sbp_[a-f0-9]{32,}|(?:ntn|secret)_[A-Za-z0-9]{30,}|lin_api_[A-Za-z0-9]{30,}|do[por]_v1_[a-f0-9]{64}|dp\.(?:pt|st|ct|sa)\.[A-Za-z0-9]{30,}|SG\.[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{20,}|key-[a-f0-9]{32})(?:$|[^A-Za-z0-9_-])` +
		`|(?:^|[^A-Za-z0-9_.])[a-f0-9]{32}\.[A-Za-z0-9]{16}(?:$|[^A-Za-z0-9_.])` +
		`|(?:^|[^A-Za-z0-9_-])[MN][A-Za-z0-9]{23,28}\.[A-Za-z0-9_-]{6}\.[A-Za-z0-9_-]{27,38}(?:$|[^A-Za-z0-9_-])` +
		`|PuTTY-User-Key-File-\d+:` +
		`|(?:^|[^0-9A-Za-z])\d{8,11}:AA[A-Za-z0-9_-]{33}(?:$|[^A-Za-z0-9_-])` +
		`|https://(?:open\.feishu\.cn/open-apis/bot/v2/hook/[0-9a-f-]{20,}|oapi\.dingtalk\.com/robot/send\?access_token=[0-9a-f]{32,}|qyapi\.weixin\.qq\.com/cgi-bin/webhook/send\?key=[0-9a-f-]{20,})` +
		`|(?i:(?:^|[^A-Za-z])(?:Bearer\s+[A-Za-z0-9._~+/=-]{20,}|Basic\s+[A-Za-z0-9+/]{16,}={0,2})(?:$|[^A-Za-z0-9._~+/=-]))` +
		`)`)

	// 带内嵌密码的数据库/中间件连接串（postgres/mysql/mongodb/redis/amqp/mssql/sftp 等）。
	reConnURI = regexp.MustCompile(`(?i)\b(?:postgres(?:ql)?|mysql|mariadb|mongodb(?:\+srv)?|redis|rediss|amqp|amqps|mssql|sqlserver|clickhouse|oracle|ftp|sftp)://[^/\s:@]{1,64}:([^/\s@]{3,128})@[^\s/]+`)

	// 通用英文配置/环境变量密钥与会话 Cookie 赋值（配合香农熵 + 占位符过滤防误报）。
	reGenericSecretKV = regexp.MustCompile(`(?i)(?:^|[\s,{(\["'` + "`" + `])(?:[A-Za-z0-9_.-]{0,24}(?:api[_-]?key|access[_-]?(?:key|token|secret)|secret[_-]?key|client[_-]?secret|app[_-]?secret|auth[_-]?token|refresh[_-]?token|private[_-]?key|signing[_-]?key|encryption[_-]?key|session[_-]?(?:key|token|id)|jsessionid|phpsessid|sessdata|webhook[_-]?secret|master[_-]?key|bearer[_-]?token|bot[_-]?token|access[_-]?secret|secret|token))["'` + "`" + `]?\s*(?::=|=>|[:=])\s*["'` + "`" + `]?([A-Za-z0-9._~+/=-]{10,200})["'` + "`" + `]?(?:$|[\s,;}\])"'` + "`" + `])`)

	// 中文语境密钥/令牌赋值。
	reChineseSecretKV = regexp.MustCompile(`(?:密钥|秘钥|私钥|令牌|访问密钥|鉴权码|API\s*Key|AccessKey(?:\s*Secret)?|SecretKey|AppSecret)\s*[:：=]\s*["'` + "`" + `]?([A-Za-z0-9._~+/=!@#$%^&*-]{8,200})["'` + "`" + `]?`)

	// 显式密码赋值（英文 key=value 或中文「密码：xxx」）。
	rePasswordKV = regexp.MustCompile(`(?i)(?:(?:^|[\s,{(\["'` + "`" + `])(?:[A-Za-z0-9_.-]{0,20}(?:password|passwd|db_pass|redis_pass|mysql_pass|pg_pass|root_pass|admin_pass|user_pass|passphrase|pwd))["'` + "`" + `]?\s*(?::=|=>|[:=])\s*|(?:登录密码|开机密码|解锁密码|管理密码|数据库密码|wifi密码|密码|口令)(?:\s*[:：=]\s*|\s+))["'` + "`" + `]?([!-~]{6,128})["'` + "`" + `]?(?:$|[\s,;}\])"'` + "`" + `])`)

	reGuardJWT = regexp.MustCompile(`(?:^|[^A-Za-z0-9_-])(eyJ[A-Za-z0-9_-]{4,}\.eyJ[A-Za-z0-9_-]{4,}\.[A-Za-z0-9_-]*)(?:$|[^A-Za-z0-9_-])`)

	reOTPOnly         = regexp.MustCompile(`^(?:\d{6}|[Gg]-\d{6}|\d{3}[ -]\d{3})$`)
	reOTPForward      = regexp.MustCompile(otpKeywordExpr + `[^\d]{0,28}?((?:[Gg]-)?(?:\d{4,8}|\d{3}[ -]\d{3}))`)
	reOTPBackward     = regexp.MustCompile(`((?:[Gg]-)?(?:\d{4,8}|\d{3}[ -]\d{3}))[^\d]{0,22}?` + otpKeywordExpr)
	reOTPAlphaContext = regexp.MustCompile(`(?:验证码|校验码|动态码|确认码|登录码|(?i:verification\s+code|security\s+code|passcode))\s*(?:[:：=]|是|为|is)?\s*[【\["']?([A-Za-z0-9]{4,8})[】\]"']?(?:$|[^\dA-Za-z])`)

	reBankCand     = regexp.MustCompile(`\d(?:[ -]?\d){13,18}`)
	reBankPositive = regexp.MustCompile(`(?i)(?:银行卡|借记卡|储蓄卡|信用卡|工资卡|一类卡|二类卡|卡号|银联|bank\s*card|credit\s*card|debit\s*card|card\s*(?:no\.?|num(?:ber)?)|unionpay|visa|mastercard|amex|diners|iban)`)
	reBankNegative = regexp.MustCompile(`(?i)(?:订单|单号|运单|快递|物流|凭证|发票|税号|流水|交易号|商户号|批次|编号|编码|工单|合同|科目|资产|条码|物料|货号|车架|保单|imei|iccid|isbn|sku|sap|erp|order|invoice|voucher|tracking|waybill|trace|span|request|session|serial|doc(?:no|num)?|bill|ticket|txid|hash|uuid|guid|account_?id|user_?id|org_?id)`)
	reEmbeddedDate = regexp.MustCompile(`20(?:1\d|2\d|3[0-5])(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])`)

	// 支持连续 18 位或 6-8-4 / 6-4-4-4 分隔的中国大陆身份证号，使用显式非字母数字边界替代 RE2 \b。
	reIDCard = regexp.MustCompile(`(?i)(?:^|[^\dA-Za-z])([1-9]\d{5}[ -]?(?:18|19|20)\d{2}[ -]?(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])[ -]?\d{3}[\dX])(?:$|[^\dA-Za-z])`)

	// 支持纯 11 位、3-4-4 / 3-8 分隔、以及 +86 / 0086 / (+86) 国际区号的中国大陆手机号。
	rePhone        = regexp.MustCompile(`(?:^|[^\dA-Za-z])(?:\+?86[ -]?|0086[ -]?|\(\+?86\)[ -]?)?(1[3-9]\d(?:[ -]?\d{4}[ -]?\d{4}|\d{8}))(?:$|[^\dA-Za-z])`)
	rePhoneExact   = regexp.MustCompile(`^(?:\+?86[ -]?|0086[ -]?|\(\+?86\)[ -]?)?(1[3-9]\d(?:[ -]?\d{4}[ -]?\d{4}|\d{8}))$`)
	rePhoneContext = regexp.MustCompile(`(?i)(?:手机|电话|联系|致电|号码|tel|mobile|phone)`)

	reColorVal = regexp.MustCompile(`(?i)^(#(?:[0-9a-f]{3,4}|[0-9a-f]{6}|[0-9a-f]{8})|(?:rgb|hsl)a?\(\s*[\d.]+%?(?:\s*[,\s]\s*[\d.]+%?){2}(?:\s*[,/]\s*[\d.]+%?)?\s*\))$`)
	reTSDigits = regexp.MustCompile(`^\d{10}(\d{3})?$`)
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
	normalized := normalizeGuardText(trimmed)
	for _, r := range SensitiveRules {
		if !slices.Contains(enabledRules, r.ID) {
			continue
		}
		if matchesSensitiveRule(r.ID, normalized) {
			return r.ID, r.Label, true
		}
	}
	return "", "", false
}

// normalizeGuardText 清洗从通讯录/微信/网银/PDF 复制时混入的零宽字符、BiDi 控制符、不间断空格、全角数字和全角横杠。
func normalizeGuardText(s string) string {
	needsClean := false
	for _, r := range s {
		if isGuardInvisible(r) || isGuardAltSpace(r) || isGuardAltDash(r) || (r >= '０' && r <= '９') || r == 'Ｘ' || r == 'ｘ' {
			needsClean = true
			break
		}
	}
	if !needsClean {
		return s
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case isGuardInvisible(r):
			continue
		case isGuardAltSpace(r):
			b.WriteByte(' ')
		case isGuardAltDash(r):
			b.WriteByte('-')
		case r >= '０' && r <= '９':
			b.WriteByte(byte('0' + (r - '０')))
		case r == 'Ｘ' || r == 'ｘ':
			b.WriteByte('X')
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

func isGuardInvisible(r rune) bool {
	return (r >= 0x200B && r <= 0x200F) ||
		(r >= 0x202A && r <= 0x202E) ||
		(r >= 0x2060 && r <= 0x2069) ||
		r == 0xFEFF
}

func isGuardAltSpace(r rune) bool {
	return r == 0x00A0 || r == 0x2007 || r == 0x202F || r == 0x3000
}

func isGuardAltDash(r rune) bool {
	return (r >= 0x2010 && r <= 0x2015) || r == 0x2212 || r == 0xFF0D
}

func matchesSensitiveRule(id, text string) bool {
	switch id {
	case "api_key":
		return containsAPIKeyOrSecret(text)
	case "jwt":
		return containsValidJWT(text)
	case "otp":
		return containsOTP(text)
	case "bank_card":
		return containsSmartBankCard(text) || containsIBAN(text)
	case "id_card":
		return containsChineseID(text) || containsInternationalID(text)
	case "phone":
		return containsChinesePhone(text) || containsIntlPhoneGuarded(text)
	}
	return false
}

func containsAPIKeyOrSecret(text string) bool {
	if reAPIKeyPrefix.MatchString(text) {
		return true
	}
	for _, m := range reConnURI.FindAllStringSubmatch(text, 6) {
		if len(m) >= 2 && !isPlaceholderSecret(m[1]) {
			return true
		}
	}
	for _, m := range reGenericSecretKV.FindAllStringSubmatch(text, 8) {
		if len(m) < 2 {
			continue
		}
		val := m[1]
		if isPlaceholderSecret(val) || looksLikeCodeOrPath(val) {
			continue
		}
		ent := shannonEntropy(val)
		if (len(val) >= 16 && ent >= 3.0) || (len(val) >= 10 && ent >= 3.3 && hasMixedCharClasses(val)) {
			return true
		}
	}
	for _, m := range reChineseSecretKV.FindAllStringSubmatch(text, 8) {
		if len(m) < 2 {
			continue
		}
		val := m[1]
		if isPlaceholderSecret(val) || looksLikeCodeOrPath(val) {
			continue
		}
		if shannonEntropy(val) >= 2.6 || hasMixedCharClasses(val) {
			return true
		}
	}
	for _, m := range rePasswordKV.FindAllStringSubmatch(text, 8) {
		if len(m) < 2 {
			continue
		}
		val := m[1]
		if isPlaceholderSecret(val) || looksLikeCodeOrPath(val) {
			continue
		}
		return true
	}
	return false
}

var placeholderWords = map[string]bool{
	"password": true, "passwd": true, "pass": true, "pwd": true,
	"secret": true, "token": true, "apikey": true, "api_key": true,
	"changeme": true, "replace_me": true, "placeholder": true, "example": true,
	"sample": true, "dummy": true, "default": true, "undefined": true,
	"null": true, "nil": true, "none": true, "true": true, "false": true,
	"string": true, "required": true, "optional": true, "empty": true,
}

func isPlaceholderSecret(v string) bool {
	low := strings.ToLower(strings.TrimSpace(v))
	if low == "" || placeholderWords[low] {
		return true
	}
	if strings.HasPrefix(low, "your_") || strings.HasPrefix(low, "your-") ||
		strings.HasPrefix(low, "my_") || strings.HasPrefix(low, "test_") ||
		strings.HasPrefix(low, "fake_") || strings.HasPrefix(low, "dummy_") ||
		strings.HasPrefix(low, "example_") || strings.HasPrefix(low, "${") ||
		strings.HasPrefix(low, "<") || strings.HasPrefix(low, "{{") ||
		strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") {
		return true
	}
	// 全由重复的 * / x / • / - 组成的是脱敏/占位串
	uniq := make(map[rune]struct{}, 4)
	for _, r := range low {
		uniq[r] = struct{}{}
	}
	return len(uniq) <= 2
}

func looksLikeCodeOrPath(v string) bool {
	if strings.ContainsAny(v, "()") {
		return true
	}
	// 路径（多段斜杠）且不是 Base64
	if strings.Count(v, "/") >= 2 && !strings.HasSuffix(v, "=") {
		return true
	}
	// 代码属性访问（如 req.Password / config.apiKey）
	if strings.Contains(v, ".") && !strings.ContainsAny(v, "-_+/=0123456789") {
		return true
	}
	return false
}

func shannonEntropy(s string) float64 {
	if len(s) == 0 {
		return 0
	}
	var counts [256]int
	for i := 0; i < len(s); i++ {
		counts[s[i]]++
	}
	n := float64(len(s))
	ent := 0.0
	for _, c := range counts {
		if c == 0 {
			continue
		}
		p := float64(c) / n
		ent -= p * math.Log2(p)
	}
	return ent
}

func hasMixedCharClasses(s string) bool {
	var lower, upper, digit, sym bool
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z':
			lower = true
		case r >= 'A' && r <= 'Z':
			upper = true
		case r >= '0' && r <= '9':
			digit = true
		default:
			sym = true
		}
	}
	classes := 0
	for _, ok := range []bool{lower, upper, digit, sym} {
		if ok {
			classes++
		}
	}
	return classes >= 2 && (digit || sym || (lower && upper))
}

func containsValidJWT(text string) bool {
	for _, m := range reGuardJWT.FindAllStringSubmatch(text, 6) {
		if len(m) < 2 {
			continue
		}
		dot := strings.IndexByte(m[1], '.')
		if dot <= 3 {
			continue
		}
		hdr, err := base64.RawURLEncoding.DecodeString(m[1][:dot])
		if err != nil {
			continue
		}
		if len(hdr) >= 2 && hdr[0] == '{' && strings.Contains(string(hdr), `"`) {
			return true
		}
	}
	return false
}

func containsOTP(text string) bool {
	if reOTPOnly.MatchString(text) {
		return true
	}
	checkDigitMatch := func(sub []int) bool {
		if len(sub) < 4 || sub[2] < 0 {
			return false
		}
		codeStart, codeEnd := sub[2], sub[3]
		if !validAlphaNumEdge(text, codeStart, codeEnd) {
			return false
		}
		// 排除紧接中文日期/时间/单位的数字（如「验证码2026年」「验证码有效期 3600 秒」）。
		if rest := strings.TrimLeft(text[codeEnd:], " "); rest != "" {
			for _, r := range rest {
				if r == '年' || r == '月' || r == '日' || r == '分' || r == '秒' || r == '天' || r == '时' || r == '%' {
					return false
				}
				break
			}
		}
		return true
	}
	for _, loc := range reOTPForward.FindAllStringSubmatchIndex(text, 6) {
		if checkDigitMatch(loc) {
			return true
		}
	}
	for _, loc := range reOTPBackward.FindAllStringSubmatchIndex(text, 6) {
		if checkDigitMatch(loc) {
			return true
		}
	}
	for _, m := range reOTPAlphaContext.FindAllStringSubmatch(text, 6) {
		if len(m) < 2 {
			continue
		}
		hasDigit, hasLetter := false, false
		for _, r := range m[1] {
			if r >= '0' && r <= '9' {
				hasDigit = true
			} else if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				hasLetter = true
			}
		}
		if hasDigit && hasLetter {
			return true
		}
	}
	return false
}

func validAlphaNumEdge(text string, start, end int) bool {
	isAN := func(r rune) bool {
		return (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
	}
	if start > 0 {
		prefix := []rune(text[:start])
		if isAN(prefix[len(prefix)-1]) {
			return false
		}
	}
	if end < len(text) {
		for _, r := range text[end:] {
			if isAN(r) {
				return false
			}
			break
		}
	}
	return true
}

func containsChineseID(text string) bool {
	for _, m := range reIDCard.FindAllStringSubmatch(text, 8) {
		if len(m) < 2 {
			continue
		}
		compact := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(m[1]))
		if validChineseID(compact) {
			return true
		}
	}
	return false
}

func containsChinesePhone(text string) bool {
	low := strings.ToLower(text)
	if !strings.ContainsAny(text, " \t\r\n") && (strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://")) {
		return false
	}
	// 短文本或带手机/电话语义上下文才算敏感，避免误伤大段日志里的 11 位数字。
	if len([]rune(text)) > 240 && strings.Count(text, "\n") > 3 && !rePhoneContext.MatchString(text) {
		return false
	}
	for _, m := range rePhone.FindAllStringSubmatch(text, 8) {
		if len(m) < 2 {
			continue
		}
		raw := m[1]
		// 混用空格和横杠（如 138 1234-5678）不视为合法手机号格式。
		if strings.ContainsRune(raw, ' ') && strings.ContainsRune(raw, '-') {
			continue
		}
		return true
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
		if isDegenerateCardDigits(digits) {
			continue
		}
		beforeCtx, afterCtx := surroundingContext(text, loc[0], loc[1], 36, 16)
		nearPositive := reBankPositive.MatchString(beforeCtx) || reBankPositive.MatchString(afterCtx)
		if !nearPositive {
			if !validBankBINAndLength(digits) || !luhnValid(digits) {
				continue
			}
			if reBankNegative.MatchString(beforeCtx) {
				continue
			}
			// 原始串里直接嵌有连续近期日期（如 20261226）的多半是订单/凭证/流水号，而非银行卡号。
			if reEmbeddedDate.MatchString(raw) {
				continue
			}
		} else if len(digits) < 14 || len(digits) > 19 {
			continue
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
	// 常见银行卡号分段模式：4-4-4-4 / 4-4-4-4-1..3 / 4-4-4-6..7 / 4-6-5 (Amex) / 4-6-4 (Diners) / 6-4-4-4..5 / 6-10..13
	if len(lens) == 4 && lens[0] == 4 && lens[1] == 4 && lens[2] == 4 && lens[3] >= 4 && lens[3] <= 7 {
		return true
	}
	if len(lens) == 5 && lens[0] == 4 && lens[1] == 4 && lens[2] == 4 && lens[3] == 4 && lens[4] >= 1 && lens[4] <= 3 {
		return true
	}
	if len(lens) == 3 && lens[0] == 4 && lens[1] == 6 && (lens[2] == 5 || lens[2] == 4) {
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

// validBankBINAndLength 按 ISO/IEC 7812 卡组织与国内主流商业银行 BIN 前缀及发卡长度精确校验。
func validBankBINAndLength(d string) bool {
	n := len(d)
	if n < 14 || n > 19 {
		return false
	}
	p2, _ := strconv.Atoi(d[:2])
	p3 := d[:3]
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
	case (p3 >= "300" && p3 <= "305") || p2 == 36 || p2 == 38 || p2 == 39:
		// Diners Club：经典 14 位（部分 Discover 联名卡为 16–19 位）
		return n == 14 || (n >= 16 && n <= 19)
	case p4 >= 3528 && p4 <= 3589:
		// JCB：16–19 位
		return n >= 16 && n <= 19
	case p4 == 6011 || p2 == 65 || (p3 >= "644" && p3 <= "649"):
		// Discover：16–19 位
		return n >= 16 && n <= 19
	case p4 == 9551 || p4 == 9552 || p4 == 9553 || p4 == 9555 || p4 == 9556 || p4 == 9558 || p4 == 9559:
		// 国内商业银行老 955xx 借记卡（邮储/浦发/建行/招行/交行/兴业/工行/农行）：16–19 位
		return n >= 16 && n <= 19
	case p4 == 6013 || p4 == 6014 || p4 == 6029 || p4 == 6033 || p4 == 6036 || p4 == 6037 || p4 == 6039 || p4 == 6858:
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
	// GB/T 2260 省级行政区划代码表
	validProvinces = map[string]bool{
		"11": true, "12": true, "13": true, "14": true, "15": true,
		"21": true, "22": true, "23": true,
		"31": true, "32": true, "33": true, "34": true, "35": true, "36": true, "37": true,
		"41": true, "42": true, "43": true, "44": true, "45": true, "46": true,
		"50": true, "51": true, "52": true, "53": true, "54": true,
		"61": true, "62": true, "63": true, "64": true, "65": true,
		"71": true, "81": true, "82": true,
	}
)

func validChineseID(id string) bool {
	if len(id) != 18 || !validProvinces[id[:2]] {
		return false
	}
	year, errY := strconv.Atoi(id[6:10])
	month, errM := strconv.Atoi(id[10:12])
	day, errD := strconv.Atoi(id[12:14])
	if errY != nil || errM != nil || errD != nil || year < 1850 || year > time.Now().Year()+1 {
		return false
	}
	tm := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if tm.Year() != year || int(tm.Month()) != month || tm.Day() != day {
		return false
	}
	return chineseIDValid(id)
}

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
	norm := normalizeGuardText(t)
	if m := rePhoneExact.FindStringSubmatch(norm); len(m) >= 2 {
		digits := stripDigits(m[1])
		if len(digits) == 11 {
			return digits[:3] + "••••" + digits[7:]
		}
	}
	if reIntlPhoneOnly.MatchString(norm) {
		digits := stripDigits(norm)
		if len(digits) >= 8 {
			prefix := "+"
			if idx := strings.IndexAny(norm, " -("); idx > 1 && idx <= 5 {
				prefix = norm[:idx] + " "
			}
			return prefix + "••••" + digits[len(digits)-4:]
		}
	}
	r := []rune(t)
	n := len(r)
	switch {
	case n <= 8:
		return "••••••"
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
