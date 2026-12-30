package store

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Appearance 是外观设置。
type Appearance struct {
	Theme       string `json:"theme"`       // system | light | dark
	Accent      string `json:"accent"`      // #rrggbb，或 system 跟随系统
	Material    string `json:"material"`    // glass | clear | hud | none
	Tint        int    `json:"tint"`        // 玻璃上的底色浓度 0-100，越高越清晰
	Width       int    `json:"width"`       // 主窗口宽度
	Rows        int    `json:"rows"`        // 列表可见行数
	Density     string `json:"density"`     // compact | normal | comfortable
	FontSize    int    `json:"fontSize"`    // 基础字号
	ShowSource  bool   `json:"showSource"`  // 结果行显示来源标记
	ShowPreview bool   `json:"showPreview"` // 有内容时显示右侧预览
	ShowMeta    bool   `json:"showMeta"`    // 预览文件时显示属性
}

// Module 是一个功能模块（数据源）的开关和触发方式。
type Module struct {
	Enabled bool `json:"enabled"`
	// Prefix 是这个模块的专属入口，可以写多个，用空格隔开（"cb clip"）。
	Prefix string  `json:"prefix"`
	Global bool    `json:"global"` // 是否参与无前缀的全局搜索
	Weight float64 `json:"weight"`
}

// Prefixes 把 Prefix 拆成一个个前缀。
func (m Module) Prefixes() []string {
	return strings.FieldsFunc(m.Prefix, func(r rune) bool { return r == ' ' || r == '\t' || r == ',' || r == '，' || r == '　' })
}

// WebEntry 是一条网页搜索或网址别名。URL 中的 {q} 会替换成输入内容。
// 停用一条和道具库里停用一样，是把 web:entry:<Key> 放进 Config.Disabled。
type WebEntry struct {
	Key string `json:"key"` // 主关键词，也是这一条的编号
	// Keys 是另外的关键词，和 Key 一样用。
	Keys     []string `json:"keys,omitempty"`
	Title    string   `json:"title"`
	URL      string   `json:"url"`
	Icon     string   `json:"icon,omitempty"`
	Fallback bool     `json:"fallback,omitempty"` // 什么都没找到时列在结果最后
}

// Keywords 返回这一条的全部关键词，主关键词在前。
func (e WebEntry) Keywords() []string {
	out := make([]string, 0, 1+len(e.Keys))
	for _, k := range append([]string{e.Key}, e.Keys...) {
		if k = strings.TrimSpace(k); k != "" && !slices.Contains(out, k) {
			out = append(out, k)
		}
	}
	return out
}

// WebEntryID 是一条网页搜索在道具库和停用列表里的编号。
func WebEntryID(key string) string { return "web:entry:" + key }

// webPreset 是自带的网页搜索。Since 是从哪一版开始带的：老用户升级时只补上新加的，
// 删掉过的不会再冒出来。Off 的默认停用（搜索引擎以外的网站默认不开，用到的自己打开）。
type webPreset struct {
	Since int
	Off   bool
	WebEntry
}

// webPresetVersion 是自带网页搜索的最新一版；加了新的就加一。
const webPresetVersion = 2

var webPresets = []webPreset{
	{1, false, WebEntry{Key: "g", Keys: []string{"google"}, Title: "Google", URL: "https://www.google.com/search?q={q}", Icon: "svg:search", Fallback: true}},
	{1, false, WebEntry{Key: "bd", Keys: []string{"baidu"}, Title: "百度", URL: "https://www.baidu.com/s?wd={q}", Icon: "svg:search", Fallback: true}},
	{1, false, WebEntry{Key: "bing", Title: "必应", URL: "https://www.bing.com/search?q={q}", Icon: "svg:search"}},
	{1, true, WebEntry{Key: "gh", Keys: []string{"github"}, Title: "GitHub", URL: "https://github.com/search?q={q}", Icon: "svg:code"}},
	{1, true, WebEntry{Key: "zh", Keys: []string{"zhihu"}, Title: "知乎", URL: "https://www.zhihu.com/search?q={q}", Icon: "svg:globe"}},
	{1, true, WebEntry{Key: "bili", Title: "哔哩哔哩", URL: "https://search.bilibili.com/all?keyword={q}", Icon: "svg:globe"}},
	{2, false, WebEntry{Key: "ddg", Title: "DuckDuckGo", URL: "https://duckduckgo.com/?q={q}", Icon: "svg:search"}},
	{2, true, WebEntry{Key: "so", Keys: []string{"stackoverflow"}, Title: "Stack Overflow", URL: "https://stackoverflow.com/search?q={q}", Icon: "svg:code"}},
	{2, true, WebEntry{Key: "mdn", Title: "MDN", URL: "https://developer.mozilla.org/zh-CN/search?q={q}", Icon: "svg:code"}},
	{2, true, WebEntry{Key: "npm", Title: "npm", URL: "https://www.npmjs.com/search?q={q}", Icon: "svg:code"}},
	{2, true, WebEntry{Key: "pypi", Title: "PyPI", URL: "https://pypi.org/search/?q={q}", Icon: "svg:code"}},
	{2, true, WebEntry{Key: "gopkg", Title: "Go 包", URL: "https://pkg.go.dev/search?q={q}", Icon: "svg:code"}},
	{2, true, WebEntry{Key: "crates", Title: "crates.io", URL: "https://crates.io/search?q={q}", Icon: "svg:code"}},
	{2, true, WebEntry{Key: "mvn", Keys: []string{"maven"}, Title: "Maven 仓库", URL: "https://mvnrepository.com/search?q={q}", Icon: "svg:code"}},
	{2, true, WebEntry{Key: "docker", Title: "Docker Hub", URL: "https://hub.docker.com/search?q={q}", Icon: "svg:code"}},
	{2, true, WebEntry{Key: "devdocs", Title: "DevDocs", URL: "https://devdocs.io/#q={q}", Icon: "svg:code"}},
	{2, true, WebEntry{Key: "caniuse", Title: "Can I use", URL: "https://caniuse.com/?search={q}", Icon: "svg:code"}},
	{2, true, WebEntry{Key: "juejin", Title: "掘金", URL: "https://juejin.cn/search?query={q}", Icon: "svg:globe"}},
	{2, true, WebEntry{Key: "csdn", Title: "CSDN", URL: "https://so.csdn.net/so/search?q={q}", Icon: "svg:globe"}},
	{2, true, WebEntry{Key: "gitee", Title: "Gitee", URL: "https://search.gitee.com/?q={q}", Icon: "svg:code"}},
	{2, true, WebEntry{Key: "wiki", Title: "维基百科", URL: "https://zh.wikipedia.org/w/index.php?search={q}", Icon: "svg:globe"}},
	{2, true, WebEntry{Key: "yt", Keys: []string{"youtube"}, Title: "YouTube", URL: "https://www.youtube.com/results?search_query={q}", Icon: "svg:globe"}},
}

