package fileformat

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
)

// textExts 是文字类的扩展名。这些格式光看内容分不太清，内容是文字、扩展名又在这里面，就当它是对的。
var textExts = func() map[string]string {
	out := map[string]string{}
	for _, g := range []struct{ name, exts string }{
		{"纯文本", "txt text log md markdown rst adoc org tex bib nfo asc lst diz"},
		{"配置文件", "ini cfg conf cnf toml yaml yml env properties editorconfig gitignore gitattributes dockerignore npmrc plist desktop service rc inf"},
		{"数据文件", "json json5 jsonc jsonl ndjson geojson webmanifest map har ipynb csv tsv xml xsd xsl xslt dtd"},
		{"网页文件", "html htm xhtml shtml css scss sass less styl vue svelte astro ejs hbs pug mustache"},
		{"JavaScript 源码", "js mjs cjs jsx"}, {"TypeScript 源码", "ts tsx mts cts"},
		{"Python 源码", "py pyw pyi"}, {"Go 源码", "go mod sum"}, {"Rust 源码", "rs"}, {"Java 源码", "java gradle groovy"}, {"Kotlin 源码", "kt kts"},
		{"C 源码", "c h"}, {"C++ 源码", "cpp cc cxx hpp hh hxx ino"}, {"C# 源码", "cs csx cshtml razor"}, {"Swift 源码", "swift"}, {"Objective-C 源码", "m mm"},
		{"PHP 源码", "php phtml"}, {"Ruby 源码", "rb erb gemspec rake"}, {"Lua 源码", "lua"}, {"Perl 源码", "pl pm"}, {"R 源码", "r rmd"}, {"Dart 源码", "dart"}, {"Scala 源码", "scala sbt"},
		{"其他语言的源码", "hs elm clj cljs ex exs erl ml mli fs fsx jl nim zig v sv asm s pas pp d f90 f95 vb vbs bas ahk au3 sol proto thrift graphql gql cmake mk makefile dockerfile glsl hlsl vert frag shader wgsl metal"},
		{"脚本", "sh bash zsh fish bat cmd ps1 psm1 psd1 applescript awk sed"}, {"SQL 脚本", "sql ddl dml"},
		{"工程文件", "sln csproj vbproj vcxproj fsproj props targets pbxproj xcscheme iml pom lock"},
		{"字幕", "srt ass ssa vtt sub lrc sbv ttml"}, {"播放列表", "m3u m3u8 pls cue xspf"}, {"补丁", "diff patch"},
		{"矢量图", "svg"}, {"证书或密钥", "pem crt cer key csr pub ppk asc"}, {"邮件", "eml mht mhtml"}, {"日历", "ics ical"}, {"联系人", "vcf vcard"},
		{"三维模型", "obj mtl gltf dae igs iges x3d wrl stl gcode nc"}, {"CAD 图纸", "dxf"}, {"地图数据", "gpx kml tcx"}, {"注册表脚本", "reg"}, {"网址快捷方式", "url webloc"}, {"翻译文件", "po pot strings xliff xlf resx"},
	} {
		for e := range strings.FieldsSeq(g.exts) {
			if out[e] == "" {
				out[e] = g.name
			}
		}
	}
	return out
}()

