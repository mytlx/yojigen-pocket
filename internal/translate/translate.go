// Package translate 实现翻译：大模型（Claude、OpenAI 兼容接口）、有道智云、百度翻译。
package translate

import (
	"context"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"yojigen-pocket/internal/llm"
	"yojigen-pocket/internal/store"
)

// Language 是一种可选的语言。
type Language struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Languages 是界面上可选的语言。
var Languages = []Language{
	{"auto", "自动检测"}, {"zh", "中文"}, {"zh-TW", "繁体中文"}, {"en", "英语"}, {"ja", "日语"}, {"ko", "韩语"},
	{"fr", "法语"}, {"de", "德语"}, {"es", "西班牙语"}, {"ru", "俄语"}, {"pt", "葡萄牙语"}, {"it", "意大利语"},
}

func languageName(code string) string {
	for _, l := range Languages {
		if l.Code == code {
			return l.Name
		}
	}
	return code
}

// Request 是一次翻译请求。
type Request struct {
	Text     string `json:"text"`
	From     string `json:"from"`
	To       string `json:"to"`
	Provider string `json:"provider,omitempty"` // 指定一个服务；留空按设置里的优先级从上往下试
}

// Result 是翻译结果。
type Result struct {
	Text      string   `json:"text"`
	From      string   `json:"from"`
	To        string   `json:"to"`
	Provider  string   `json:"provider"`
	Phonetic  string   `json:"phonetic,omitempty"`  // 单词的音标（有道）
	Explains  []string `json:"explains,omitempty"`  // 单词释义（有道）
	Phrases   []Phrase `json:"phrases,omitempty"`   // 网络释义和短语（有道）
	SpeakURL  string   `json:"speakUrl,omitempty"`  // 原文发音（有道）
	TSpeakURL string   `json:"tSpeakUrl,omitempty"` // 译文发音（有道）
	TPhonetic string   `json:"tPhonetic,omitempty"` // 译文是英文单词或短语时的音标（来自离线词典）
	Failed    []Failed `json:"failed,omitempty"`    // 排在前面、但这次没成功的服务
}

// Phrase 是一个短语和它的几种译法。
type Phrase struct {
	Key    string   `json:"key"`
	Values []string `json:"values"`
}

// Failed 是一个没成功的服务和原因。
type Failed struct {
	Provider string `json:"provider"`
	Error    string `json:"error"`
}

// Hooks 是翻译过程中的通知，都可以为空。
type Hooks struct {
	// Start 在开始用某个服务时调用。前一个服务失败换下一个时会再调一次，之前收到的片段作废。
	Start func(provider string)
	// Delta 收到一段译文（大模型边生成边给）。
	Delta func(text string)
}

// Names 是传统翻译服务的名字，用在提示里。
var Names = map[string]string{llm.Claude: "Claude", llm.OpenAI: "OpenAI 兼容接口", llm.Gemini: "Gemini", "youdao": "有道智云", "baidu": "百度翻译"}

// LLMConfigFor 根据 AI 模型池条目构造底层 llm.Config。
func LLMConfigFor(p store.AIProvider, keys Keys) llm.Config {
	return llm.Config{
		Provider: p.Kind,
		BaseURL:  p.BaseURL,
		Model:    p.Model,
		APIKey:   keys(store.AIKeyName(p.ID)),
		NoThink:  p.NoThink,
	}
}

// ProviderName 返回翻译服务展示名称（AI 模型池条目用自定义名，传统服务用固定名）。
func ProviderName(ai store.AIConfig, id string) string {
	if p, ok := ai.Find(id); ok {
		return p.Name
	}
	if n := Names[id]; n != "" {
		return n
	}
	return id
}

// Keys 读取保存在凭据管理器里的密钥。
type Keys func(name string) string

// 凭据管理器里的密钥名称。
const (
	KeyClaude       = "translate.claude"
	KeyOpenAI       = "translate.openai"
	KeyYoudaoSecret = "translate.youdao"
	KeyBaidu        = "translate.baidu"
	KeyStudy        = "translate.study" // AI 精读单独的接口
)

// KeyNames 是翻译设置里能填的全部密钥。
var KeyNames = []string{KeyClaude, KeyOpenAI, KeyYoudaoSecret, KeyBaidu, KeyStudy}