// addWebPresets 补上 after 这一版以后才带的网页搜索：关键词已经有人用了的跳过，默认停用的放进停用列表。
func (c *Config) addWebPresets(after int) {
	used := map[string]bool{}
	for _, e := range c.Web {
		for _, k := range e.Keywords() {
			used[strings.ToLower(k)] = true
		}
	}
	free := func(keys []string) []string {
		return slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return used[strings.ToLower(k)] })
	}
	for _, p := range webPresets {
		if p.Since <= after {
			// 早先就带的：还是原样的那条（关键词和网址都没改过），补上后来加的别名，比如 g 补上 google。
			if after < webPresetVersion {
				if i := slices.IndexFunc(c.Web, func(e WebEntry) bool { return e.Key == p.Key && e.URL == p.URL && len(e.Keys) == 0 }); i >= 0 {
					c.Web[i].Keys = free(p.Keys)
					for _, k := range c.Web[i].Keys {
						used[strings.ToLower(k)] = true
					}
				}
			}
			continue
		}
		if used[strings.ToLower(p.Key)] {
			continue
		}
		e := p.WebEntry
		e.Keys = free(e.Keys)
		c.Web = append(c.Web, e)
		for _, k := range e.Keywords() {
			used[strings.ToLower(k)] = true
		}
		if p.Off && !slices.Contains(c.Disabled, WebEntryID(e.Key)) {
			c.Disabled = append(c.Disabled, WebEntryID(e.Key))
		}
	}
	c.WebPresets = webPresetVersion
}

// ClipboardConfig 是剪贴板历史设置。
type ClipboardConfig struct {
	MaxItems       int      `json:"maxItems"`
	MaxDays        int      `json:"maxDays"`
	Images         bool     `json:"images"`
	IgnoreApps     []string `json:"ignoreApps"`           // 这些应用复制的内容不记录
	Paused         bool     `json:"paused,omitempty"`     // 手动暂停记录
	MaskSensitive  bool     `json:"maskSensitive"`        // 命中敏感规则时默认打码显示
	MaskRules      []string `json:"maskRules"`            // 启用的敏感规则 ID
	WindowMode     string   `json:"windowMode,omitempty"`  // panel（默认，主窗口）| drawer-right | drawer-left | caret
	ClickAction    string   `json:"clickAction,omitempty"` // double（默认，单击选中双击粘贴）| single（单击直接粘贴）
	HideAfterPaste bool     `json:"hideAfterPaste"`        // 粘贴后自动隐藏（默认 true）
	DrawerWidth    int      `json:"drawerWidth,omitempty"` // 贴边抽屉宽度（280~640，默认 360）
	CaretWidth     int      `json:"caretWidth,omitempty"`  // 光标浮窗宽度（280~720，默认 360）
	CaretHeight    int      `json:"caretHeight,omitempty"` // 光标浮窗高度（300~900，默认 460）
}

// SnippetsConfig 是文本片段窗口与交互设置。
type SnippetsConfig struct {
	WindowMode     string `json:"windowMode,omitempty"`  // panel（默认，主窗口）| drawer-right | drawer-left | caret
	ClickAction    string `json:"clickAction,omitempty"` // double（默认，单击选中双击粘贴）| single（单击直接粘贴）
	HideAfterPaste bool   `json:"hideAfterPaste"`        // 粘贴后自动隐藏（默认 true）
	DrawerWidth    int    `json:"drawerWidth,omitempty"` // 贴边抽屉宽度（280~640，默认 360）
	CaretWidth     int    `json:"caretWidth,omitempty"`  // 光标浮窗宽度（280~720，默认 360）
	CaretHeight    int    `json:"caretHeight,omitempty"` // 光标浮窗高度（300~900，默认 460）
}

// DefaultMaskRules 返回默认启用的全部敏感内容识别规则。
func DefaultMaskRules() []string {
	return []string{"api_key", "jwt", "otp", "bank_card", "id_card", "phone"}
}

// FilesConfig 是文件搜索设置。
type FilesConfig struct {
	Roots          []string `json:"roots"`          // 内置索引扫描的目录
	EverythingPath string   `json:"everythingPath"` // Windows：es.exe 路径，留空自动查找
	FindPreview    bool     `json:"findPreview"`    // 高级搜索：显示预览区
	FindMeta       bool     `json:"findMeta"`       // 高级搜索：显示属性区
	FindScope      string   `json:"findScope"`      // 高级搜索的范围：home | all（macOS）
}

// Keys 是窗口内的快捷键（accelerator 写法，CmdOrCtrl 表示 macOS 的 ⌘、其他系统的 Ctrl）。
type Keys struct {
	Detach string `json:"detach"` // 把功能页分离成独立窗口
}

// PluginsConfig 是扩展商店与在线更新源设置。
type PluginsConfig struct {
	RegistryURL string `json:"registryUrl"` // 留空时使用内置官方扩展索引地址
	MirrorURL   string `json:"mirrorUrl"`   // 可选 GitHub 下载加速镜像前缀，支持 {url} 占位符
}

// UpdateConfig 是主程序版本更新设置。
type UpdateConfig struct {
	AutoCheck     bool   `json:"autoCheck"`     // 启动后及定期自动检查新版本（默认开启）
	IntervalHours int    `json:"intervalHours"` // 自动检查间隔小时数：6 | 24 | 72 | 168（默认 24）
	AutoDownload  bool   `json:"autoDownload"`  // 后台自动下载并安装更新，下次启动时生效
	Channel       string `json:"channel"`       // 更新通道：stable | beta（默认 stable）
}

// LLMConfig 是一个大模型接口的设置。密钥不写在这里，存在系统的凭据管理器里。
type LLMConfig struct {
	BaseURL string `json:"baseUrl,omitempty"`
	Model   string `json:"model"`
	NoThink bool   `json:"noThink,omitempty"` // OpenAI 兼容接口关闭思考模式（如 Ollama Qwen3）
}

// TranslateConfig 是翻译设置。
type TranslateConfig struct {
	Provider     string             `json:"provider"` // 旧版只能选一个服务；现在总等于 Services 的第一个
	Services     []TranslateService `json:"services"` // 按优先级排好，从上往下试
	From         string             `json:"from"`
	To           string             `json:"to"`
	Voice        string             `json:"voice"` // 已不用：发音有了自己的设置（Speech）
	AutoSpeak    bool               `json:"autoSpeak"`
	DictFirst    bool               `json:"dictFirst"` // 离线词典查到的词不自动联网翻译
	AutoRun      string             `json:"autoRun"`   // 句子和词典里没有的词什么时候自动翻译：pause（粘贴时、输入停顿后）| paste（只在粘贴时）| off
	Study        StudyConfig        `json:"study"`
	Claude       LLMConfig          `json:"claude"`
	OpenAI       LLMConfig          `json:"openai"`
	YoudaoAppKey string             `json:"youdaoAppKey,omitempty"`
	BaiduAppID   string             `json:"baiduAppId,omitempty"`
}