// decodeText 判断内容是不是文字，是就转成 UTF-8，返回编码的名字。
func decodeText(b []byte, whole bool) (string, string, bool) {
	switch {
	case bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}):
		return string(b[3:]), "UTF-8（带 BOM）", true
	case bytes.HasPrefix(b, []byte{0xFF, 0xFE}), bytes.HasPrefix(b, []byte{0xFE, 0xFF}):
		var order binary.ByteOrder = binary.LittleEndian
		name := "UTF-16 LE"
		if b[0] == 0xFE {
			order, name = binary.BigEndian, "UTF-16 BE"
		}
		u := make([]uint16, 0, len(b)/2)
		for i := 2; i+1 < len(b); i += 2 {
			u = append(u, order.Uint16(b[i:]))
		}
		t := string(utf16.Decode(u))
		return t, name, cleanText(t)
	}
	if !whole { // 截断的地方可能把一个字切成两半
		for i := 0; i < 4 && len(b) > 0 && !utf8.Valid(b); i++ {
			b = b[:len(b)-1]
		}
	}
	if utf8.Valid(b) {
		t := string(b)
		name := "UTF-8"
		if strings.IndexFunc(t, func(r rune) bool { return r > 127 }) < 0 {
			name = "ASCII"
		}
		return t, name, cleanText(t)
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return "", "", false
	}
	t, err := simplifiedchinese.GB18030.NewDecoder().Bytes(b)
	if err != nil {
		return "", "", false
	}
	s := string(t)
	// 随便什么字节都能勉强解出些生僻字，要大部分是常用汉字才算。
	han, odd := 0, 0
	for _, r := range s {
		switch {
		case r >= 0x4E00 && r <= 0x9FA5, r >= 0x3000 && r <= 0x303F, r >= 0xFF00 && r <= 0xFFEF, r == '“', r == '”', r == '—', r == '…', r == '·':
			han++
		case r > 127:
			odd++
		}
	}
	return s, "GBK", han > 0 && odd*20 <= han && cleanText(s)
}

// cleanText 报告有没有文字里不该出现的控制字符。日志里偶尔有几个颜色代码是正常的。
func cleanText(s string) bool {
	bad, n := 0, 0
	for _, r := range s {
		n++
		if r == 0 {
			return false
		}
		if r == utf8.RuneError || (r < 32 && r != '\n' && r != '\r' && r != '\t' && r != '\f' && r != 27) {
			bad++
		}
	}
	return n > 0 && bad*100 <= n
}

var (
	xmlRoot  = regexp.MustCompile(`(?s)^(?:\s|<\?.*?\?>|<!--.*?-->|<!DOCTYPE[^>\[]*(?:\[.*?\])?\s*>)*<([A-Za-z_][\w.:-]*)`)
	srtCue   = regexp.MustCompile(`^\d+\r?\n\d{1,2}:\d\d:\d\d[,.]\d{1,3} --> `)
	lrcLine  = regexp.MustCompile(`(?m)^\[\d{1,3}:\d\d(?:[.:]\d{1,3})?\]`)
	mailHead = regexp.MustCompile(`(?mi)^(received|return-path|message-id|from|subject|mime-version): `)
	objLine  = regexp.MustCompile(`(?m)^v -?[\d.]+(?:e-?\d+)? -?[\d.]+`)
	sqlWord  = regexp.MustCompile(`(?mi)^\s*(create (table|database|index|view)|insert into|alter table|drop table|select .+ from) `)
	iniLine  = regexp.MustCompile(`(?m)^\s*\[[^\]\r\n]+\]\s*$`)
	iniPair  = regexp.MustCompile(`(?m)^\s*[\w.\- ]+\s*=`)
	yamlPair = regexp.MustCompile(`(?m)^(?:  )*(?:- )?[\w.\-/"']+:(?: |\r?$)`)
)

// xmlKinds 按最外层的标签认出用 XML 写的格式。
var xmlKinds = map[string]Candidate{
	"svg":                    {Name: "SVG 矢量图", Kind: "图片", Exts: []string{"svg"}, MIME: "image/svg+xml"},
	"html":                   {Name: "网页", Kind: "文本", Exts: []string{"html", "htm", "xhtml"}, MIME: "text/html"},
	"plist":                  {Name: "macOS 属性列表", Kind: "数据", Exts: []string{"plist", "webloc", "xcprivacy", "entitlements", "strings", "stringsdict", "mobileconfig", "terminal"}},
	"gpx":                    {Name: "GPX 运动轨迹", Kind: "数据", Exts: []string{"gpx"}},
	"kml":                    {Name: "KML 地图标记", Kind: "数据", Exts: []string{"kml"}},
	"FictionBook":            {Name: "FB2 电子书", Kind: "文档", Exts: []string{"fb2"}},
	"COLLADA":                {Name: "COLLADA 三维模型", Kind: "三维模型", Exts: []string{"dae"}},
	"mxfile":                 {Name: "draw.io 图表", Kind: "文档", Exts: []string{"drawio", "xml"}},
	"rss":                    {Name: "RSS 订阅", Kind: "数据", Exts: []string{"rss", "xml"}},
	"feed":                   {Name: "Atom 订阅", Kind: "数据", Exts: []string{"atom", "xml"}},
	"en-export":              {Name: "印象笔记导出", Kind: "文档", Exts: []string{"enex"}},
	"xbel":                   {Name: "XBEL 书签", Kind: "数据", Exts: []string{"xbel"}},
	"Project":                {Name: ".NET 工程文件", Kind: "文本", Exts: []string{"csproj", "vcxproj", "vbproj", "fsproj", "props", "targets", "xml"}},
	"TrainingCenterDatabase": {Name: "TCX 运动记录", Kind: "数据", Exts: []string{"tcx"}},
}

