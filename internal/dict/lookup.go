package dict

import (
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Result 是查一个词的结果。没有装对应的词库、或者没有查到，相应的部分就是空的。
type Result struct {
	Query    string    `json:"query"`
	Kind     string    `json:"kind"` // en | zh，空表示不是能查词典的内容（句子、代码……）
	Found    bool      `json:"found"`
	Note     string    `json:"note,omitempty"` // “went 是 go 的过去式”
	Entries  []Entry   `json:"entries,omitempty"`
	Hanzi    []Hanzi   `json:"hanzi,omitempty"`
	Senses   []Sense   `json:"senses,omitempty"`
	Synonyms []string  `json:"synonyms,omitempty"`
	Antonyms []string  `json:"antonyms,omitempty"`
	Compare  *Compare  `json:"compare,omitempty"`
	Roots    []Root    `json:"roots,omitempty"`
	Examples []Example `json:"examples,omitempty"`
	Suggest  []Suggest `json:"suggest,omitempty"` // 没有查到时，开头相同的词；中文词还有以它开头的词
}

// Entry 是英汉词典里的一个词条。
type Entry struct {
	Word     string    `json:"word"`
	Phonetic string    `json:"phonetic,omitempty"`
	Meanings []Meaning `json:"meanings,omitempty"`
	Forms    []Form    `json:"forms,omitempty"`
	Tags     []string  `json:"tags,omitempty"`    // 四级、托福……
	Collins  int       `json:"collins,omitempty"` // 柯林斯星级 1–5
	Oxford   bool      `json:"oxford,omitempty"`  // 牛津三千核心词
	Rank     int       `json:"rank,omitempty"`    // 当代语料库词频排名，越小越常用
}

// Meaning 是一个词性下的释义。
type Meaning struct {
	Pos  string `json:"pos,omitempty"`
	Text string `json:"text"`
}

// Form 是一个变化形式。
type Form struct {
	Name string `json:"name"`
	Word string `json:"word"`
}

// Sense 是一条英文释义，带例句和这个意思下的近义词。
type Sense struct {
	Pos      string   `json:"pos,omitempty"`
	Gloss    string   `json:"gloss"`
	Examples []string `json:"examples,omitempty"`
	Synonyms []string `json:"synonyms,omitempty"`
}

// Compare 是一组近义词的辨析。
type Compare struct {
	Words []string  `json:"words"`
	Intro string    `json:"intro,omitempty"`
	Items []Meaning `json:"items"` // Pos 是词
}

// Root 是词根或词缀。
type Root struct {
	Root    string   `json:"root"`
	Meaning string   `json:"meaning"`
	Class   string   `json:"class,omitempty"`
	Origin  string   `json:"origin,omitempty"`
	Words   []string `json:"words,omitempty"` // 同根的词
}

// Example 是中英对照的例句。
type Example struct {
	En string `json:"en"`
	Zh string `json:"zh"`
}

// Hanzi 是汉英词典里的一个词条。
type Hanzi struct {
	Simp   string `json:"simp"`
	Trad   string `json:"trad,omitempty"` // 和简体不同才有
	Pinyin string `json:"pinyin"`
	Defs   []Def  `json:"defs"`
}

// Def 是一条英文释义：“happy; glad; willing (to do sth)”。
type Def struct {
	Text  string `json:"text"`
	Say   string `json:"say,omitempty"`   // 能朗读的部分，去掉括号里的说明。量词、异体字这类说明没有
	Words []Word `json:"words,omitempty"` // 里面的词和音标，要装了英汉词典
}

// Word 是一个词和它的音标。
type Word struct {
	Word     string `json:"word"`
	Phonetic string `json:"phonetic"`
}

// Suggest 是一个候选词。
type Suggest struct {
	Word string `json:"word"`
	Text string `json:"text"`
}

const (
	maxSynonyms = 18
	maxExamples = 6
	maxSenses   = 8
	maxSuggest  = 8
	// maxPrefixScan 是按开头找候选词时最多看多少条。再多就能感觉到卡了，而且候选只显示几个。
	maxPrefixScan = 3000
)

// CleanQuery 去掉词两头的标点和空白，顺便判断该查哪本词典。
func CleanQuery(text string) (query, kind string) {
	q := strings.TrimFunc(strings.TrimSpace(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	q = strings.Join(strings.Fields(q), " ")
	n := utf8.RuneCountInString(q)
	if n == 0 {
		return q, ""
	}
	han, latin, other := 0, 0, 0
	for _, r := range q {
		switch {
		case unicode.Is(unicode.Han, r):
			han++
		case unicode.Is(unicode.Latin, r):
			latin++
		case unicode.IsDigit(r), strings.ContainsRune(" -'’./&", r):
		default:
			other++
		}
	}
	switch {
	case other > 0:
		return q, ""
	case han > 0 && n <= 10:
		return q, "zh"
	case han == 0 && latin > 0 && n <= 48 && strings.Count(q, " ") <= 5:
		return strings.ReplaceAll(q, "’", "'"), "en"
	}
	return q, ""
}

// Lookup 查词。读的都是本机文件，不联网。
func (m *Manager) Lookup(text string) (Result, error) {
	q, kind := CleanQuery(text)
	res := Result{Query: q, Kind: kind}
	m.mu.RLock()
	defer m.mu.RUnlock()
	var err error
	switch kind {
	case "en":
		err = m.lookupEnglish(q, &res)
	case "zh":
		err = m.lookupChinese(q, &res)
	}
	return res, err
}

// row 是 ecdict 表里一条记录拆开的字段。
type row struct {
	word, phonetic, definition, translation, tag, exchange string
	collins, oxford, bnc, frq                              int
}

func parseRow(v string) row {
	f := strings.Split(v, sepField)
	for len(f) < len(ecdictColumns) {
		f = append(f, "")
	}
	num := func(s string) int { n, _ := strconv.Atoi(s); return n }
	return row{word: f[0], phonetic: f[1], definition: f[2], translation: f[3], collins: num(f[4]), oxford: num(f[5]), tag: f[6], bnc: num(f[7]), frq: num(f[8]), exchange: f[9]}
}

// unranked 是没有词频时的名次。
const unranked = 1 << 30

// rank 是词频名次：没有就当作很靠后。
func (r row) rank() int {
	switch {
	case r.frq > 0:
		return r.frq
	case r.bnc > 0:
		return r.bnc
	}
	return unranked
}

func (m *Manager) rows(word string) ([]row, string, error) {
	if m.ecdict == nil {
		return nil, "", nil
	}
	values, err := m.ecdict.get(normKey(word))
	if err != nil {
		return nil, "", err
	}
	var out []row
	alias := ""
	for _, v := range values {
		if target, ok := strings.CutPrefix(v, "="); ok {
			alias = target
			continue
		}
		out = append(out, parseRow(v))
	}
	// 大小写不同的词（polish / Polish）：写法完全一样的在前，其余按常用程度。
	sort.SliceStable(out, func(i, j int) bool {
		if a, b := out[i].word == word, out[j].word == word; a != b {
			return a
		}
		return out[i].rank() < out[j].rank()
	})
	return out, alias, nil
}

var formNames = map[string]string{"p": "过去式", "d": "过去分词", "i": "现在分词", "3": "第三人称单数", "r": "比较级", "t": "最高级", "s": "复数"}

// exchange 拆开词形变化：变化形式、原形，以及这个词是原形的什么变化。
func exchange(s string) (forms []Form, lemma string, kinds []string) {
	for _, part := range strings.Split(s, "/") {
		k, v, ok := strings.Cut(part, ":")
		if !ok || v == "" {
			continue
		}
		switch k {
		case "0":
			lemma = v
		case "1":
			for _, c := range v {
				if n := formNames[string(c)]; n != "" {
					kinds = append(kinds, n)
				}
			}
		default:
			n := formNames[k]
			if n == "" {
				continue
			}
			merged := false
			for i := range forms {
				if forms[i].Word == v { // 过去式和过去分词常常一样，并成一项
					forms[i].Name += "、" + n
					merged = true
				}
			}
			if !merged {
				forms = append(forms, Form{n, v})
			}
		}
	}
	return
}

func (m *Manager) lookupEnglish(q string, res *Result) error {
	rows, alias, err := m.rows(q)
	if err != nil {
		return err
	}
	lemma := alias
	var kinds []string
	for _, r := range rows {
		res.Entries = append(res.Entries, r.entry())
		if _, l, k := exchange(r.exchange); lemma == "" && l != "" && !strings.EqualFold(l, q) {
			lemma, kinds = l, k
		}
	}
	base := q
	if lemma != "" {
		more, _, err := m.rows(lemma)
		if err != nil {
			return err
		}
		if len(more) > 0 {
			forms, _, _ := exchange(more[0].exchange)
			for _, f := range forms {
				if len(kinds) == 0 && strings.EqualFold(f.Word, q) {
					kinds = []string{f.Name}
				}
			}
			what := "变化形式"
			if len(kinds) > 0 {
				what = strings.Join(kinds, "、")
			}
			res.Note = q + " 是 " + more[0].word + " 的" + what
			res.Entries = append(res.Entries, more[0].entry())
			// 这个词自己几乎没有独立的意思（went），近义词、例句就按原形找。
			if len(rows) == 0 || rows[0].rank() == unranked {
				base = more[0].word
			}
		}
	}

	if err := m.wordnetInto(base, lemma, res); err != nil {
		return err
	}
	if len(res.Senses) == 0 && len(rows) > 0 {
		res.Senses = definitionSenses(rows[0].definition)
	}
	res.Found = len(res.Entries) > 0 || len(res.Senses) > 0
	if !res.Found {
		return m.suggestEnglish(q, res)
	}
	res.Roots = m.extras().rootsOf(q, lemma)
	res.Compare = m.extras().compareOf(q, lemma)

	forms := []string{q, base}
	for _, e := range res.Entries {
		if strings.EqualFold(e.Word, base) || strings.EqualFold(e.Word, q) {
			for _, f := range e.Forms {
				forms = append(forms, f.Word)
			}
		}
	}
	res.Examples, err = m.examplesOf(keyEnglish, forms, func(en, _ string) bool {
		return slices.ContainsFunc(forms, func(f string) bool { return containsWord(en, f) })
	})
	return err
}

func (r row) entry() Entry {
	e := Entry{Word: r.word, Phonetic: fixPhonetic(r.phonetic), Collins: r.collins, Oxford: r.oxford > 0}
	if n := r.rank(); n < unranked {
		e.Rank = n
	}
	for _, t := range strings.Fields(r.tag) {
		if n := tagNames[t]; n != "" {
			e.Tags = append(e.Tags, n)
		}
	}
	for _, line := range splitLines(r.translation) {
		m := meaningLine.FindStringSubmatch(line)
		e.Meanings = append(e.Meanings, Meaning{Pos: strings.Trim(m[1], "[] "), Text: strings.TrimSpace(m[2])})
	}
	e.Forms, _, _ = exchange(r.exchange)
	return e
}

var tagNames = map[string]string{"zk": "中考", "gk": "高考", "cet4": "四级", "cet6": "六级", "ky": "考研", "toefl": "托福", "ielts": "雅思", "gre": "GRE"}

var meaningLine = regexp.MustCompile(`^(\[[^\]]{1,12}\]|[a-z]{1,7}(?:[&/ ]+[a-z]{1,7})*\.)?(.*)$`)

// splitLines 按行拆开。词典里的换行写成反斜杠加 n。
func splitLines(s string) []string {
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(strings.ReplaceAll(s, `\r`, ""), `\n`, "\n"), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// phoneticFix 把词典里混用的写法统一成国际音标：西里尔字母的 ә、ASCII 的重音和长音符号。
var phoneticFix = strings.NewReplacer("ә", "ə", "'", "ˈ", "ˊ", "ˈ", `\\`, "ɜ", ":", "ː", "^", "ɡ", "g", "ɡ", "є", "e", "ε", "e", "@", "ə", " ", " ")

// phoneticSecond 是紧贴在音标字母前的点或逗号，表示次重音：.eiprai → ˌeiprai，'ei,bɔm → ˈeiˌbɔm。
var phoneticSecond = regexp.MustCompile(`[.,](\(?\p{Ll})`)

// phoneticComma 是剩下的逗号，后面是空格、连字符或重音符号，隔开的是几种读音：eər,ˈeiər。
var phoneticComma = regexp.MustCompile(`\s*,\s*`)

func fixPhonetic(s string) string {
	s = phoneticSecond.ReplaceAllString(phoneticFix.Replace(strings.Trim(s, "/[] ")), "ˌ$1")
	return strings.Trim(phoneticComma.ReplaceAllString(s, ", "), ", ")
}

var definitionLine = regexp.MustCompile(`^([a-z]{1,4})\.?\s+(.*)$`)

func definitionSenses(s string) []Sense {
	var out []Sense
	for _, line := range splitLines(s) {
		sense := Sense{Gloss: line}
		if m := definitionLine.FindStringSubmatch(line); m != nil && posNames[m[1]] != "" {
			sense.Pos, sense.Gloss = posNames[m[1]], m[2]
		}
		if out = append(out, sense); len(out) == maxSenses {
			break
		}
	}
	return out
}

var posNames = map[string]string{"n": "n.", "v": "v.", "a": "adj.", "s": "adj.", "r": "adv.", "adj": "adj.", "adv": "adv.", "vt": "vt.", "vi": "vi."}

var quoted = regexp.MustCompile(`"([^"]+)"`)

func (m *Manager) wordnetInto(word, lemma string, res *Result) error {
	if m.wordnet == nil {
		return nil
	}
	values, err := m.wordnet.get(normKey(word))
	if err == nil && len(values) == 0 && lemma != "" {
		values, err = m.wordnet.get(normKey(lemma))
	}
	if err != nil || len(values) == 0 {
		return err
	}
	seen := map[string]bool{normKey(word): true, normKey(lemma): true}
	add := func(dst *[]string, words string, limit int) {
		for _, w := range strings.Split(words, sepItem) {
			if k := normKey(w); k != "" && !seen[k] && len(*dst) < limit {
				seen[k] = true
				*dst = append(*dst, w)
			}
		}
	}
	var near []string
	for i, raw := range strings.Split(values[0], sepGroup) {
		f := strings.Split(raw, sepField)
		if len(f) < 5 {
			continue
		}
		if i < maxSenses {
			gloss := f[1]
			s := Sense{Pos: posNames[f[0]]}
			for _, ex := range quoted.FindAllStringSubmatch(gloss, 2) {
				s.Examples = append(s.Examples, ex[1])
			}
			if p := strings.Index(gloss, `; "`); p >= 0 {
				gloss = gloss[:p]
			}
			s.Gloss = strings.Trim(gloss, "; ")
			if f[2] != "" {
				s.Synonyms = strings.Split(f[2], sepItem)
			}
			res.Senses = append(res.Senses, s)
		}
		add(&res.Synonyms, f[2], maxSynonyms)
		add(&res.Antonyms, f[4], 8)
		near = append(near, f[3])
	}
	// 同义词不多的时候，用意思相近的形容词补上。
	for _, words := range near {
		add(&res.Synonyms, words, maxSynonyms)
	}
	return nil
}

func (m *Manager) suggestEnglish(q string, res *Result) error {
	if m.ecdict == nil || utf8.RuneCountInString(q) < 2 {
		return nil
	}
	var hits []row
	collect := func(r Record) {
		if r.Value[0] != '=' {
			hits = append(hits, parseRow(r.Value))
		}
	}
	// 先当作拼错了一个字母（少打、多打、打错、两个字母打反），再找开头相同的词。
	if err := m.ecdict.each(misspellings(normKey(q)), collect); err != nil {
		return err
	}
	byRank := func(list []row) {
		sort.SliceStable(list, func(i, j int) bool { return list[i].rank() < list[j].rank() })
	}
	byRank(hits)
	// 没有词频的生僻词也留着兜底，排在有词频的后面：拼错的可能就是它。太短的不算，多半是些缩写。
	if utf8.RuneCountInString(q) < 5 {
		hits = slices.DeleteFunc(hits, func(r row) bool { return r.rank() == unranked })
	}
	if len(hits) > maxSuggest/2 {
		hits = hits[:maxSuggest/2]
	}
	fixed := len(hits)
	for p := normKey(q); len(p) >= 2 && len(hits) == fixed && len(normKey(q))-len(p) < 3; p = strings.TrimSpace(p[:len(p)-1]) {
		if err := m.ecdict.prefix(p, maxPrefixScan, collect); err != nil {
			return err
		}
	}
	byRank(hits[fixed:])
	seen := map[string]bool{}
	for _, h := range hits {
		if seen[h.word] || len(res.Suggest) >= maxSuggest {
			continue
		}
		seen[h.word] = true
		res.Suggest = append(res.Suggest, Suggest{h.word, clip(strings.Join(splitLines(h.translation), "；"), 60)})
	}
	return nil
}

// misspellings 给出和 w 差一个字母的所有写法。
func misspellings(w string) []string {
	const letters = "abcdefghijklmnopqrstuvwxyz"
	for i := 0; i < len(w); i++ {
		if w[i] >= 0x80 {
			return nil
		}
	}
	set := map[string]bool{}
	for i := 0; i <= len(w); i++ {
		if i < len(w) {
			set[w[:i]+w[i+1:]] = true
		}
		if i+1 < len(w) {
			set[w[:i]+w[i+1:i+2]+w[i:i+1]+w[i+2:]] = true
		}
		for _, c := range letters {
			set[w[:i]+string(c)+w[i:]] = true
			if i < len(w) {
				set[w[:i]+string(c)+w[i+1:]] = true
			}
		}
	}
	delete(set, w)
	delete(set, "")
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	return out
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

var parens = regexp.MustCompile(`\s*\([^()]*\)`)

// def 整理一条英文释义，附上能朗读的部分和音标。
func (m *Manager) def(text string) Def {
	if cl, ok := strings.CutPrefix(text, "CL:"); ok {
		return Def{Text: "量词：" + strings.ReplaceAll(cl, ",", "、")}
	}
	d := Def{Text: text}
	say := strings.TrimSpace(parens.ReplaceAllString(text, ""))
	if say == "" || strings.ContainsFunc(say, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
		return d // “variant of 菉”是说明，不是译法
	}
	d.Say = say
	for _, part := range strings.Split(say, ";") {
		part = strings.TrimSpace(part)
		word := strings.TrimPrefix(part, "to ")
		if p := m.phonetic(word); p != "" {
			d.Words = append(d.Words, Word{part, p})
		}
	}
	return d
}

// phonetic 查英文单词或短语的音标。词典里没有的短语，用每个词的拼起来；有一个词查不到就不给。
func (m *Manager) phonetic(text string) string {
	q, kind := CleanQuery(text)
	words := strings.Fields(q)
	if kind != "en" || len(words) > 4 {
		return ""
	}
	one := func(w string) string {
		rows, alias, err := m.rows(w)
		if err != nil || (len(rows) == 0 && alias == "") {
			return ""
		}
		for _, r := range rows {
			if p := fixPhonetic(r.phonetic); p != "" {
				p, _, _ = strings.Cut(p, ", ") // 有几种读音时取第一种
				return p
			}
		}
		return ""
	}
	if p := one(q); p != "" || len(words) == 1 {
		return p
	}
	for i, w := range words {
		if words[i] = one(w); words[i] == "" {
			return ""
		}
	}
	return strings.Join(words, " ")
}

// Phonetic 查一个英文单词或短语的音标，不是词或没有查到时为空。
func (m *Manager) Phonetic(text string) string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.phonetic(text)
}

func (m *Manager) lookupChinese(q string, res *Result) error {
	match := []string{q}
	if m.cedict != nil {
		values, err := m.cedict.get(normKey(q))
		if err != nil {
			return err
		}
		for _, v := range values {
			f := strings.Split(v, sepField)
			if len(f) < 4 {
				continue
			}
			h := Hanzi{Simp: f[1], Pinyin: Pinyin(f[2])}
			for _, d := range strings.Split(pinyinIn(f[3]), "/") {
				h.Defs = append(h.Defs, m.def(d))
			}
			if f[0] != f[1] {
				h.Trad = f[0]
			}
			match = append(match, f[0], f[1])
			res.Hanzi = append(res.Hanzi, h)
		}
		// 多音字：释义多的是常用的读音，排前面。
		sort.SliceStable(res.Hanzi, func(i, j int) bool { return len(res.Hanzi[i].Defs) > len(res.Hanzi[j].Defs) })
		seen := map[string]bool{}
		err = m.cedict.prefix(normKey(q), 400, func(r Record) {
			f := strings.Split(r.Value, sepField)
			if len(f) < 4 || f[1] == q || f[0] == q || seen[f[1]] || len(res.Suggest) >= maxSuggest {
				return
			}
			seen[f[1]] = true
			res.Suggest = append(res.Suggest, Suggest{f[1], clip(strings.ReplaceAll(f[3], "/", "; "), 60)})
		})
		if err != nil {
			return err
		}
	}
	res.Found = len(res.Hanzi) > 0
	if !res.Found {
		return nil
	}
	var err error
	res.Examples, err = m.examplesOf(keyHan, match, func(_, zh string) bool {
		return slices.ContainsFunc(match, func(w string) bool { return strings.Contains(zh, w) })
	})
	return err
}

// extras 是词根表和近义词辨析：两份都很小，第一次用到时读进内存。
type extras struct {
	roots   map[string][]Root
	compare map[string]*Compare
}

type lazyExtras struct {
	once sync.Once
	extras
}

func (m *Manager) extras() *extras {
	m.small.once.Do(func() {
		m.small.roots = loadRoots(filepath.Join(m.dir, fileRoots))
		m.small.compare = loadCompare(filepath.Join(m.dir, fileResemble))
	})
	return &m.small.extras
}

func readGzip(file string) []byte {
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil
	}
	data, _ := io.ReadAll(z)
	return data
}

func loadRoots(file string) map[string][]Root {
	out := map[string][]Root{}
	var raw map[string]struct {
		Meaning string   `json:"meaning"`
		Class   string   `json:"class"`
		Origin  string   `json:"origin"`
		Example []string `json:"example"`
	}
	if json.Unmarshal(readGzip(file), &raw) != nil {
		return out
	}
	names := make([]string, 0, len(raw))
	for name := range raw {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		r := raw[name]
		if r.Meaning == "" {
			continue
		}
		root := Root{Root: rootNumber.ReplaceAllString(name, ""), Meaning: r.Meaning, Class: rootClass(r.Class), Origin: rootOrigins[r.Origin], Words: r.Example}
		for _, w := range r.Example {
			out[normKey(w)] = append(out[normKey(w)], root)
		}
	}
	return out
}

// rootNumber 是同形词根的编号：cap1、cap2。
var rootNumber = regexp.MustCompile(`\d+`)

func rootClass(s string) string {
	switch {
	case strings.Contains(s, "prefix"):
		return "前缀"
	case strings.Contains(s, "suffix"):
		return "后缀"
	case s == "":
		return ""
	}
	return "词根"
}

var rootOrigins = map[string]string{"Latin": "拉丁语", "Greek": "希腊语", "French": "法语", "Old English": "古英语", "Germanic": "日耳曼语", "German": "德语"}

func (x *extras) rootsOf(words ...string) []Root {
	for _, w := range words {
		found := x.roots[normKey(w)]
		if w == "" || len(found) == 0 {
			continue
		}
		out := make([]Root, 0, len(found))
		for _, r := range found[:min(len(found), 4)] {
			siblings := slices.DeleteFunc(slices.Clone(r.Words), func(s string) bool { return strings.EqualFold(s, w) })
			// 同一个词根常有几种写法（cap / cept / ceive），写法和这个词一样的排前面。
			sort.SliceStable(siblings, func(i, j int) bool { return commonSuffix(siblings[i], w) > commonSuffix(siblings[j], w) })
			r.Words = siblings[:min(len(siblings), 8)]
			out = append(out, r)
		}
		return out
	}
	return nil
}

func commonSuffix(a, b string) int {
	n := 0
	for n < len(a) && n < len(b) && a[len(a)-1-n] == b[len(b)-1-n] {
		n++
	}
	return n
}

// loadCompare 读近义词辨析：“% 词, 词” 开头，接着一行说明，再是每个词一行 “- 词: 区别”。
func loadCompare(file string) map[string]*Compare {
	out := map[string]*Compare{}
	var cur *Compare
	for _, line := range strings.Split(string(readGzip(file)), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "% "):
			cur = &Compare{}
			for _, w := range strings.Split(line[2:], ",") {
				if w = strings.TrimSpace(w); w != "" {
					cur.Words = append(cur.Words, w)
					if k := normKey(w); out[k] == nil {
						out[k] = cur
					}
				}
			}
		case cur == nil || line == "":
		case strings.HasPrefix(line, "- "):
			w, text, ok := strings.Cut(line[2:], ":")
			if !ok {
				w, text, _ = strings.Cut(line[2:], "：")
			}
			cur.Items = append(cur.Items, Meaning{Pos: strings.TrimSpace(w), Text: strings.TrimSpace(text)})
		default:
			cur.Intro = strings.TrimSuffix(strings.TrimSuffix(line, "其区别是："), "，")
		}
	}
	return out
}

func (x *extras) compareOf(words ...string) *Compare {
	for _, w := range words {
		if c := x.compare[normKey(w)]; w != "" && c != nil && len(c.Items) > 0 {
			return c
		}
	}
	return nil
}

var toneMarks = map[rune][]rune{
	'a': []rune("āáǎà"), 'e': []rune("ēéěè"), 'i': []rune("īíǐì"), 'o': []rune("ōóǒò"), 'u': []rune("ūúǔù"), 'ü': []rune("ǖǘǚǜ"),
	'A': []rune("ĀÁǍÀ"), 'E': []rune("ĒÉĚÈ"), 'O': []rune("ŌÓǑÒ"),
}

// Pinyin 把数字声调换成调号：lu:4 se4 → lǜ sè。
func Pinyin(s string) string {
	out := strings.Fields(s)
	for i, syl := range out {
		out[i] = toneSyllable(syl)
	}
	return strings.Join(out, " ")
}

func toneSyllable(syl string) string {
	r := []rune(strings.NewReplacer("u:", "ü", "U:", "Ü", "v", "ü").Replace(syl))
	if len(r) < 2 {
		return syl
	}
	tone := int(r[len(r)-1] - '0')
	if tone < 1 || tone > 5 {
		return syl
	}
	r = r[:len(r)-1]
	if tone == 5 {
		return string(r)
	}
	// 标调的位置：有 a、e 标在上面，ou 标在 o 上，其余标在最后一个元音上。
	at := -1
	for i, c := range r {
		if strings.ContainsRune("aeAE", c) {
			at = i
			break
		}
		if strings.ContainsRune("oO", c) && i+1 < len(r) && r[i+1] == 'u' {
			at = i
			break
		}
		if toneMarks[c] != nil {
			at = i
		}
	}
	if at >= 0 {
		if marks := toneMarks[r[at]]; marks != nil {
			r[at] = marks[tone-1]
		}
	}
	return string(r)
}

var bracketPinyin = regexp.MustCompile(`\[([A-Za-z:]+[1-5](?: [A-Za-z:]+[1-5])*)\]`)

// pinyinIn 把释义里方括号中的拼音也换成调号，并把“繁|简”的写法收成简体。
func pinyinIn(s string) string {
	s = tradSimp.ReplaceAllString(s, "$1")
	return bracketPinyin.ReplaceAllStringFunc(s, func(m string) string { return "(" + Pinyin(m[1:len(m)-1]) + ")" })
}

var tradSimp = regexp.MustCompile(`\p{Han}+\|(\p{Han}+)`)