// TranslateService 是优先级列表里的一项。没有填密钥的会自动跳过，不用专门关掉。
// 关掉的只是不参与自动选择，它的接口仍然可以给 AI 精读用。
type TranslateService struct {
	ID string `json:"id"` // claude | openai | youdao | baidu
	On bool   `json:"on"`
}

// AIConfig 是统一的 AI 模型池配置，供翻译、AI 精读、文字识别等所有 AI 功能共用。
type AIConfig struct {
	Providers []AIProvider `json:"providers"`
	Migrated  bool         `json:"migrated,omitempty"`
}

// AIProvider 是一个扁平的可调用 AI 模型条目。API 密钥保存在系统凭据管理器里，键名为 AIKeyName(ID)。
type AIProvider struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"` // openai | claude | gemini
	BaseURL string `json:"baseUrl,omitempty"`
	Model   string `json:"model"`
	Vision  bool   `json:"vision,omitempty"`
	NoThink bool   `json:"noThink,omitempty"`
}

// AIKeyName 返回指定 AI 模型条目在系统凭据管理器中的键名。
func AIKeyName(id string) string {
	return "ai." + id
}

// Find 按 ID 查找 AI 模型条目。
func (a AIConfig) Find(id string) (AIProvider, bool) {
	for _, p := range a.Providers {
		if p.ID == id {
			return p, true
		}
	}
	return AIProvider{}, false
}

// StudyConfig 是 AI 精读的设置。Providers 为空时自动按 AI 模型池顺序挑选可用对话模型。
type StudyConfig struct {
	Providers []string `json:"providers,omitempty"` // 指定的 AI 模型 ID 列表（按优先级）
	Provider  string   `json:"provider,omitempty"`  // 旧配置字段，仅用于首次迁移
	Model     string   `json:"model,omitempty"`     // 旧配置字段，仅用于首次迁移
	Own       StudyAPI `json:"own"`                 // 旧配置字段，仅用于首次迁移
}

// StudyAPI 是 AI 精读单独的接口，密钥也单独存（translate.study）。
type StudyAPI struct {
	Kind string `json:"kind"` // openai（OpenAI 兼容）| claude
	LLMConfig
}

// traditionalTranslateServices 是传统非 AI 翻译服务。
var traditionalTranslateServices = []string{"youdao", "baidu"}

// ServiceOrder 返回整理好的翻译服务优先级：保留有效的 AI 模型池条目与传统服务（有道、百度），
// 去掉重复与已不存在的项，并确保传统服务始终存在于列表末尾。
func (t TranslateConfig) ServiceOrder(ai AIConfig) []TranslateService {
	list := t.Services
	if len(list) == 0 && t.Provider != "" {
		list = []TranslateService{{ID: t.Provider, On: true}}
	}
	valid := func(id string) bool {
		if slices.Contains(traditionalTranslateServices, id) {
			return true
		}
		if _, ok := ai.Find(id); ok {
			return true
		}
		// 迁移前暂保留旧的 claude / openai 顺序，交给 migrateAIConfig 映射。
		if !ai.Migrated && (id == "claude" || id == "openai") {
			return true
		}
		return false
	}
	out := make([]TranslateService, 0, len(list)+len(traditionalTranslateServices))
	for _, s := range list {
		if !valid(s.ID) || slices.ContainsFunc(out, func(o TranslateService) bool { return o.ID == s.ID }) {
			continue
		}
		out = append(out, s)
	}
	for _, id := range traditionalTranslateServices {
		if !slices.ContainsFunc(out, func(o TranslateService) bool { return o.ID == id }) {
			out = append(out, TranslateService{ID: id, On: true})
		}
	}
	return out
}

// SpeechConfig 是发音设置，和翻译用哪个服务无关。
type SpeechConfig struct {
	Word     string    `json:"word"`     // 单个英文单词：youdao | google | sentence（和句子用同一个引擎）
	Sentence string    `json:"sentence"` // 句子和长文本：edge | system | openai | kokoro
	Accent   string    `json:"accent"`   // 英语口音：us | uk
	Rate     int       `json:"rate"`     // 语速增减的百分比，-50 到 100
	Edge     EdgeTTS   `json:"edge"`
	OpenAI   SpeechAPI `json:"openai"` // OpenAI 兼容的语音接口（/audio/speech）
	Kokoro   SpeechAPI `json:"kokoro"` // 本地部署的 Kokoro（Kokoro-FastAPI 也是 OpenAI 兼容接口）
}

// EdgeTTS 是微软 Edge 在线语音的设置。
type EdgeTTS struct {
	Voices map[string]string `json:"voices"` // 语言 → 音色，例如 zh → zh-CN-XiaoxiaoNeural
	// Mode 决定怎么连：auto 先用内置实现，失败了再试外部命令；builtin 只用内置；command 只用外部命令。
	Mode       string `json:"mode"`
	Command    string `json:"command"`    // 外部命令，默认 edge-tts（pip install edge-tts）
	ProfileURL string `json:"profileUrl"` // 连接参数的在线更新地址（JSON）
}

// SpeechAPI 是一个 OpenAI 兼容的语音合成接口。
type SpeechAPI struct {
	BaseURL string `json:"baseUrl"`
	Model   string `json:"model"`
	Voice   string `json:"voice"`
}

// DefaultEdgeVoices 是各语言默认的 Edge 音色。
func DefaultEdgeVoices() map[string]string {
	return map[string]string{
		"zh": "zh-CN-XiaoxiaoNeural", "en": "en-US-AvaMultilingualNeural", "ja": "ja-JP-NanamiNeural", "ko": "ko-KR-SunHiNeural",
		"fr": "fr-FR-DeniseNeural", "de": "de-DE-KatjaNeural", "es": "es-ES-ElviraNeural", "ru": "ru-RU-SvetlanaNeural",
	}
}

// OCRConfig 是截图识别设置。
type OCRConfig struct {
	Engines  []string `json:"engines,omitempty"` // 按优先级排列的识别引擎：system 或 AI 模型 ID
	Engine   string   `json:"engine,omitempty"`  // 旧配置字段，仅用于首次迁移
	Language string   `json:"language"`          // 系统识别的语言：zh（中文+英文）| en | ja | ko
	// Capture 是截图的方式：builtin（自己的框选界面）| system（系统自带的）；空的时候 Windows 用自己的，macOS 用系统的。
	Capture string `json:"capture,omitempty"`
	// CaptureInstant 松开鼠标就完成，不用再按回车确认。
	CaptureInstant bool `json:"captureInstant,omitempty"`
}

