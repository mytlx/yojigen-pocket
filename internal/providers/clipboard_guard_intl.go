package providers

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// 国际银行账号（IBAN）、多国/地区证件（港澳台/美/英/新/日/韩/加/护照）与国际手机号识别校验。

var (
	// ISO 13616 IBAN 候选：2 位国家码 + 2 位校验位 + 分段或连续 BBAN（总长 15–34，末组可能为 1 位如瑞士 CH93 ... 7）。
	reIBANCand = regexp.MustCompile(`(?i)(?:^|[^\dA-Za-z])([A-Z]{2}\d{2}(?:[ -]?[A-Z0-9]{1,5}){2,9})(?:$|[^\dA-Za-z])`)

	// 中国香港身份证（HKID）：1–2 位字母 + 6 位数字 + 可选括号校验位（0–9 或 A）。
	reHKID = regexp.MustCompile(`(?i)(?:^|[^\dA-Za-z])([A-Z]{1,2}\d{6}(?:\([\dA]\)|[\dA]))(?:$|[^\dA-Za-z])`)

	// 中国台湾国民身份证 / 新式外来人口统一证号：1 位地区字母 + [1289] + 8 位数字。
	reTWID = regexp.MustCompile(`(?i)(?:^|[^\dA-Za-z])([A-Z][1289]\d{8})(?:$|[^\dA-Za-z])`)

	// 中国澳门居民身份证（BIR）：1/234567/8 或 1234567(8)，或带澳门上下文的 [157]\d{7}。
	reMOIDFormatted = regexp.MustCompile(`(?:^|[^\dA-Za-z])([157](?:/\d{6}/\d|\d{6}\(\d\)))(?:$|[^\dA-Za-z])`)
	reMOIDPlain     = regexp.MustCompile(`(?:^|[^\dA-Za-z])([157]\d{7})(?:$|[^\dA-Za-z])`)
	reMOIDContext   = regexp.MustCompile(`(?i)(?:澳门|澳門|macau|macao|\bbir\b|居民身份[证證])`)

	// 美国社会安全号（SSN）：标准横杠分隔 AAA-GG-SSSS，或带 SSN 上下文的空格/连续 9 位。
	reUSSSNDashed  = regexp.MustCompile(`(?:^|[^\dA-Za-z-])(\d{3}-\d{2}-\d{4})(?:$|[^\dA-Za-z-])`)
	reUSSSNContext = regexp.MustCompile(`(?i)(?:\bssn\b|social\s+security(?:\s+(?:no\.?|num(?:ber)?))?|社安号|社会安全号)`)
	reUSSSNLoose   = regexp.MustCompile(`(?:^|[^\dA-Za-z])(\d{3}[ -]?\d{2}[ -]?\d{4})(?:$|[^\dA-Za-z])`)
	reIDNegative   = regexp.MustCompile(`(?i)(?:订单|单号|运单|快递|发票|编号|工单|货号|sku|order|invoice|tracking|phone|tel|fax|手机|电话|传真)`)

	// 英国国民保险号（UK NINO）：HMRC 标准格式，排除非法前缀 BG/GB/NK/KN/TN/NT/ZZ。
	reUKNINO = regexp.MustCompile(`(?i)(?:^|[^\dA-Za-z])([A-CEGHJ-PR-TW-Z][A-CEGHJ-NPR-TW-Z][ -]?\d{2}[ -]?\d{2}[ -]?\d{2}[ -]?[A-D])(?:$|[^\dA-Za-z])`)

	// 新加坡 NRIC / FIN（含 2022 起启用的 M 系列）。
	reSGNRIC = regexp.MustCompile(`(?i)(?:^|[^\dA-Za-z])([STFGM]\d{7}[A-Z])(?:$|[^\dA-Za-z])`)

	// 日本个人编号（マイナンバー）：12 位数字（4-4-4 分段或带上下文的连续 12 位），校验 MOD 11。
	reJPMyNumberGrouped = regexp.MustCompile(`(?:^|[^\dA-Za-z-])(\d{4}[ -]\d{4}[ -]\d{4})(?:$|[^\dA-Za-z-])`)
	reJPMyNumberPlain   = regexp.MustCompile(`(?:^|[^\dA-Za-z])(\d{12})(?:$|[^\dA-Za-z])`)
	reJPMyNumberContext = regexp.MustCompile(`(?i)(?:マイナンバー|個人番号|个人编号|my\s*number)`)

	// 韩国居民登录号（RRN）：YYMMDD-[1-8]\d{6}，或带上下文的 13 位连续数字。
	reKRRRNGrouped = regexp.MustCompile(`(?:^|[^\dA-Za-z-])(\d{6}-[1-8]\d{6})(?:$|[^\dA-Za-z-])`)
	reKRRRNPlain   = regexp.MustCompile(`(?:^|[^\dA-Za-z])(\d{6}[1-8]\d{6})(?:$|[^\dA-Za-z])`)
	reKRRRNContext = regexp.MustCompile(`(?i)(?:주민등록번호|주민번호|\brrn\b|韩国身份证|韓國身份證)`)

	// 加拿大社会保险号（SIN）：[1-79] 开头的 9 位 Luhn 合法号码（DDD-DDD-DDD / DDD DDD DDD，或带上下文连续 9 位）。
	reCASINGrouped = regexp.MustCompile(`(?:^|[^\dA-Za-z-])([1-79]\d{2}[ -]\d{3}[ -]\d{3})(?:$|[^\dA-Za-z-])`)
	reCASINPlain   = regexp.MustCompile(`(?:^|[^\dA-Za-z])([1-79]\d{8})(?:$|[^\dA-Za-z])`)
	reCASINContext = regexp.MustCompile(`(?i)(?:\bsin\b|social\s+insurance(?:\s+(?:no\.?|num(?:ber)?))?|社会保险号)`)

	// 护照：ICAO 9303 机读码（MRZ 第一行）或带明确护照上下文的证件号。
	rePassportMRZ     = regexp.MustCompile(`(?:^|[\r\n])P<[A-Z]{3}[A-Z<]{20,40}`)
	rePassportContext = regexp.MustCompile(`(?i)(?:护照(?:号码|号|编号)?|護照(?:號碼|號)?|passport(?:\s*(?:no\.?|num(?:ber)?|#))?|パスポート(?:番号)?|여권(?:번호)?)\s*[:：=#]?\s*([A-Z]{1,2}\d{6,8}|[A-Z0-9]{7,9})(?:$|[^\dA-Za-z])`)

	// 港澳台与国际手机号：
	// 1. 港澳台明确区号（+852 / +853 / +886）与常见本地格式（台湾 09xx-xxx-xxx、日本 070/080/090-xxxx-xxxx、韩国 010-xxxx-xxxx）
	reIntlRegionalPhone = regexp.MustCompile(`(?:^|[^\dA-Za-z])(?:` +
		`(?:\+|00|\(\+)852\)?[ -]?[456789]\d{3}[ -]?\d{4}` +
		`|(?:\+|00|\(\+)853\)?[ -]?6\d{3}[ -]?\d{4}` +
		`|(?:\+|00|\(\+)886\)?[ -]?0?9\d{2}[ -]?\d{3}[ -]?\d{3}` +
		`|09\d{2}[ -]\d{3}[ -]\d{3}` +
		`|(?:\+|00|\(\+)1\)?[ -]?\(?[2-9]\d{2}\)?[ -.]?[2-9]\d{2}[ -.]?\d{4}` +
		`|(?:\+|00|\(\+)44\)?[ -]?0?7\d{2,3}[ -]?\d{3}[ -]?\d{3,4}` +
		`|(?:\+|00|\(\+)81\)?[ -]?0?[789]0[ -]?\d{4}[ -]?\d{4}` +
		`|0[789]0-\d{4}-\d{4}` +
		`|(?:\+|00|\(\+)82\)?[ -]?0?10[ -]?\d{3,4}[ -]?\d{4}` +
		`|010-\d{3,4}-\d{4}` +
		`|(?:\+|00|\(\+)65\)?[ -]?[89]\d{3}[ -]?\d{4}` +
		`)(?:$|[^\dA-Za-z])`)
	reTWPhoneContext = regexp.MustCompile(`(?:^|[^\dA-Za-z])(09\d{8})(?:$|[^\dA-Za-z])`)
	// 2. 通用国际 E.164 带 + 区号格式（覆盖法 +33 6 xx、德、澳、新、马、泰、印、俄、意、西、荷、瑞、阿联酋等）
	reIntlE164Phone = regexp.MustCompile(`(?:^|[^\dA-Za-z+])(\+[1-9]\d{0,2}(?:[ -]?\(\d{1,4}\))?(?:[ -]?\d{1,5}){2,6})(?:$|[^\dA-Za-z])`)
	reIntlPhoneOnly = regexp.MustCompile(`^(?:\+|00|\(\+)[1-9]\d{0,2}\)?(?:[ -.]?\(?\d{1,4}\)?){2,5}$`)
)