// ResolveTarget 处理「自动」目标语言：中文译成英文，其他译成中文。
func ResolveTarget(text, to string) string {
	if to != "" && to != "auto" {
		return to
	}
	if IsMostlyChinese(text) {
		return "en"
	}
	return "zh"
}

// IsMostlyChinese 判断文字是否以汉字为主。
func IsMostlyChinese(text string) bool {
	han, letters := 0, 0
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r):
			han++
			letters++
		case unicode.IsLetter(r):
			letters++
		}
	}
	return letters > 0 && float64(han)/float64(letters) >= 0.3
}

// Configured 报告某个服务的密钥和必填项填好了没有。
func Configured(ai store.AIConfig, cfg store.TranslateConfig, keys Keys, provider string) bool {
	switch provider {
	case "youdao":
		return cfg.YoudaoAppKey != "" && keys(KeyYoudaoSecret) != ""
	case "baidu":
		return cfg.BaiduAppID != "" && keys(KeyBaidu) != ""
	}
	p, ok := ai.Find(provider)
	if !ok {
		return false
	}
	c := LLMConfigFor(p, keys)
	if c.Model == "" {
		return false
	}
	if c.Provider == llm.OpenAI && c.BaseURL == "" {
		return false
	}
	return !llm.NeedsAPIKey(c) || c.APIKey != ""
}

// 一个能用的翻译服务都没有：没填，或者填好的都关着。
var (
	ErrNoService  = errors.New("还没有配置翻译服务：请在「设置 → AI 模型」添加模型，或在「设置 → 翻译」配置有道 / 百度")
	ErrServiceOff = errors.New("配置好的翻译服务都关着：请在「设置 → 翻译」里打开一个，或者在上面直接选一个")
)

// firstWordTimeout 内一个字都没返回，就换下一个服务。
var firstWordTimeout = 25 * time.Second

// Translate 翻译文字。没有指定服务时按优先级从上往下试：没填密钥的跳过，失败的换下一个。
func Translate(ctx context.Context, ai store.AIConfig, cfg store.TranslateConfig, keys Keys, req Request, hooks Hooks) (Result, error) {
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return Result{}, errors.New("没有要翻译的内容")
	}
	if hooks.Start == nil {
		hooks.Start = func(string) {}
	}
	if hooks.Delta == nil {
		hooks.Delta = func(string) {}
	}
	from := req.From
	if from == "" {
		from = "auto"
	}
	base := Result{From: from, To: ResolveTarget(text, req.To)}
	if req.Provider != "" {
		hooks.Start(req.Provider)
		return translateWith(ctx, ai, cfg, keys, req.Provider, text, base, hooks.Delta)
	}

	var order []string
	none := ErrNoService
	for _, s := range cfg.ServiceOrder(ai) {
		if !Configured(ai, cfg, keys, s.ID) {
			continue
		}
		if s.On {
			order = append(order, s.ID)
		} else {
			none = ErrServiceOff
		}
	}
	if len(order) == 0 {
		return base, none
	}
	var failed []Failed
	for i, id := range order {
		hooks.Start(id)
		res, err := tryService(ctx, i < len(order)-1, func(ctx context.Context, delta func(string)) (Result, error) {
			return translateWith(ctx, ai, cfg, keys, id, text, base, delta)
		}, hooks.Delta)
		if err == nil {
			res.Failed = failed
			return res, nil
		}
		if ctx.Err() != nil {
			return res, ctx.Err()
		}
		failed = append(failed, Failed{id, err.Error()})
	}
	if len(failed) == 1 {
		return base, errors.New(failed[0].Error)
	}
	lines := make([]string, len(failed))
	for i, f := range failed {
		lines[i] = ProviderName(ai, f.Provider) + "：" + f.Error
	}
	return base, fmt.Errorf("配置好的服务都没有成功。\n%s", strings.Join(lines, "\n"))
}

