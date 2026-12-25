// Package hosts 管理系统的 hosts 文件：几套方案各自开关，合在一起写进文件里自己的一段，
// 其余内容一个字节都不动。
package hosts

import (
	"bytes"
	"fmt"
	"net/netip"
	"regexp"
	"strings"
)

// 自己管理的那一段的首尾标记。认标记只看开头，后面的说明文字以后可以改。
const (
	markStart = "# >>> Yojigen Pocket hosts >>>"
	markEnd   = "# <<< Yojigen Pocket hosts <<<"
	markNote  = " 这一段由 Yojigen Pocket 管理，手动改的内容会在下次切换时被覆盖"
	markItem  = "# ---- "
)

// split 把文件分成自己那一段之前、之后的内容和那一段本身。
// 标记不成对时当作没有：宁可多留一行注释，也不能把用户的内容当成自己的删掉。
func split(raw []byte) (before, block, after []byte) {
	start, end := -1, -1
	for pos := len(bom(raw)); pos < len(raw); {
		next := len(raw)
		if i := bytes.IndexByte(raw[pos:], '\n'); i >= 0 {
			next = pos + i + 1
		}
		line := raw[pos:next]
		switch {
		case bytes.HasPrefix(line, []byte(markStart)):
			start = pos
		case start >= 0 && bytes.HasPrefix(line, []byte(markEnd)):
			end = next
		}
		if end >= 0 {
			break
		}
		pos = next
	}
	if end < 0 {
		return raw, nil, nil
	}
	after = raw[end:]
	// 写入时在后面加过一个空行，一起去掉，全部关掉之后文件才和原来一模一样。
	for _, nl := range []string{"\r\n", "\n"} {
		if bytes.HasPrefix(after, []byte(nl)) {
			after = after[len(nl):]
			break
		}
	}
	return raw[:start], raw[start:end], after
}

// bom 是文件开头的 UTF-8 标记，没有时为空。记事本存出来的文件常常带着它。
func bom(raw []byte) []byte {
	if bytes.HasPrefix(raw, []byte("\xef\xbb\xbf")) {
		return raw[:3]
	}
	return nil
}

// base 是文件里不归自己管的内容。
func base(raw []byte) []byte {
	before, _, after := split(raw)
	return append(append([]byte{}, before...), after...)
}

// entry 是一行解析的结果。
type entry struct {
	ip      netip.Addr
	hosts   []string
	comment string // 行尾的注释，带 #
	blank   bool   // 空行或整行注释
	invalid string // 不合法的原因
}

var hostName = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_.-]*[A-Za-z0-9_])?\.?$`)

func parseLine(line string) entry {
	var e entry
	if i := strings.IndexByte(line, '#'); i >= 0 {
		line, e.comment = line[:i], strings.TrimSpace(line[i:])
	}
	f := strings.Fields(line)
	if len(f) == 0 {
		e.blank = true
		return e
	}
	ip, err := netip.ParseAddr(f[0])
	if err != nil {
		e.invalid = "开头不是 IP 地址"
		return e
	}
	if len(f) == 1 {
		e.invalid = "后面没有域名"
		return e
	}
	for _, h := range f[1:] {
		if !hostName.MatchString(h) {
			e.invalid = "域名不对：" + h
			if strings.Contains(h, "*") {
				e.invalid = "hosts 不支持通配符：" + h
			}
			return e
		}
	}
	e.ip, e.hosts = ip, f[1:]
	return e
}

// Conflict 是同一个域名被指到了两个地方。
type Conflict struct {
	Host   string `json:"host"`
	IP     string `json:"ip"`     // 生效的地址
	Scheme string `json:"scheme"` // 生效的方案 ID
	Other  string `json:"other"`  // 没生效的地址
	From   string `json:"from"`   // 没生效的方案 ID；空表示系统原有的内容
}

// compose 把开着的方案合成自己的那一段，放进 raw 里。一个都没开时整段去掉。
// 同一个域名在几套方案里都有时，排在上面的生效。
func compose(raw []byte, schemes []Scheme) ([]byte, []Conflict) {
	eol := "\n"
	if bytes.Contains(raw, []byte("\r\n")) {
		eol = "\r\n"
	}
	type target struct{ ip, scheme string }
	seen := map[string]target{}
	key := func(host string, ip netip.Addr) string {
		return fmt.Sprintf("%s/%v", strings.TrimSuffix(strings.ToLower(host), "."), ip.Is4())
	}
	var conflicts []Conflict
	var lines []string
	for _, s := range schemes {
		if !s.On {
			continue
		}
		lines = append(lines, markItem+oneLine(s.Name))
		for line := range strings.SplitSeq(strings.ReplaceAll(strings.Trim(s.Content, "\r\n"), "\r\n", "\n"), "\n") {
			line = strings.Map(func(r rune) rune {
				if r < ' ' && r != '\t' || r == '\ufeff' {
					return -1
				}
				return r
			}, strings.TrimRight(line, " \t\r"))
			if strings.HasPrefix(line, markStart) || strings.HasPrefix(line, markEnd) {
				continue
			}
			// 避免方案内容中的注释伪造方案分隔标记（# ---- xxx），干扰 namesIn 解析。
			if strings.HasPrefix(strings.TrimSpace(line), markItem) {
				line = "# " + strings.TrimSpace(line)
			}
			e := parseLine(line)
			switch {
			case e.blank:
				lines = append(lines, line)
				continue
			case e.invalid != "":
				lines = append(lines, "# （没有写入，"+e.invalid+"）"+line)
				continue
			}
			var keep []string
			for _, h := range e.hosts {
				k := key(h, e.ip)
				if t, dup := seen[k]; dup {
					if t.ip != e.ip.String() {
						conflicts = append(conflicts, Conflict{Host: h, IP: t.ip, Scheme: t.scheme, Other: e.ip.String(), From: s.ID})
					}
					continue
				}
				seen[k] = target{e.ip.String(), s.ID}
				keep = append(keep, h)
			}
			switch {
			case len(keep) == len(e.hosts):
				lines = append(lines, line)
			case len(keep) == 0:
				lines = append(lines, "# （上面已经有了）"+line)
			default:
				lines = append(lines, strings.TrimSpace(e.ip.String()+" "+strings.Join(keep, " ")+" "+e.comment))
			}
		}
	}
	before, _, after := split(raw)
	for line := range strings.SplitSeq(string(before)+"\n"+string(after), "\n") {
		e := parseLine(strings.TrimSpace(line))
		for _, h := range e.hosts {
			if t, ok := seen[key(h, e.ip)]; ok && t.ip != e.ip.String() {
				conflicts = append(conflicts, Conflict{Host: h, IP: t.ip, Scheme: t.scheme, Other: e.ip.String()})
			}
		}
	}
	if len(lines) == 0 {
		return append(append([]byte{}, before...), after...), nil
	}
	block := markStart + markNote + eol + strings.Join(lines, eol) + eol + markEnd + eol + eol
	if after == nil {
		// 第一次写入放在最前面：Windows 上同一个域名以先出现的为准。
		n := len(bom(before))
		before, after = before[:n], before[n:]
	}
	out := append([]byte{}, before...)
	out = append(out, block...)
	return append(out, after...), conflicts
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// namesIn 列出自己那一段里有哪些方案。
func namesIn(raw []byte) map[string]bool {
	_, block, _ := split(raw)
	out := map[string]bool{}
	for line := range strings.SplitSeq(string(block), "\n") {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), markItem); ok {
			out[name] = true
		}
	}
	return out
}