// ISO 13616 各国/地区官方 IBAN 长度表（覆盖全部欧洲及主流国际 IBAN 国家）。
var ibanCountryLengths = map[string]int{
	"AD": 24, "AE": 23, "AL": 28, "AT": 20, "AZ": 28,
	"BA": 20, "BE": 16, "BG": 22, "BH": 22, "BR": 29, "BY": 28,
	"CH": 21, "CR": 22, "CY": 28, "CZ": 24,
	"DE": 22, "DK": 18, "DO": 28,
	"EE": 20, "EG": 29, "ES": 24,
	"FI": 18, "FO": 18, "FR": 27,
	"GB": 22, "GE": 22, "GI": 23, "GL": 18, "GR": 27, "GT": 28,
	"HR": 21, "HU": 28,
	"IE": 22, "IL": 23, "IQ": 23, "IS": 26, "IT": 27,
	"JO": 30,
	"KW": 30, "KZ": 20,
	"LB": 28, "LC": 32, "LI": 21, "LT": 20, "LU": 20, "LV": 21, "LY": 25,
	"MC": 27, "MD": 24, "ME": 22, "MK": 19, "MR": 27, "MT": 31, "MU": 30,
	"NL": 18, "NO": 15,
	"PK": 24, "PL": 28, "PS": 29, "PT": 25,
	"QA": 29,
	"RO": 24, "RS": 22, "RU": 33,
	"SA": 24, "SC": 31, "SE": 24, "SI": 19, "SK": 24, "SM": 27, "ST": 25, "SV": 28,
	"TL": 23, "TN": 24, "TR": 26,
	"UA": 29,
	"VA": 22, "VG": 24, "XK": 20,
}