// EffectiveEngines 返回整理后的识别引擎优先级（去重、过滤失效 ID）；为空时默认 ["system"]。
func (o OCRConfig) EffectiveEngines(ai AIConfig) []string {
	var out []string
	for _, id := range o.Engines {
		id = strings.TrimSpace(id)
		if id == "" || slices.Contains(out, id) {
			continue
		}
		if id == "system" {
			out = append(out, id)
			continue
		}
		if _, ok := ai.Find(id); ok {
			out = append(out, id)
		}
	}
	if len(out) == 0 {
		return []string{"system"}
	}
	return out
}

// SelectionConfig 是「带入选中的文字」设置。
type SelectionConfig struct {
	// off：关闭；accessibility：只通过辅助功能（macOS）或 UI 自动化（Windows）读取，不按键也不动剪贴板；
	// auto：读取不到时模拟一次复制，读完恢复剪贴板（Windows 的终端里从不模拟）。
	Mode string `json:"mode"`
}

// ReaderConfig 是摸鱼阅读设置。
type ReaderConfig struct {
	BossKey        string  `json:"bossKey"` // 一键隐藏/显示阅读窗口
	PrevKey        string  `json:"prevKey"` // 全局上一页
	NextKey        string  `json:"nextKey"` // 全局下一页
	FontSize       int     `json:"fontSize"`
	LineHeight     float64 `json:"lineHeight"`
	Theme          string  `json:"theme"`          // auto | paper | green | dark
	StealthOpacity int     `json:"stealthOpacity"` // 摸鱼窗口鼠标移开后的文字可见度 5-100
	StealthLines   int     `json:"stealthLines"`   // 摸鱼窗口显示的行数
	AutoPageSecs   int     `json:"autoPageSecs"`   // 自动翻页间隔，0 为关闭
}

// DefaultPinThickness 是窗口置顶边框的默认粗细（100% 缩放时的像素）。
const DefaultPinThickness = 2

// PinConfig 是窗口置顶（Windows）的设置：按快捷键把前台窗口固定在最上面，四周画一圈边框提示。
type PinConfig struct {
	Hotkey    string   `json:"hotkey"`    // 置顶/取消置顶前台窗口，空表示不用快捷键
	Border    bool     `json:"border"`    // 在置顶的窗口四周画边框
	Color     string   `json:"color"`     // 边框颜色 #RRGGBB，空表示跟随系统的强调色
	Thickness int      `json:"thickness"` // 边框粗细（100% 缩放时的像素）
	Opacity   int      `json:"opacity"`   // 边框不透明度 10–100
	Rounded   bool     `json:"rounded"`   // Windows 11 上边框跟着窗口画成圆角
	Sound     bool     `json:"sound"`     // 置顶、取消置顶时响一声
	Exclude   []string `json:"exclude"`   // 不置顶的程序（进程名，例如 game.exe）
}