// text 在文件是文字时，按内容判断是哪一种。
func (s *source) text() ([]Candidate, []Detail) {
	whole := int64(len(s.head)) == s.size
	t, encoding, ok := decodeText(s.head, whole)
	if !ok {
		return nil, nil
	}
	details := []Detail{{"文字编码", encoding}}
	if n := strings.Count(t, "\n"); n > 0 {
		newline := "LF（macOS、Linux）"
		if crlf := strings.Count(t, "\r\n"); crlf == n {
			newline = "CRLF（Windows）"
		} else if crlf > 0 {
			newline = "CRLF 和 LF 混用"
		}
		details = append(details, Detail{"换行", newline})
		if whole {
			if !strings.HasSuffix(t, "\n") {
				n++
			}
			details = append(details, Detail{"行数", fmt.Sprint(n)})
		}
	}

	var out []Candidate
	add := func(score int, name, kind, exts, mime, why string) {
		out = append(out, Candidate{Name: name, Kind: kind, Exts: strings.Fields(exts), MIME: mime, Score: score, Why: why})
	}
	body := strings.TrimLeft(t, " \t\r\n")
	low := strings.ToLower(body[:min(len(body), 2000)])
	starts := func(list ...string) bool {
		for _, p := range list {
			if strings.HasPrefix(low, strings.ToLower(p)) {
				return true
			}
		}
		return false
	}
	line, _, _ := strings.Cut(body, "\n")
	line = strings.TrimSpace(line)

	if starts("{", "[") {
		s.json(body, whole, add)
	}
	switch {
	case len(out) > 0:
	case starts("#!"):
		for _, k := range []struct{ mark, name, exts string }{
			{"python", "Python 脚本", "py pyw"}, {"node", "Node.js 脚本", "js mjs cjs ts"}, {"bun", "Bun 脚本", "ts js"}, {"deno", "Deno 脚本", "ts js"}, {"perl", "Perl 脚本", "pl pm"},
			{"ruby", "Ruby 脚本", "rb"}, {"php", "PHP 脚本", "php"}, {"lua", "Lua 脚本", "lua"}, {"osascript", "AppleScript 脚本", "applescript js"}, {"sh", "Shell 脚本", "sh bash zsh ksh command fish"},
		} {
			if strings.Contains(line, k.mark) {
				add(95, k.name, "文本", k.exts, "", "第一行是 "+clip(line, 60))
				break
			}
		}
	case starts("<?php"):
		add(96, "PHP 源码", "文本", "php phtml", "application/x-httpd-php", "开头是 <?php")
	case starts("<!doctype html", "<html"):
		add(95, "网页", "文本", "html htm xhtml", "text/html", "开头是 "+clip(line, 40))
	case starts("<"):
		if m := xmlRoot.FindStringSubmatch(body); m != nil {
			root := m[1][strings.LastIndexByte(m[1], ':')+1:]
			if c, ok := xmlKinds[root]; ok {
				c.Score, c.Why = 95, "最外层的标签是 <"+m[1]+">"
				out = append(out, c)
			} else if starts("<?xml") {
				add(92, "XML 文件", "数据", "xml xsd xsl xslt resx xaml storyboard xib axaml config manifest nuspec rels wsdl", "application/xml", "开头是 <?xml，最外层的标签是 <"+m[1]+">")
			}
		}
	case starts("-----BEGIN "):
		what := strings.TrimSuffix(strings.TrimPrefix(line, "-----BEGIN "), "-----")
		switch {
		case strings.Contains(what, "PGP"):
			add(96, "PGP 文本（"+what+"）", "数据", "asc gpg pgp", "application/pgp-encrypted", "开头是 "+line)
		case strings.Contains(what, "PRIVATE KEY"):
			add(96, "私钥", "数据", "pem key", "application/x-pem-file", "开头是 "+line)
		case strings.Contains(what, "CERTIFICATE REQUEST"):
			add(96, "证书申请", "数据", "csr pem", "application/pkcs10", "开头是 "+line)
		default:
			add(96, "证书或密钥（PEM）", "数据", "pem crt cer pub key", "application/x-pem-file", "开头是 "+line)
		}
	case starts("ssh-rsa ", "ssh-ed25519 ", "ecdsa-sha2-"):
		add(95, "SSH 公钥", "数据", "pub", "", "开头是 "+clip(line, 24))
	case starts("PuTTY-User-Key-File"):
		add(97, "PuTTY 私钥", "数据", "ppk", "", "开头是 PuTTY-User-Key-File")
	case starts("Windows Registry Editor Version", "REGEDIT4"):
		add(97, "注册表脚本", "数据", "reg", "", "开头是 "+line)
	case starts("[InternetShortcut]"):
		add(97, "网址快捷方式", "数据", "url", "", "开头是 [InternetShortcut]")
	case starts("[Desktop Entry]"):
		add(97, "Linux 桌面快捷方式", "数据", "desktop", "", "开头是 [Desktop Entry]")
	case starts("[Script Info]"):
		add(97, "ASS 字幕", "文本", "ass ssa", "", "开头是 [Script Info]")
	case starts("WEBVTT"):
		add(97, "WebVTT 字幕", "文本", "vtt", "text/vtt", "开头是 WEBVTT")
	case srtCue.MatchString(body):
		add(97, "SRT 字幕", "文本", "srt", "application/x-subrip", "开头是字幕的序号和时间")
	case len(lrcLine.FindAllString(t, 4)) >= 3:
		add(94, "歌词", "文本", "lrc", "", "每行开头是时间")
	case starts("#EXTM3U"):
		add(97, "播放列表", "文本", "m3u m3u8", "application/vnd.apple.mpegurl", "开头是 #EXTM3U")
	case starts("[playlist]"):
		add(95, "播放列表", "文本", "pls", "", "开头是 [playlist]")
	case strings.Contains(low, "file \"") && strings.Contains(low, "track 01 "):
		add(95, "光盘分轨表", "文本", "cue", "", "有 FILE 和 TRACK 01")
	case starts("BEGIN:VCARD"):
		add(97, "联系人名片", "数据", "vcf vcard", "text/vcard", "开头是 BEGIN:VCARD")
	case starts("BEGIN:VCALENDAR"):
		add(97, "日历", "数据", "ics ical", "text/calendar", "开头是 BEGIN:VCALENDAR")
	case starts("diff --git", "--- a/", "Index: "):
		add(93, "补丁", "文本", "diff patch", "text/x-diff", "开头是 "+clip(line, 40))
	case len(mailHead.FindAllString(body[:min(len(body), 4000)], 4)) >= 3:
		add(90, "邮件", "文档", "eml mht mhtml", "message/rfc822", "开头是邮件的发件人、主题这些信息")
	case starts("0\nSECTION", "0\r\nSECTION", "999\n", "999\r\n") && strings.Contains(low, "section"):
		add(95, "DXF 图纸", "文档", "dxf", "image/vnd.dxf", "开头是 DXF 的 SECTION")
	case len(objLine.FindAllString(t, 4)) >= 3:
		add(90, "OBJ 三维模型", "三维模型", "obj", "model/obj", "有很多顶点坐标（v x y z）")
	case sqlWord.MatchString(t):
		add(85, "SQL 脚本", "文本", "sql ddl", "application/sql", "有 "+strings.ToUpper(strings.TrimSpace(clip(sqlWord.FindString(t), 24)))+" 这样的语句")
	case iniLine.MatchString(t) && len(iniPair.FindAllString(t, 3)) >= 2:
		add(78, "INI 或 TOML 配置", "文本", "ini toml conf cfg cnf inf properties service editorconfig", "", "有 [分组] 和 名字=值")
	case starts("---\n", "---\r\n") && len(yamlPair.FindAllString(t, 3)) >= 1 || len(yamlPair.FindAllString(t, 5)) >= 4:
		add(70, "YAML 配置", "文本", "yaml yml", "application/yaml", "有很多 名字: 值")
	default:
		if sep, cols := table(t, whole); cols > 1 {
			if sep == '\t' {
				add(82, "TSV 表格", "数据", "tsv tab txt", "text/tab-separated-values", fmt.Sprintf("每行都是 %d 列，用制表符分开", cols))
			} else {
				add(82, "CSV 表格", "数据", "csv txt", "text/csv", fmt.Sprintf("每行都是 %d 列，用 %c 分开", cols, sep))
			}
		}
	}
	if name := textExts[s.ext]; name != "" && !containsExt(out, s.ext) {
		score := 80
		if len(out) > 0 && out[0].Score >= 90 {
			score = 40 // 内容明明是另一种
		}
		add(score, name, "文本", s.ext, "", "内容是文字，扩展名也是文字类的")
	}
	add(50, "纯文本", "文本", "txt log md text", "text/plain", "内容都是文字")
	return out, details
}