// containsIBAN 检测 ISO 13616 国际银行账号（国家码 + 精确长度 + MOD 97-10 校验）。
func containsIBAN(text string) bool {
	for _, m := range reIBANCand.FindAllStringSubmatch(text, 8) {
		if len(m) < 2 {
			continue
		}
		raw := m[1]
		if strings.ContainsRune(raw, ' ') && strings.ContainsRune(raw, '-') {
			continue
		}
		compact := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(raw))
		if validIBAN(compact) {
			return true
		}
	}
	return false
}

// validIBAN 按 ISO/IEC 7064 MOD 97-10 算法校验 IBAN。
func validIBAN(iban string) bool {
	if len(iban) < 15 || len(iban) > 34 {
		return false
	}
	wantLen, ok := ibanCountryLengths[iban[:2]]
	if !ok || len(iban) != wantLen {
		return false
	}
	// 第 3–4 位必须为数字，且不能是 00 / 01 / 99
	if iban[2] < '0' || iban[2] > '9' || iban[3] < '0' || iban[3] > '9' {
		return false
	}
	rearranged := iban[4:] + iban[:4]
	rem := 0
	for i := 0; i < len(rearranged); i++ {
		c := rearranged[i]
		switch {
		case c >= '0' && c <= '9':
			rem = (rem*10 + int(c-'0')) % 97
		case c >= 'A' && c <= 'Z':
			val := int(c-'A') + 10
			rem = (rem*100 + val) % 97
		default:
			return false
		}
	}
	return rem == 1
}

// containsInternationalID 检测港澳台及欧美日韩新加等主流国家/地区身份证件号与护照号。
func containsInternationalID(text string) bool {
	low := strings.ToLower(text)
	if !strings.ContainsAny(text, " \t\r\n") && (strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://")) {
		return false
	}
	return containsHKID(text) ||
		containsTWID(text) ||
		containsMOID(text) ||
		containsSGNRIC(text) ||
		containsUKNINO(text) ||
		containsUSSSN(text) ||
		containsKRRRN(text) ||
		containsJPMyNumber(text) ||
		containsCASIN(text) ||
		containsPassport(text)
}

