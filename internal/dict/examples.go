package dict

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// 例句库是一张带倒排索引的表，查一个词只解压用到的几块，不用从头扫七万句：
//
//	s000123  英文 \t 中文        句子，编号小的长短更合适，先给
//	e单词    编号、编号差…       英文里有这个单词的句子（小写，按字母数字切开）
//	z字      编号、编号差…       中文里有这个字的句子
//
// 词组、多字的词把各部分的编号表求交集，再逐句核对。
const (
	keySentence = "s"
	keyEnglish  = "e"
	keyHan      = "z"
)

func sentenceKey(n int) string { return fmt.Sprintf("%s%06d", keySentence, n) }

// wordsOf 按字母和数字切开，变成小写：don't → don、t。
func wordsOf(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// hansOf 列出里面的汉字。
func hansOf(s string) []string {
	var out []string
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			out = append(out, string(r))
		}
	}
	return out
}

// writeExamples 把排好序的句子写成表。
func writeExamples(path string, pairs []Example) error {
	posts := map[string][]int{}
	records := make([]Record, 0, len(pairs)*2)
	for n, p := range pairs {
		records = append(records, Record{sentenceKey(n), p.En + "\t" + p.Zh})
		add := func(kind string, parts []string) {
			for _, part := range parts {
				key := kind + part
				if l := posts[key]; len(l) == 0 || l[len(l)-1] != n {
					posts[key] = append(l, n)
				}
			}
		}
		add(keyEnglish, wordsOf(p.En))
		add(keyHan, hansOf(p.Zh))
	}
	for key, list := range posts {
		var b []byte
		last := 0
		for _, n := range list {
			b = binary.AppendUvarint(b, uint64(n-last))
			last = n
		}
		records = append(records, Record{key, string(b)})
	}
	return writeTable(path, records)
}

// posting 读出一个键的句子编号，从小到大。
func (t *table) posting(key string) ([]int, error) {
	values, err := t.get(key)
	if err != nil || len(values) == 0 {
		return nil, err
	}
	raw := []byte(values[0])
	out := make([]int, 0, len(raw))
	last := 0
	for len(raw) > 0 {
		d, w := binary.Uvarint(raw)
		if w <= 0 {
			return nil, errCorrupt
		}
		last += int(d)
		out = append(out, last)
		raw = raw[w:]
	}
	return out, nil
}

// withAll 给出同时有这几部分的句子编号。
func (t *table) withAll(kind string, parts []string) ([]int, error) {
	var out []int
	for i, p := range parts {
		list, err := t.posting(kind + p)
		if err != nil {
			return nil, err
		}
		if i == 0 {
			out = list
		} else {
			out = intersect(out, list)
		}
		if len(out) == 0 {
			return nil, nil
		}
	}
	return out, nil
}

func intersect(a, b []int) []int {
	out := a[:0]
	for i, j := 0, 0; i < len(a) && j < len(b); {
		switch {
		case a[i] < b[j]:
			i++
		case a[i] > b[j]:
			j++
		default:
			out = append(out, a[i])
			i, j = i+1, j+1
		}
	}
	return out
}

// maxChecked 是一次最多核对多少句。词组的几个词常常散在句子里（look … up），不能无限核对下去。
const maxChecked = 600

// examplesOf 找出含有 words 里任意一个的例句。match 核对真的有这个词，不只是各部分都在。
func (m *Manager) examplesOf(kind string, words []string, match func(en, zh string) bool) ([]Example, error) {
	if m.examples == nil {
		return nil, nil
	}
	split := wordsOf
	if kind == keyHan {
		split = hansOf
	}
	var ids []int
	seen := map[string]bool{}
	for _, w := range words {
		parts := split(w)
		if k := strings.Join(parts, " "); k == "" || seen[k] {
			continue
		} else {
			seen[k] = true
		}
		list, err := m.examples.withAll(kind, parts)
		if err != nil {
			return nil, err
		}
		ids = append(ids, list...)
	}
	sort.Ints(ids)
	ids = slices.Compact(ids)
	ids = ids[:min(len(ids), maxChecked)]
	var out []Example
	// 一批一批地取：头几句通常就够了。
	for len(ids) > 0 && len(out) < maxExamples {
		n := min(len(ids), maxExamples+2)
		keys := make([]string, n)
		for i, id := range ids[:n] {
			keys[i] = sentenceKey(id)
		}
		ids = ids[n:]
		err := m.examples.each(keys, func(r Record) {
			if en, zh, ok := strings.Cut(r.Value, "\t"); ok && len(out) < maxExamples && match(en, zh) {
				out = append(out, Example{en, zh})
			}
		})
		if err != nil {
			return out, err
		}
	}
	return out, nil
}

// containsWord 报告 text 里有没有完整的单词 word，不分大小写。前后挨着字母或数字的不算，
// 挨着标点（包括弯引号、破折号）的算。
func containsWord(text, word string) bool {
	text, word = strings.ReplaceAll(text, "’", "'"), strings.ReplaceAll(word, "’", "'")
	n := len(word)
	if n == 0 {
		return false
	}
	inWord := func(r rune, size int) bool { return size > 0 && (unicode.IsLetter(r) || unicode.IsDigit(r)) }
	for i := 0; i+n <= len(text); i++ {
		if text[i]|0x20 != word[0]|0x20 || !strings.EqualFold(text[i:i+n], word) {
			continue
		}
		if !inWord(utf8.DecodeLastRuneInString(text[:i])) && !inWord(utf8.DecodeRuneInString(text[i+n:])) {
			return true
		}
	}
	return false
}

// oldExamples 报告例句库是不是旧版装的：只有旧文件，还没有换成带索引的表。
func (m *Manager) oldExamples() bool {
	if _, err := os.Stat(filepath.Join(m.dir, fileExamples)); err == nil || !m.installed("examples") {
		return false
	}
	_, err := os.Stat(filepath.Join(m.dir, fileExamplesOld))
	return err == nil
}

// upgradeExamples 把旧版的例句文件（一整个压缩文本，每次从头扫）换成带索引的表，不用重新下载。
// 不到一秒的事；做完之前查词照常，只是没有例句。
func (m *Manager) upgradeExamples() {
	m.buildMu.Lock()
	defer m.buildMu.Unlock()
	old, dst := filepath.Join(m.dir, fileExamplesOld), filepath.Join(m.dir, fileExamples)
	if !m.oldExamples() {
		return // 等锁的时候已经重新装过，或者删掉了
	}
	var pairs []Example
	for _, line := range strings.Split(string(readGzip(old)), "\n") {
		if en, zh, ok := strings.Cut(line, "\t"); ok {
			pairs = append(pairs, Example{en, zh})
		}
	}
	tmp := filepath.Join(m.dir, ".upgrade-examples")
	defer os.Remove(tmp)
	err := errCorrupt
	if len(pairs) > 0 {
		err = writeExamples(tmp, pairs)
	}
	m.mu.Lock()
	// 处理的时候词库可能被删掉了，别再把它放回去。
	if err == nil && !m.closed && m.installed("examples") {
		if err = os.Rename(tmp, dst); err == nil {
			_ = os.Remove(old)
			m.reopen()
		}
	}
	m.mu.Unlock()
	if err != nil {
		m.setError("examples", err.Error())
	}
	m.changed(true)
}