// ProxyConfig 是网络代理设置：off 关闭（直连）、system 使用系统代理、manual 自定义代理。
type ProxyConfig struct {
	Mode     string `json:"mode"`               // off | system | manual
	Scheme   string `json:"scheme,omitempty"`   // http | socks5
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

// AppBlockRule 描述某个程序在前台时的快捷键屏蔽规则。
type AppBlockRule struct {
	App     string   `json:"app"`               // 程序名（macOS）或进程名（Windows）
	Mode    string   `json:"mode,omitempty"`    // all（屏蔽全部）| only（仅屏蔽选中）| except（仅保留选中）
	Hotkeys []string `json:"hotkeys,omitempty"` // 快捷键 ID 列表
}

// Config 是 config.json 的完整结构。
type Config struct {
	DiagnosticLogging bool   `json:"diagnosticLogging"` // 日志保存到文件
	DebugLogging      bool   `json:"debugLogging"`      // 额外记录调试信息
	Hotkey            string `json:"hotkey"`
	// HotkeysOff 为真时一个全局快捷键都不注册（唤出、直达、老板键……），从托盘图标打开。
	HotkeysOff bool `json:"hotkeysOff,omitempty"`
	// WinKeyHook 为真时（仅 Windows）启用低级键盘钩子 WH_KEYBOARD_LL，用于接管 Win+V 等系统占用热键、
	// 直接录制 Win 组合键，以及在按键测试中回显 Win / PrtSc。默认关闭，可热开关。
	WinKeyHook bool `json:"winKeyHook,omitempty"`
	// BlockApps 是旧版全量屏蔽列表；读取时自动迁移进 BlockRules 并清空。
	BlockApps []string `json:"blockApps,omitempty"`
	// BlockRules 是按程序细粒度屏蔽/保留快捷键的规则。
	BlockRules      []AppBlockRule    `json:"blockRules,omitempty"`
	Proxy           ProxyConfig       `json:"proxy"`
	HideOnBlur      bool              `json:"hideOnBlur"`
	RememberSeconds int               `json:"rememberSeconds"` // 再次唤出时保留上次输入的秒数
	AutoFillSeconds int               `json:"autoFillSeconds"` // 唤出时自动填入 N 秒内复制的文本，0 为关闭
	MaxResults      int               `json:"maxResults"`
	HalfLifeDays    float64           `json:"halfLifeDays"` // 使用记录的半衰期
	HomeSort        string            `json:"homeSort"`     // 首页排序：frecency（默认，常用：频次+近期加权）| recent（最近使用）
	Editor          string            `json:"editor"`       // 打开脚本用的编辑器命令，留空用系统默认
	Appearance      Appearance        `json:"appearance"`
	Modules         map[string]Module `json:"modules"`
	Web             []WebEntry        `json:"web"`
	// WebPresets 记着自带的网页搜索补到了哪一版。
	WebPresets int               `json:"webPresets,omitempty"`
	Hotkeys    map[string]string `json:"hotkeys"`  // 命令 ID → 直达热键
	Disabled   []string          `json:"disabled"` // 隐藏的命令 ID
	// Keywords 是用户自己定的关键词：命令 ID → 关键词列表，代替这一项自带的。没有的项用自带的。
	Keywords        map[string][]string `json:"keywords,omitempty"`
	Clipboard       ClipboardConfig     `json:"clipboard"`
	Snippets        SnippetsConfig      `json:"snippets"`
	Files           FilesConfig         `json:"files"`
	Interpreters    map[string]string   `json:"interpreters"` // 扩展名 → 解释器
	URIAllowlist    []string            `json:"uriAllowlist"` // 允许通过 URI 直接执行的命令 ID
	Keys            Keys                `json:"keys"`
	Plugins         PluginsConfig       `json:"plugins"`
	Update          UpdateConfig        `json:"update"`
	DisabledPlugins []string            `json:"disabledPlugins"` // 停用的扩展：不加载、不占快捷键、窗口和后端进程都关掉
	DetachOnHotkey  map[string]bool     `json:"detachOnHotkey"`  // 这些命令按直达热键时直接以独立窗口打开
	HotkeyInput     map[string]string   `json:"hotkeyInput"`     // 这些命令按直达热键时带入的内容：selection（默认）| clipboard | both | none
	AI              AIConfig            `json:"ai"`
	Translate       TranslateConfig     `json:"translate"`
	Speech          SpeechConfig        `json:"speech"`
	OCR             OCRConfig           `json:"ocr"`
	Reader          ReaderConfig        `json:"reader"`
	Selection       SelectionConfig     `json:"selection"`
	Pin             PinConfig           `json:"pin"`
	PanelPosition   string              `json:"panelPosition"` // remember：记住拖动后的位置；center：每次在鼠标所在屏幕居中
}

// DefaultClaudeModel 是翻译和识别默认使用的 Claude 模型。
const DefaultClaudeModel = "claude-opus-5-5"

// DefaultHotkey 是默认的唤出热键。
const DefaultHotkey = "Alt+Space"

// DefaultModules 是各模块的默认配置。
func DefaultModules() map[string]Module {
	return map[string]Module{
		"apps":      {Enabled: true, Global: true, Weight: 1},
		"scripts":   {Enabled: true, Global: true, Weight: 1},
		"plugins":   {Enabled: true, Global: true, Weight: 1},
		"system":    {Enabled: true, Global: true, Weight: 1},
		"self":      {Enabled: true, Global: true, Weight: 1, Prefix: "pocket"},
		"calc":      {Enabled: true, Global: true, Weight: 1, Prefix: "="},
		"tools":     {Enabled: true, Global: true, Weight: 0.95},
		"snippets":      {Enabled: true, Global: true, Weight: 0.9, Prefix: "sn"},
		"clipboard":     {Enabled: true, Global: false, Weight: 1, Prefix: "cb"},
		"knowledge":     {Enabled: true, Global: false, Weight: 1, Prefix: "? ？"},
		"ports":         {Enabled: true, Global: false, Weight: 1, Prefix: "port dk"},
		"files":         {Enabled: true, Global: true, Weight: 0.7, Prefix: "f"},
		"paths":         {Enabled: true, Global: true, Weight: 1},
		"shell":         {Enabled: true, Global: false, Weight: 1, Prefix: ">"},
		"features":      {Enabled: true, Global: true, Weight: 1.05},
		"windows":       {Enabled: true, Global: true, Weight: 1.1},
		"web":           {Enabled: true, Global: true, Weight: 0.5, Prefix: ""},
		"plugin-search": {Enabled: true, Global: true, Weight: 1},
		"wintools":      {Enabled: true, Global: true, Weight: 1},
	}
}

// DefaultConfig 返回默认配置。
func DefaultConfig() *Config {
	ignore := []string{"1Password", "KeePassXC", "Bitwarden", "LastPass", "Keychain Access", "钥匙串访问"}
	if runtime.GOOS == "windows" {
		ignore = []string{"1Password.exe", "KeePassXC.exe", "Bitwarden.exe", "LastPass.exe"}
	}
	c := &Config{
		Hotkey:          DefaultHotkey,
		Proxy:           ProxyConfig{Mode: "system", Scheme: "http"},
		HideOnBlur:      true,
		RememberSeconds: 3,
		AutoFillSeconds: 0,
		MaxResults:      50,
		HalfLifeDays:    14,
		HomeSort:        "frecency",
		Appearance: Appearance{
			Theme:       "system",
			Accent:      "#2f6bff",
			Material:    "glass",
			Tint:        55,
			Width:       760,
			Rows:        8,
			Density:     "normal",
			FontSize:    14,
			ShowSource:  true,
			ShowPreview: true,
			ShowMeta:    true,
		},
		Modules:         DefaultModules(),
		Hotkeys:         map[string]string{},
		Disabled:        []string{},
		Clipboard:       ClipboardConfig{MaxItems: 1000, MaxDays: 30, Images: true, IgnoreApps: ignore, MaskSensitive: true, MaskRules: DefaultMaskRules(), WindowMode: "panel", ClickAction: "double", HideAfterPaste: true, DrawerWidth: 360, CaretWidth: 360, CaretHeight: 460},
		Snippets:        SnippetsConfig{WindowMode: "panel", ClickAction: "double", HideAfterPaste: true, DrawerWidth: 360, CaretWidth: 360, CaretHeight: 460},
		Files:           FilesConfig{Roots: []string{"~/Desktop", "~/Documents", "~/Downloads"}, FindPreview: true, FindMeta: true, FindScope: "home"},
		Interpreters:    map[string]string{},
		URIAllowlist:    []string{},
		Keys:            Keys{Detach: "CmdOrCtrl+D"},
		Update:          UpdateConfig{AutoCheck: true, IntervalHours: 24, AutoDownload: false, Channel: "stable"},
		DisabledPlugins: []string{},
		DetachOnHotkey:  map[string]bool{},
		HotkeyInput:     map[string]string{},
		AI:              AIConfig{Providers: []AIProvider{}},
		Speech: SpeechConfig{
			Word: "youdao", Sentence: "edge", Accent: "us",
			Edge:   EdgeTTS{Mode: "auto", Command: "edge-tts", Voices: DefaultEdgeVoices()},
			OpenAI: SpeechAPI{BaseURL: "https://api.openai.com/v1", Model: "gpt-4o-mini-tts", Voice: "alloy"},
			Kokoro: SpeechAPI{BaseURL: "http://127.0.0.1:8880/v1", Model: "kokoro", Voice: "af_heart"},
		},
		Translate: TranslateConfig{
			// Services 不在这里给默认值：读旧配置时要靠它是空的，才知道去看 Provider。
			Provider: "claude", From: "auto", To: "auto", Voice: "system", DictFirst: true, AutoRun: "pause",
			Study:  StudyConfig{Provider: "auto", Own: StudyAPI{Kind: "openai"}},
			Claude: LLMConfig{Model: DefaultClaudeModel},
			OpenAI: LLMConfig{BaseURL: "https://api.openai.com/v1"},
		},
		OCR:           OCRConfig{Engine: "system", Language: "zh"},
		Selection:     SelectionConfig{Mode: "auto"},
		PanelPosition: "remember",
		Reader: ReaderConfig{
			BossKey: "Alt+Shift+M", FontSize: 17, LineHeight: 1.85, Theme: "auto",
			StealthOpacity: 18, StealthLines: 2,
		},
		Pin: PinConfig{Hotkey: "Ctrl+Win+T", Border: true, Thickness: DefaultPinThickness, Opacity: 100, Rounded: true, Sound: true, Exclude: []string{}},
	}
	c.addWebPresets(0)
	return c
}

// BossCommand 是「隐藏/显示阅读器」这个命令。它的快捷键就是老板键，只存 Reader.BossKey 一份。
const BossCommand = "features:reader-boss"

// HotkeyOf 返回给一项绑的直达快捷键。
func (c *Config) HotkeyOf(id string) string {
	if id == BossCommand {
		return c.Reader.BossKey
	}
	return c.Hotkeys[id]
}

// DropOldBossKey 去掉以前在道具库里给「隐藏/显示阅读器」另外绑的那个快捷键。
func (c *Config) DropOldBossKey() {
	delete(c.Hotkeys, BossCommand)
	delete(c.DetachOnHotkey, BossCommand)
	delete(c.HotkeyInput, BossCommand)
}

// Normalize 把越界或缺失的字段拉回合理范围，避免手改配置把界面弄坏。
func (c *Config) Normalize() {
	d := DefaultConfig()
	if c.Hotkey == "" {
		c.Hotkey = d.Hotkey
	}
	if c.MaxResults <= 0 {
		c.MaxResults = d.MaxResults
	}
	if c.HalfLifeDays <= 0 {
		c.HalfLifeDays = d.HalfLifeDays
	}
	if c.HomeSort != "recent" {
		c.HomeSort = "frecency"
	}
	a := &c.Appearance
	if a.Theme != "light" && a.Theme != "dark" {
		a.Theme = "system"
	}
	if a.Accent == "" {
		a.Accent = d.Appearance.Accent
	}
	switch a.Material {
	case "glass", "clear", "hud", "none":
	default:
		a.Material = "glass"
	}
	a.Tint = clamp(a.Tint, 0, 100)
	if a.Width == 0 {
		a.Width = d.Appearance.Width
	}
	a.Width = clamp(a.Width, 520, 1200)
	if a.Rows == 0 {
		a.Rows = d.Appearance.Rows
	}
	a.Rows = clamp(a.Rows, 4, 14)
	switch a.Density {
	case "compact", "normal", "comfortable":
	default:
		a.Density = "normal"
	}
	if a.FontSize == 0 {
		a.FontSize = d.Appearance.FontSize
	}
	a.FontSize = clamp(a.FontSize, 12, 18)
	if c.Clipboard.MaxItems <= 0 {
		c.Clipboard.MaxItems = d.Clipboard.MaxItems
	}
	if c.Clipboard.MaxDays <= 0 {
		c.Clipboard.MaxDays = d.Clipboard.MaxDays
	}
	if c.Clipboard.MaskRules == nil {
		c.Clipboard.MaskRules = []string{}
	}
	switch c.Clipboard.WindowMode {
	case "panel", "drawer-right", "drawer-left", "caret":
	default:
		c.Clipboard.WindowMode = "panel"
	}
	switch c.Clipboard.ClickAction {
	case "double", "single":
	default:
		c.Clipboard.ClickAction = "double"
	}
	if c.Clipboard.DrawerWidth <= 0 {
		c.Clipboard.DrawerWidth = d.Clipboard.DrawerWidth
	}
	c.Clipboard.DrawerWidth = clamp(c.Clipboard.DrawerWidth, 280, 640)
	if c.Clipboard.CaretWidth <= 0 {
		c.Clipboard.CaretWidth = d.Clipboard.CaretWidth
	}
	c.Clipboard.CaretWidth = clamp(c.Clipboard.CaretWidth, 280, 720)
	if c.Clipboard.CaretHeight <= 0 {
		c.Clipboard.CaretHeight = d.Clipboard.CaretHeight
	}
	c.Clipboard.CaretHeight = clamp(c.Clipboard.CaretHeight, 300, 900)
	switch c.Snippets.WindowMode {
	case "panel", "drawer-right", "drawer-left", "caret":
	default:
		c.Snippets.WindowMode = "panel"
	}
	switch c.Snippets.ClickAction {
	case "double", "single":
	default:
		c.Snippets.ClickAction = "double"
	}
	if c.Snippets.DrawerWidth <= 0 {
		c.Snippets.DrawerWidth = d.Snippets.DrawerWidth
	}
	c.Snippets.DrawerWidth = clamp(c.Snippets.DrawerWidth, 280, 640)
	if c.Snippets.CaretWidth <= 0 {
		c.Snippets.CaretWidth = d.Snippets.CaretWidth
	}
	c.Snippets.CaretWidth = clamp(c.Snippets.CaretWidth, 280, 720)
	if c.Snippets.CaretHeight <= 0 {
		c.Snippets.CaretHeight = d.Snippets.CaretHeight
	}
	c.Snippets.CaretHeight = clamp(c.Snippets.CaretHeight, 300, 900)
	if c.Modules == nil {
		c.Modules = map[string]Module{}
	}
	for id, m := range DefaultModules() {
		if _, ok := c.Modules[id]; !ok {
			c.Modules[id] = m
		}
	}
	if k, ok := c.Modules["knowledge"]; ok && k.Global {
		k.Global = false
		c.Modules["knowledge"] = k
	}
	if c.Hotkeys == nil {
		c.Hotkeys = map[string]string{}
	}
	if c.Disabled == nil {
		c.Disabled = []string{}
	}
	if c.Web == nil {
		c.Web = []WebEntry{}
	}
	for i := range c.Web {
		e := &c.Web[i]
		e.Key = strings.TrimSpace(e.Key)
		e.Keys = slices.DeleteFunc(e.Keywords(), func(k string) bool { return k == e.Key })
		if len(e.Keys) == 0 {
			e.Keys = nil
		}
	}
	if c.Interpreters == nil {
		c.Interpreters = map[string]string{}
	}
	switch c.Proxy.Mode {
	case "off", "system", "manual":
	default:
		c.Proxy.Mode = "system"
	}
	c.Proxy.Scheme = strings.ToLower(strings.TrimSpace(c.Proxy.Scheme))
	if c.Proxy.Scheme == "socks5h" {
		c.Proxy.Scheme = "socks5"
	}
	if c.Proxy.Scheme != "socks5" {
		c.Proxy.Scheme = "http"
	}
	c.Proxy.Host = strings.TrimSpace(c.Proxy.Host)
	if strings.Contains(c.Proxy.Host, "://") {
		if u, err := url.Parse(c.Proxy.Host); err == nil && u.Hostname() != "" {
			sc := strings.ToLower(u.Scheme)
			if sc == "socks5h" {
				sc = "socks5"
			}
			if sc == "http" || sc == "socks5" {
				c.Proxy.Scheme = sc
			}
			c.Proxy.Host = u.Hostname()
			if c.Proxy.Port == 0 && u.Port() != "" {
				if n, err := strconv.Atoi(u.Port()); err == nil && n >= 1 && n <= 65535 {
					c.Proxy.Port = n
				}
			}
		}
	}
	if c.Proxy.Port < 1 || c.Proxy.Port > 65535 {
		c.Proxy.Port = 0
	}
	c.Proxy.Username = strings.TrimSpace(c.Proxy.Username)

	// 兼容旧版 blockApps：合并进 blockRules 后清空，避免删除规则后重加载复活。
	rawRules := make([]AppBlockRule, 0, len(c.BlockRules)+len(c.BlockApps))
	rawRules = append(rawRules, c.BlockRules...)
	for _, n := range c.BlockApps {
		n = strings.TrimSpace(n)
		if n != "" {
			rawRules = append(rawRules, AppBlockRule{App: n, Mode: "all"})
		}
	}
	var rules []AppBlockRule
	for _, r := range rawRules {
		app := strings.TrimSpace(r.App)
		if app == "" || slices.ContainsFunc(rules, func(x AppBlockRule) bool { return strings.EqualFold(x.App, app) }) {
			continue
		}
		mode := r.Mode
		switch mode {
		case "only", "except":
		default:
			mode = "all"
		}
		var hks []string
		if mode != "all" {
			for _, id := range r.Hotkeys {
				id = strings.TrimSpace(id)
				if id != "" && !slices.Contains(hks, id) {
					hks = append(hks, id)
				}
			}
		}
		rules = append(rules, AppBlockRule{App: app, Mode: mode, Hotkeys: hks})
	}
	c.BlockRules = rules
	c.BlockApps = nil
	if c.URIAllowlist == nil {
		c.URIAllowlist = []string{}
	}
	if c.Clipboard.IgnoreApps == nil {
		c.Clipboard.IgnoreApps = []string{}
	}
	if c.Files.Roots == nil {
		c.Files.Roots = []string{}
	}
	if c.Keys.Detach == "" {
		c.Keys.Detach = d.Keys.Detach
	}
	if c.DisabledPlugins == nil {
		c.DisabledPlugins = []string{}
	}
	if c.DetachOnHotkey == nil {
		c.DetachOnHotkey = map[string]bool{}
	}
	if c.HotkeyInput == nil {
		c.HotkeyInput = map[string]string{}
	}
	c.Pin.Normalize()
	switch c.Update.IntervalHours {
	case 6, 24, 72, 168:
	default:
		c.Update.IntervalHours = d.Update.IntervalHours
	}
	if c.Update.Channel != "beta" {
		c.Update.Channel = "stable"
	}
	for id, mode := range c.HotkeyInput {
		switch mode {
		case "clipboard", "both", "none":
		default:
			delete(c.HotkeyInput, id)
		}
	}
	// 先整理 AI 模型池，再整理依赖它的翻译、精读和 OCR 顺序。
	if c.AI.Providers == nil {
		c.AI.Providers = []AIProvider{}
	} else {
		seenAI := map[string]bool{}
		cleaned := make([]AIProvider, 0, len(c.AI.Providers))
		for _, p := range c.AI.Providers {
			p.ID = strings.TrimSpace(p.ID)
			if p.ID == "" || seenAI[p.ID] {
				continue
			}
			seenAI[p.ID] = true
			p.Name = strings.TrimSpace(p.Name)
			p.BaseURL = strings.TrimSpace(p.BaseURL)
			p.Model = strings.TrimSpace(p.Model)
			switch p.Kind {
			case "openai", "claude", "gemini":
			default:
				p.Kind = "openai"
			}
			if p.Name == "" {
				if p.Model != "" {
					p.Name = p.Model
				} else {
					p.Name = p.ID
				}
			}
			cleaned = append(cleaned, p)
		}
		c.AI.Providers = cleaned
	}
	t := &c.Translate
	t.Services = t.ServiceOrder(c.AI)
	t.Provider = t.Services[0].ID
	if len(t.Study.Providers) > 0 {
		var sp []string
		for _, id := range t.Study.Providers {
			id = strings.TrimSpace(id)
			if id == "" || slices.Contains(sp, id) {
				continue
			}
			if _, ok := c.AI.Find(id); ok {
				sp = append(sp, id)
			}
		}
		t.Study.Providers = sp
	}
	switch t.Study.Provider {
	case "claude", "openai", "own":
	default:
		t.Study.Provider = "auto"
	}
	if t.Study.Own.Kind != "claude" {
		t.Study.Own.Kind = "openai"
	}
	switch t.AutoRun {
	case "paste", "off":
	default:
		t.AutoRun = "pause"
	}
	if t.From == "" {
		t.From = "auto"
	}
	if t.To == "" {
		t.To = "auto"
	}
	if t.Voice != "youdao" {
		t.Voice = "system"
	}
	if t.Claude.Model == "" {
		t.Claude.Model = DefaultClaudeModel
	}
	switch c.OCR.Engine {
	case "system", "claude", "openai":
	default:
		c.OCR.Engine = "system"
	}
	if len(c.OCR.Engines) > 0 {
		c.OCR.Engines = c.OCR.EffectiveEngines(c.AI)
	}
	switch c.OCR.Language {
	case "zh", "en", "ja", "ko":
	default:
		c.OCR.Language = "zh"
	}
	switch c.Selection.Mode {
	case "off", "accessibility", "auto":
	default:
		c.Selection.Mode = "auto"
	}
	if c.PanelPosition != "center" {
		c.PanelPosition = "remember"
	}
	r := &c.Reader
	if r.FontSize == 0 {
		r.FontSize = d.Reader.FontSize
	}
	r.FontSize = clamp(r.FontSize, 12, 32)
	if r.LineHeight < 1.2 || r.LineHeight > 3 {
		r.LineHeight = d.Reader.LineHeight
	}
	switch r.Theme {
	case "auto", "paper", "green", "dark":
	default:
		r.Theme = "auto"
	}
	if r.StealthOpacity == 0 {
		r.StealthOpacity = d.Reader.StealthOpacity
	}
	r.StealthOpacity = clamp(r.StealthOpacity, 5, 100)
	if r.StealthLines == 0 {
		r.StealthLines = d.Reader.StealthLines
	}
	r.StealthLines = clamp(r.StealthLines, 1, 6)
	r.AutoPageSecs = clamp(r.AutoPageSecs, 0, 120)
	// 以前道具库里还能给老板键另绑一个。没设老板键的直接转过来；两个都有时先都留着，由用户选一个。
	if old, ok := c.Hotkeys[BossCommand]; ok && (old == "" || r.BossKey == "" || strings.EqualFold(old, r.BossKey)) {
		if r.BossKey == "" {
			r.BossKey = old
		}
		c.DropOldBossKey()
	}
}

// Normalize 把置顶设置里写坏的值拉回合理范围。
func (p *PinConfig) Normalize() {
	if p.Thickness <= 0 {
		p.Thickness = DefaultPinThickness
	}
	p.Thickness = clamp(p.Thickness, 1, 40)
	if p.Opacity <= 0 {
		p.Opacity = 100
	}
	p.Opacity = clamp(p.Opacity, 10, 100)
	p.Color = strings.ToLower(strings.TrimSpace(p.Color))
	if !validHexColor(p.Color) {
		p.Color = ""
	}
	var out []string
	for _, n := range p.Exclude {
		n = strings.TrimSpace(n)
		if n != "" && !slices.ContainsFunc(out, func(x string) bool { return strings.EqualFold(x, n) }) {
			out = append(out, n)
		}
	}
	if out == nil {
		out = []string{}
	}
	p.Exclude = out
}

// validHexColor 报告 s 是不是 #RRGGBB。
func validHexColor(s string) bool {
	if len(s) != 7 || s[0] != '#' {
		return false
	}
	for _, c := range s[1:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func clamp(v, lo, hi int) int {
	return min(max(v, lo), hi)
}

// ParseConfig 解析配置：缺失的字段（包括模块里缺失的字段）都保持默认值。
func ParseConfig(data []byte) (*Config, error) {
	c := DefaultConfig()
	var raw struct {
		Modules    map[string]json.RawMessage `json:"modules"`
		Web        json.RawMessage            `json:"web"`
		WebPresets *int                       `json:"webPresets"`
		Clipboard  map[string]json.RawMessage `json:"clipboard"`
		Snippets   map[string]json.RawMessage `json:"snippets"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, describeJSONError(data, err)
	}
	modules := DefaultModules() // Unmarshal 会整项替换 map 的值，所以这里单独按字段合并
	// 网页搜索整张表按文件里的来。直接解到默认值上会按位置一项项合并：文件里没写的字段
	// （比如关掉了的 fallback，存盘时省略）会留着默认值，关掉的百度重启后又打开了。
	c.Web = nil
	if err := json.Unmarshal(data, c); err != nil {
		return nil, describeJSONError(data, err)
	}
	// 旧配置没有这两个字段时自动补上默认值；显式写 false 或 [] 则尊重用户选择。
	if _, has := raw.Clipboard["maskSensitive"]; !has {
		c.Clipboard.MaskSensitive = true
	}
	if _, has := raw.Clipboard["maskRules"]; !has {
		c.Clipboard.MaskRules = DefaultMaskRules()
	}
	if _, has := raw.Clipboard["hideAfterPaste"]; !has {
		c.Clipboard.HideAfterPaste = true
	}
	if _, has := raw.Snippets["hideAfterPaste"]; !has {
		c.Snippets.HideAfterPaste = true
	}
	switch {
	case raw.Web == nil:
		c.Web = nil
		c.addWebPresets(0)
	case raw.WebPresets == nil:
		c.addWebPresets(1) // 还没有这个记号的配置，自带的第一版已经在里面了
	default:
		c.addWebPresets(*raw.WebPresets)
	}
	for id, msg := range raw.Modules {
		m := modules[id]
		if err := json.Unmarshal(msg, &m); err != nil {
			return nil, fmt.Errorf("modules.%s: %w", id, err)
		}
		modules[id] = m
	}
	// 老配置升级：新增 knowledge（默认前缀 ? ？）时，若旧配置的 web 仍占着默认 "?" 则释放给 knowledge。
	if _, hasKnowledge := raw.Modules["knowledge"]; !hasKnowledge {
		if web, ok := modules["web"]; ok && strings.TrimSpace(web.Prefix) == "?" {
			web.Prefix = ""
			modules["web"] = web
		}
	}
	c.Modules = modules
	c.Normalize()
	return c, nil
}

func describeJSONError(data []byte, err error) error {
	if se, ok := err.(*json.SyntaxError); ok {
		line := 1
		for _, b := range data[:min(int(se.Offset), len(data))] {
			if b == '\n' {
				line++
			}
		}
		return fmt.Errorf("第 %d 行：%s", line, se.Error())
	}
	return err
}

// ConfigStore 持有当前生效的配置。配置写错时保留上一份有效配置，并记录错误。
type ConfigStore struct {
	mu sync.RWMutex
	// writeMu 让每次写配置（包括 Update 的「读取、修改、保存」整个过程）排队进行。
	// 只锁单次读写不够：两个 Update 同时读到旧配置，各改一处，后保存的会把先保存的那处改回去。
	writeMu sync.Mutex
	path    string
	cfg     *Config
	loadErr string
	lastRaw []byte
}

// NewConfigStore 读取配置；文件不存在时写入默认配置。
func NewConfigStore(path string) *ConfigStore {
	s := &ConfigStore{path: path, cfg: DefaultConfig()}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		_ = s.Save(s.cfg)
		return s
	}
	s.Reload()
	return s
}

// Get 返回当前配置。返回值只读：要修改请用 Update 或 Save。
func (s *ConfigStore) Get() *Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg
}

// LoadError 返回配置文件的错误（如有）。
func (s *ConfigStore) LoadError() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.loadErr
}

// Reload 重新读取文件。返回 true 表示内容有变化。
func (s *ConfigStore) Reload() bool {
	data, err := os.ReadFile(s.path)
	if err != nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if string(data) == string(s.lastRaw) {
		return false
	}
	s.lastRaw = data
	cfg, err := ParseConfig(data)
	if err != nil {
		s.loadErr = err.Error()
		return true
	}
	s.cfg, s.loadErr = cfg, ""
	return true
}

// Save 校验并写入配置。
func (s *ConfigStore) Save(c *Config) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	return s.save(c)
}

func (s *ConfigStore) save(c *Config) error {
	c.Normalize()
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := WriteFileAtomic(s.path, data); err != nil {
		return err
	}
	s.cfg, s.loadErr, s.lastRaw = c, "", data
	return nil
}

// Update 在当前配置的副本上修改并保存。几处同时 Update 时依次进行，后一个在前一个保存的结果上改。
func (s *ConfigStore) Update(fn func(*Config)) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	data, err := json.Marshal(s.Get())
	if err != nil {
		return err
	}
	c, err := ParseConfig(data)
	if err != nil {
		return err
	}
	fn(c)
	return s.save(c)
}