func containsHKID(text string) bool {
	for _, m := range reHKID.FindAllStringSubmatch(text, 8) {
		if len(m) >= 2 && validHKID(m[1]) {
			return true
		}
	}
	return false
}

func validHKID(raw string) bool {
	s := strings.ToUpper(strings.NewReplacer("(", "", ")", "").Replace(raw))
	n := len(s)
	if n != 8 && n != 9 {
		return false
	}
	var sum int
	var bodyDigits string
	if n == 8 {
		c1 := s[0]
		if c1 < 'A' || c1 > 'Z' {
			return false
		}
		sum = 36*9 + (int(c1-'A')+10)*8
		bodyDigits = s[1:7]
	} else {
		c1, c2 := s[0], s[1]
		if c1 < 'A' || c1 > 'Z' || c2 < 'A' || c2 > 'Z' {
			return false
		}
		sum = (int(c1-'A')+10)*9 + (int(c2-'A')+10)*8
		bodyDigits = s[2:8]
	}
	for i := 0; i < 6; i++ {
		if bodyDigits[i] < '0' || bodyDigits[i] > '9' {
			return false
		}
		sum += int(bodyDigits[i]-'0') * (7 - i)
	}
	cv := 11 - (sum % 11)
	var want byte
	switch cv {
	case 11:
		want = '0'
	case 10:
		want = 'A'
	default:
		want = byte('0' + cv)
	}
	return s[n-1] == want
}

var twLetterCode = [26]int{
	10, 11, 12, 13, 14, 15, 16, 17, 34, // A-I
	18, 19, 20, 21, 22, 35, // J-O
	23, 24, 25, 26, 27, 28, 29, 32, 30, 31, 33, // P-Z
}

func containsTWID(text string) bool {
	for _, m := range reTWID.FindAllStringSubmatch(text, 8) {
		if len(m) >= 2 && validTWID(m[1]) {
			return true
		}
	}
	return false
}

func validTWID(raw string) bool {
	s := strings.ToUpper(raw)
	if len(s) != 10 || s[0] < 'A' || s[0] > 'Z' {
		return false
	}
	code := twLetterCode[s[0]-'A']
	sum := (code/10)*1 + (code%10)*9
	weights := [...]int{8, 7, 6, 5, 4, 3, 2, 1, 1}
	for i := 0; i < 9; i++ {
		d := s[i+1] - '0'
		if d > 9 {
			return false
		}
		sum += int(d) * weights[i]
	}
	return sum%10 == 0
}

func containsMOID(text string) bool {
	if reMOIDFormatted.MatchString(text) {
		return true
	}
	if reMOIDContext.MatchString(text) && reMOIDPlain.MatchString(text) {
		return true
	}
	return false
}

func containsSGNRIC(text string) bool {
	for _, m := range reSGNRIC.FindAllStringSubmatch(text, 8) {
		if len(m) >= 2 && validSGNRIC(m[1]) {
			return true
		}
	}
	return false
}

func validSGNRIC(raw string) bool {
	s := strings.ToUpper(raw)
	if len(s) != 9 {
		return false
	}
	weights := [...]int{2, 7, 6, 5, 4, 3, 2}
	sum := 0
	for i := 0; i < 7; i++ {
		d := s[i+1] - '0'
		if d > 9 {
			return false
		}
		sum += int(d) * weights[i]
	}
	var table string
	switch s[0] {
	case 'S':
		table = "JZIHGFEDCBA"
	case 'T':
		sum += 4
		table = "JZIHGFEDCBA"
	case 'F':
		table = "XWUTRQPNMLK"
	case 'G':
		sum += 4
		table = "XWUTRQPNMLK"
	case 'M':
		sum += 3
		table = "XWUTRQPNJLK"
	default:
		return false
	}
	return s[8] == table[sum%11]
}

var ukNINOForbidden = map[string]bool{
	"BG": true, "GB": true, "NK": true, "KN": true, "TN": true, "NT": true, "ZZ": true,
}

func containsUKNINO(text string) bool {
	for _, m := range reUKNINO.FindAllStringSubmatch(text, 8) {
		if len(m) < 2 {
			continue
		}
		raw := m[1]
		if strings.ContainsRune(raw, ' ') && strings.ContainsRune(raw, '-') {
			continue
		}
		compact := strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(raw))
		if len(compact) == 9 && !ukNINOForbidden[compact[:2]] {
			return true
		}
	}
	return false
}