// tryService 用一个服务翻译。后面还有别的服务时，等太久没有动静就放弃它。
func tryService(ctx context.Context, hasNext bool, run func(context.Context, func(string)) (Result, error), delta func(string)) (Result, error) {
	if !hasNext {
		return run(ctx, delta)
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var late atomic.Bool
	timer := time.AfterFunc(firstWordTimeout, func() { late.Store(true); cancel() })
	defer timer.Stop()
	res, err := run(ctx, func(s string) { timer.Stop(); delta(s) })
	if err != nil && late.Load() {
		err = errors.New("等了太久没有回应")
	}
	return res, err
}

func translateWith(ctx context.Context, ai store.AIConfig, cfg store.TranslateConfig, keys Keys, provider, text string, res Result, onDelta func(string)) (Result, error) {
	res.Provider = provider
	var err error
	switch provider {
	case "youdao":
		err = youdao(ctx, cfg.YoudaoAppKey, keys(KeyYoudaoSecret), text, res.From, res.To, &res)
	case "baidu":
		err = baidu(ctx, cfg.BaiduAppID, keys(KeyBaidu), text, res.From, res.To, &res)
	default:
		p, ok := ai.Find(provider)
		if !ok {
			err = fmt.Errorf("找不到翻译服务「%s」，请在「设置 → AI 模型」里检查", provider)
		} else {
			res.Text, err = translateLLM(ctx, LLMConfigFor(p, keys), text, res.From, res.To, onDelta)
		}
	}
	if err == nil && strings.TrimSpace(res.Text) == "" {
		err = errors.New("接口没有返回译文")
	}
	return res, err
}

const llmSystem = `你是专业翻译。把用户发来的全部内容翻译成%s。
只输出译文本身：不要解释，不要加引号，不要说"以下是译文"。保留原文的换行、列表和代码格式，代码和专有名词按惯例处理。%s`

func translateLLM(ctx context.Context, cfg llm.Config, text, from, to string, onDelta func(string)) (string, error) {
	hint := ""
	if from != "auto" {
		hint = "原文是" + languageName(from) + "。"
	}
	req := llm.Request{System: fmt.Sprintf(llmSystem, languageName(to), hint), Text: text}
	if cfg.Provider == llm.OpenAI && isQwenMT(cfg.Model) {
		req = llm.Request{Text: text, Extra: map[string]any{"translation_options": map[string]string{"source_lang": qwenLang(from), "target_lang": qwenLang(to)}}}
	}
	out, err := llm.Stream(ctx, cfg, req, onDelta)
	return strings.TrimSpace(out), err
}

// isQwenMT 判断是不是通义的翻译专用模型（qwen-mt-plus、qwen-mt-flash……）。
// 它不接受 system 消息，语言写在 translation_options 里，用英文名称。
func isQwenMT(model string) bool {
	return strings.Contains(strings.ToLower(model), "qwen-mt")
}

func qwenLang(code string) string {
	names := map[string]string{"zh": "Chinese", "zh-TW": "Traditional Chinese", "en": "English", "ja": "Japanese", "ko": "Korean", "fr": "French",
		"de": "German", "es": "Spanish", "ru": "Russian", "pt": "Portuguese", "it": "Italian"}
	if n := names[code]; n != "" {
		return n
	}
	return "auto"
}

// HTTPClient 是有道和百度接口用的客户端（走系统代理）。测试时可替换。
var HTTPClient = llm.HTTPClient

// 接口地址，测试时可替换。
var (
	YoudaoEndpoint = "https://openapi.youdao.com/api"
	BaiduEndpoint  = "https://fanyi-api.baidu.com/api/trans/vip/translate"
)

func youdaoLang(code string) string {
	switch code {
	case "zh":
		return "zh-CHS"
	case "zh-TW":
		return "zh-CHT"
	}
	return code
}

func baiduLang(code string) string {
	switch code {
	case "zh-TW":
		return "cht"
	case "ja":
		return "jp"
	case "ko":
		return "kor"
	case "fr":
		return "fra"
	case "es":
		return "spa"
	}
	return code
}

// youdaoInput 是有道签名里对原文的截断规则：超过 20 个字时取前 10 个、长度、后 10 个。
func youdaoInput(q string) string {
	r := []rune(q)
	if len(r) <= 20 {
		return q
	}
	return string(r[:10]) + strconv.Itoa(len(r)) + string(r[len(r)-10:])
}

// YoudaoSign 计算有道智云 v3 签名。
func YoudaoSign(appKey, q, salt, curtime, secret string) string {
	h := sha256.Sum256([]byte(appKey + youdaoInput(q) + salt + curtime + secret))
	return hex.EncodeToString(h[:])
}

func newSalt() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(1<<40))
	return n.String()
}