func containsExt(list []Candidate, ext string) bool {
	for _, c := range list {
		for _, e := range c.Exts {
			if e == ext {
				return true
			}
		}
	}
	return false
}

func (s *source) json(body string, whole bool, add func(int, string, string, string, string, string)) {
	dec := json.NewDecoder(strings.NewReader(body))
	values, why := 0, "从头到尾是合法的 JSON"
	for {
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			break
		}
		values++
	}
	if !whole {
		// 只读了开头，看前面的一串符号合不合法。
		d := json.NewDecoder(strings.NewReader(body))
		n := 0
		for ; n < 200; n++ {
			if _, err := d.Token(); err != nil {
				break
			}
		}
		if values == 0 && n < 20 {
			return
		}
		why = "开头是合法的 JSON"
	}
	has := func(keys ...string) bool {
		for _, k := range keys {
			if !strings.Contains(body, `"`+k+`"`) {
				return false
			}
		}
		return true
	}
	switch {
	case values == 0 && whole:
		return
	case values > 1:
		add(92, "JSON Lines 数据", "数据", "jsonl ndjson json log", "application/x-ndjson", "每行一个 JSON")
	case has("nbformat", "cells"):
		add(97, "Jupyter 笔记本", "文档", "ipynb", "application/x-ipynb+json", "JSON 里有 cells 和 nbformat")
	case has("FeatureCollection", "features"):
		add(95, "GeoJSON 地图数据", "数据", "geojson json", "application/geo+json", "JSON 里有 FeatureCollection")
	case has("asset", "meshes") && has("accessors"):
		add(95, "glTF 三维模型", "三维模型", "gltf json", "model/gltf+json", "JSON 里有 meshes 和 accessors")
	case has("mappings", "sources", "version"):
		add(94, "Source Map", "数据", "map json", "application/json", "JSON 里有 mappings 和 sources")
	case has("log", "entries", "creator"):
		add(93, "HAR 网络记录", "数据", "har json", "application/json", "JSON 里有 log 和 entries")
	default:
		add(92, "JSON 数据", "数据", "json webmanifest geojson har map ipynb jsonc lock code-workspace avsc", "application/json", why)
	}
}

// table 检查是不是每行列数一样的表格，返回分隔符和列数。
func table(t string, whole bool) (rune, int) {
	lines := strings.Split(strings.TrimRight(t, "\r\n"), "\n")
	if !whole && len(lines) > 1 {
		lines = lines[:len(lines)-1]
	}
	if len(lines) < 2 {
		return 0, 0
	}
	lines = lines[:min(len(lines), 50)]
	for _, sep := range []rune{'\t', ',', ';', '|'} {
		cols := 0
		for i, l := range lines {
			n, quoted := 1, false
			for _, r := range l {
				if r == '"' {
					quoted = !quoted
				} else if r == sep && !quoted {
					n++
				}
			}
			if i == 0 {
				cols = n
			}
			if n != cols || quoted {
				cols = 0
				break
			}
		}
		if cols > 1 {
			return sep, cols
		}
	}
	return 0, 0
}