func containsUSSSN(text string) bool {
	hasCtx := reUSSSNContext.MatchString(text)
	re := reUSSSNDashed
	if hasCtx {
		re = reUSSSNLoose
	}
	for _, loc := range re.FindAllStringSubmatchIndex(text, 8) {
		if len(loc) < 4 || loc[2] < 0 {
			continue
		}
		if !hasCtx {
			before, _ := surroundingContext(text, loc[2], loc[3], 24, 0)
			if reIDNegative.MatchString(before) {
				continue
			}
		}
		digits := stripDigits(text[loc[2]:loc[3]])
		if validUSSSNDigits(digits) {
			return true
		}
	}
	return false
}

func validUSSSNDigits(d string) bool {
	if len(d) != 9 {
		return false
	}
	area, _ := strconv.Atoi(d[:3])
	group, _ := strconv.Atoi(d[3:5])
	serial, _ := strconv.Atoi(d[5:9])
	if area == 0 || area == 666 || area >= 900 || group == 0 || serial == 0 {
		return false
	}
	return true
}

func containsJPMyNumber(text string) bool {
	hasCtx := reJPMyNumberContext.MatchString(text)
	for _, loc := range reJPMyNumberGrouped.FindAllStringSubmatchIndex(text, 6) {
		if len(loc) < 4 || loc[2] < 0 {
			continue
		}
		raw := text[loc[2]:loc[3]]
		if strings.ContainsRune(raw, ' ') && strings.ContainsRune(raw, '-') {
			continue
		}
		if !hasCtx {
			before, _ := surroundingContext(text, loc[2], loc[3], 24, 0)
			if reIDNegative.MatchString(before) {
				continue
			}
		}
		digits := stripDigits(raw)
		if validJPMyNumber(digits) && !isDegenerateCardDigits(digits) {
			return true
		}
	}
	if hasCtx {
		for _, m := range reJPMyNumberPlain.FindAllStringSubmatch(text, 6) {
			if len(m) >= 2 && validJPMyNumber(m[1]) && !isDegenerateCardDigits(m[1]) {
				return true
			}
		}
	}
	return false
}

func validJPMyNumber(d string) bool {
	if len(d) != 12 {
		return false
	}
	weights := [...]int{6, 5, 4, 3, 2, 7, 6, 5, 4, 3, 2}
	sum := 0
	for i := 0; i < 11; i++ {
		n := d[i] - '0'
		if n > 9 {
			return false
		}
		sum += int(n) * weights[i]
	}
	r := sum % 11
	want := 0
	if r > 1 {
		want = 11 - r
	}
	return int(d[11]-'0') == want
}

func containsKRRRN(text string) bool {
	hasCtx := reKRRRNContext.MatchString(text)
	for _, m := range reKRRRNGrouped.FindAllStringSubmatch(text, 6) {
		if len(m) >= 2 && validKRRRN(stripDigits(m[1]), true, hasCtx) {
			return true
		}
	}
	if hasCtx {
		for _, m := range reKRRRNPlain.FindAllStringSubmatch(text, 6) {
			if len(m) >= 2 && validKRRRN(m[1], false, true) {
				return true
			}
		}
	}
	return false
}

func validKRRRN(d string, hyphenated, hasCtx bool) bool {
	if len(d) != 13 {
		return false
	}
	yy, _ := strconv.Atoi(d[0:2])
	mm, _ := strconv.Atoi(d[2:4])
	dd, _ := strconv.Atoi(d[4:6])
	var century int
	switch d[6] {
	case '1', '2', '5', '6':
		century = 1900
	case '3', '4', '7', '8':
		century = 2000
	default:
		return false
	}
	year := century + yy
	if year > time.Now().Year()+1 {
		return false
	}
	tm := time.Date(year, time.Month(mm), dd, 0, 0, 0, 0, time.UTC)
	if tm.Year() != year || int(tm.Month()) != mm || tm.Day() != dd {
		return false
	}
	// 2020 年 10 月前签发的韩国 RRN 严格满足 MOD 11 校验位；2020 年后新号取消校验位，带横杠或明确上下文时放行。
	weights := [...]int{2, 3, 4, 5, 6, 7, 8, 9, 2, 3, 4, 5}
	sum := 0
	for i := 0; i < 12; i++ {
		sum += int(d[i]-'0') * weights[i]
	}
	want := (11 - (sum % 11)) % 10
	if int(d[12]-'0') == want {
		return true
	}
	return (hyphenated && year >= 2020) || hasCtx
}