func youdao(ctx context.Context, appKey, secret, text, from, to string, res *Result) error {
	if appKey == "" || secret == "" {
		return errors.New("还没有配置有道智云的应用 ID 和密钥：请在「设置 → 翻译」里填写")
	}
	salt := newSalt()
	curtime := strconv.FormatInt(time.Now().Unix(), 10)
	form := url.Values{
		"q": {text}, "from": {youdaoLang(from)}, "to": {youdaoLang(to)}, "appKey": {appKey},
		"salt": {salt}, "sign": {YoudaoSign(appKey, text, salt, curtime, secret)}, "signType": {"v3"}, "curtime": {curtime},
	}
	var body struct {
		ErrorCode   string   `json:"errorCode"`
		Translation []string `json:"translation"`
		Basic       *struct {
			Phonetic   string   `json:"phonetic"`
			UsPhonetic string   `json:"us-phonetic"`
			UkPhonetic string   `json:"uk-phonetic"`
			Explains   []string `json:"explains"`
		} `json:"basic"`
		Web []struct {
			Key   string   `json:"key"`
			Value []string `json:"value"`
		} `json:"web"`
		SpeakURL  string `json:"speakUrl"`
		TSpeakURL string `json:"tSpeakUrl"`
	}
	if err := postForm(ctx, YoudaoEndpoint, form, &body); err != nil {
		return err
	}
	if body.ErrorCode != "0" {
		return fmt.Errorf("有道接口返回错误码 %s（%s）", body.ErrorCode, youdaoError(body.ErrorCode))
	}
	res.Text = strings.Join(body.Translation, "\n")
	res.SpeakURL, res.TSpeakURL = body.SpeakURL, body.TSpeakURL
	if b := body.Basic; b != nil {
		switch {
		case b.UsPhonetic != "" && b.UkPhonetic != "":
			res.Phonetic = "英 /" + b.UkPhonetic + "/  美 /" + b.UsPhonetic + "/"
		case b.Phonetic != "":
			res.Phonetic = "/" + b.Phonetic + "/"
		}
		res.Explains = b.Explains
	}
	for _, w := range body.Web {
		res.Phrases = append(res.Phrases, Phrase{Key: w.Key, Values: w.Value})
	}
	return nil
}

func youdaoError(code string) string {
	switch code {
	case "108":
		return "应用 ID 无效"
	case "202":
		return "签名校验失败，检查密钥"
	case "401":
		return "账户已欠费"
	case "411":
		return "访问频率受限"
	case "113":
		return "原文不能为空"
	}
	return "见有道智云文档"
}

// BaiduSign 计算百度翻译签名。
func BaiduSign(appID, q, salt, key string) string {
	h := md5.Sum([]byte(appID + q + salt + key))
	return hex.EncodeToString(h[:])
}

func baidu(ctx context.Context, appID, key, text, from, to string, res *Result) error {
	if appID == "" || key == "" {
		return errors.New("还没有配置百度翻译的 APP ID 和密钥：请在「设置 → 翻译」里填写")
	}
	salt := newSalt()
	form := url.Values{
		"q": {text}, "from": {baiduLang(from)}, "to": {baiduLang(to)}, "appid": {appID},
		"salt": {salt}, "sign": {BaiduSign(appID, text, salt, key)},
	}
	var body struct {
		ErrorCode   string `json:"error_code"`
		ErrorMsg    string `json:"error_msg"`
		TransResult []struct {
			Dst string `json:"dst"`
		} `json:"trans_result"`
	}
	if err := postForm(ctx, BaiduEndpoint, form, &body); err != nil {
		return err
	}
	if body.ErrorCode != "" && body.ErrorCode != "52000" {
		return fmt.Errorf("百度翻译返回错误 %s：%s", body.ErrorCode, body.ErrorMsg)
	}
	lines := make([]string, len(body.TransResult))
	for i, t := range body.TransResult {
		lines[i] = t.Dst
	}
	res.Text = strings.Join(lines, "\n")
	return nil
}

func postForm(ctx context.Context, endpoint string, form url.Values, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := HTTPClient.Do(req)
	if err != nil {
		return fmt.Errorf("连接失败：%w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("接口返回 %d", resp.StatusCode)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("接口返回的内容无法解析：%w", err)
	}
	return nil
}

// Truncate 限制发给接口的文字长度。
func Truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