func containsCASIN(text string) bool {
	hasCtx := reCASINContext.MatchString(text)
	for _, loc := range reCASINGrouped.FindAllStringSubmatchIndex(text, 6) {
		if len(loc) < 4 || loc[2] < 0 {
			continue
		}
		raw := text[loc[2]:loc[3]]
		if strings.ContainsRune(raw, ' ') && strings.ContainsRune(raw, '-') {
			continue
		}
		if !hasCtx {
			before, _ := surroundingContext(text, loc[2], loc[3], 24, 0)
			if reIDNegative.MatchString(before) {
				continue
			}
		}
		digits := stripDigits(raw)
		if len(digits) == 9 && digits[0] != '0' && digits[0] != '8' && luhnValid(digits) && !isDegenerateCardDigits(digits) {
			return true
		}
	}
	if hasCtx {
		for _, m := range reCASINPlain.FindAllStringSubmatch(text, 6) {
			if len(m) >= 2 && luhnValid(m[1]) && !isDegenerateCardDigits(m[1]) {
				return true
			}
		}
	}
	return false
}

func containsPassport(text string) bool {
	if rePassportMRZ.MatchString(text) {
		return true
	}
	for _, m := range rePassportContext.FindAllStringSubmatch(text, 6) {
		if len(m) < 2 {
			continue
		}
		digits := 0
		for _, r := range m[1] {
			if r >= '0' && r <= '9' {
				digits++
			}
		}
		if digits >= 5 {
			return true
		}
	}
	return false
}

// 常见国际区号集合（用于通用 E.164 带 + / 00 号码校验，避免把普通加号算式当成电话）。
var knownCallingCodes = map[string]bool{
	"1": true, "7": true,
	"20": true, "27": true,
	"30": true, "31": true, "32": true, "33": true, "34": true, "36": true, "39": true,
	"40": true, "41": true, "43": true, "44": true, "45": true, "46": true, "47": true, "48": true, "49": true,
	"51": true, "52": true, "54": true, "55": true, "56": true, "57": true,
	"60": true, "61": true, "62": true, "63": true, "64": true, "65": true, "66": true,
	"81": true, "82": true, "84": true, "86": true,
	"90": true, "91": true, "92": true, "94": true, "95": true, "98": true,
	"351": true, "352": true, "353": true, "358": true, "372": true, "380": true,
	"420": true, "421": true, "852": true, "853": true, "855": true, "880": true, "886": true,
	"966": true, "971": true, "972": true, "974": true,
}

func containsIntlPhoneGuarded(text string) bool {
	low := strings.ToLower(text)
	if !strings.ContainsAny(text, " \t\r\n") && (strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://")) {
		return false
	}
	if len([]rune(text)) > 240 && strings.Count(text, "\n") > 3 && !rePhoneContext.MatchString(text) {
		return false
	}
	return containsInternationalPhone(text)
}

func containsInternationalPhone(text string) bool {
	if reIntlRegionalPhone.MatchString(text) {
		return true
	}
	if rePhoneContext.MatchString(text) && reTWPhoneContext.MatchString(text) {
		return true
	}
	for _, m := range reIntlE164Phone.FindAllStringSubmatch(text, 6) {
		if len(m) < 2 {
			continue
		}
		raw := m[1]
		if strings.HasPrefix(raw, "00") {
			raw = raw[2:]
		} else if strings.HasPrefix(raw, "+") {
			raw = raw[1:]
		}
		digits := stripDigits(raw)
		if len(digits) < 8 || len(digits) > 15 {
			continue
		}
		if hasKnownCallingCode(digits) {
			return true
		}
	}
	return false
}

func hasKnownCallingCode(digits string) bool {
	for _, l := range []int{1, 2, 3} {
		if len(digits) > l+6 && knownCallingCodes[digits[:l]] {
			return true
		}
	}
	return false
}
