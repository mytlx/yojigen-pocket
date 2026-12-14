package dict

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const ecdictCSV = `word,phonetic,definition,translation,pos,collins,oxford,tag,bnc,frq,exchange,detail,audio
perceive,pә'si:v,"v. to become aware of through the senses\nv. become conscious of","vt. 感觉, 认知, 理解\n[计] 感知",,2,1,cet4 toefl,2776,2165,d:perceived/p:perceived/3:perceives/i:perceiving,,
go,gәu,,"vi. 去, 走\nn. 去",,5,1,zk,50,40,p:went/d:gone/i:going/3:goes,,
went,went,,go的过去式,,,,,0,0,0:go/1:p,,
polish,'pɒliʃ,,n. 擦亮,,,,,3000,4000,,,
Polish,'pәuliʃ,,a. 波兰的,,,,,2000,3000,,,
about-turn,әbajt't\\:n,,n. 向后转,,,,,0,0,,,
zyzzyvas,,,n. 象鼻虫,,,,,0,0,,,
`

func write(t *testing.T, dir, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func gz(s []byte) []byte {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	z.Write(s)
	z.Close()
	return b.Bytes()
}

// wordnetTar 造一个最小的 WordNet 包：happy / glad 同义，unhappy 反义，cheerful 相近。
func wordnetTar() []byte {
	files := map[string]string{
		"dict/data.adj": "  1 license\n" +
			"00000001 00 a 02 happy 0 glad(p) 0 002 ! 00000002 a 0101 & 00000003 a 0000 | feeling joy; \"a happy smile\"; \"a happy marriage\"  \n" +
			"00000002 00 a 01 unhappy 0 001 ! 00000001 a 0101 | not happy  \n" +
			"00000003 00 s 01 cheerful 0 001 & 00000001 a 0000 | full of cheer  \n",
		"dict/index.adj": "  1 license\nhappy a 1 2 ! & 1 1 00000001  \nglad a 1 1 & 1 1 00000001  \nunhappy a 1 1 ! 1 0 00000002  \ncheerful a 1 1 & 1 0 00000003  \n",
	}
	var b bytes.Buffer
	w := tar.NewWriter(&b)
	for name, body := range files {
		_ = w.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(body))})
		w.Write([]byte(body))
	}
	w.Close()
	return gz(b.Bytes())
}

func install(t *testing.T, m *Manager, id string, paths ...string) {
	t.Helper()
	ch := make(chan error, 1)
	if err := m.Import(id, paths, func(err error) { ch <- err }); err != nil {
		t.Fatal(err)
	}
	if err := <-ch; err != nil {
		t.Fatal(err)
	}
}

func lookup(t *testing.T, m *Manager, q string) Result {
	t.Helper()
	r, err := m.Lookup(q)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return r
}

func TestEnglishLookup(t *testing.T) {
	src := t.TempDir()
	m := New(t.TempDir(), t.TempDir())
	defer m.Close()
	if r := lookup(t, m, "perceive"); r.Found || r.Kind != "en" || m.Ready() {
		t.Fatalf("没装词库时应当查不到：%+v", r)
	}
	install(t, m, "ecdict", write(t, src, "ecdict (1).csv", []byte(ecdictCSV)),
		write(t, src, "wordroot.txt", []byte(`{"ceiv1":{"meaning":"take","class":"root","origin":"Latin","example":["perceive","receive","deceive"]}}`)),
		write(t, src, "resemble.txt", []byte("% perceive, notice\n这组词都有“察觉”的意思，其区别是：\n- perceive: 正式用词\n- notice: 普通用词\n")))

	r := lookup(t, m, " “Perceive.” ")
	if !r.Found || len(r.Entries) != 1 {
		t.Fatalf("没查到：%+v", r)
	}
	e := r.Entries[0]
	if e.Phonetic != "pəˈsiːv" || e.Meanings[0].Pos != "vt." || e.Meanings[0].Text != "感觉, 认知, 理解" || e.Meanings[1].Pos != "计" {
		t.Errorf("词条不对：%+v", e)
	}
	if len(e.Forms) != 3 || e.Forms[0].Name != "过去分词、过去式" || strings.Join(e.Tags, ",") != "四级,托福" || e.Rank != 2165 || !e.Oxford {
		t.Errorf("词形或标记不对：%+v", e)
	}
	if len(r.Roots) != 1 || r.Roots[0].Root != "ceiv" || strings.Join(r.Roots[0].Words, ",") != "receive,deceive" || r.Roots[0].Origin != "拉丁语" {
		t.Errorf("词根不对：%+v", r.Roots)
	}
	if r.Compare == nil || len(r.Compare.Items) != 2 || r.Compare.Intro != "这组词都有“察觉”的意思" {
		t.Errorf("辨析不对：%+v", r.Compare)
	}
	if len(r.Senses) != 2 || r.Senses[0].Pos != "v." {
		t.Errorf("没装 WordNet 时用词典自带的英文释义：%+v", r.Senses)
	}

	// 变化形式：有自己词条的、没有的都能找到原形。
	if r := lookup(t, m, "went"); r.Note != "went 是 go 的过去式" || len(r.Entries) != 2 || r.Entries[1].Word != "go" {
		t.Errorf("went：%+v", r)
	}
	if r := lookup(t, m, "perceiving"); r.Note != "perceiving 是 perceive 的现在分词" || len(r.Entries) != 1 || len(r.Roots) != 1 {
		t.Errorf("perceiving：%+v", r)
	}
	// 大小写不同是两个词，照着写的那个排前面。
	if r := lookup(t, m, "Polish"); len(r.Entries) != 2 || r.Entries[0].Word != "Polish" {
		t.Errorf("Polish：%+v", r.Entries)
	}
	if r := lookup(t, m, "polish"); r.Entries[0].Word != "polish" {
		t.Errorf("polish：%+v", r.Entries)
	}
	if r := lookup(t, m, "about-turn"); r.Entries[0].Phonetic != "əbajtˈtɜːn" {
		t.Errorf("音标：%q", r.Entries[0].Phonetic)
	}
	if r := lookup(t, m, "percieve"); r.Found || len(r.Suggest) == 0 || r.Suggest[0].Word != "perceive" {
		t.Errorf("拼错时给候选：%+v", r)
	}
	if r := lookup(t, m, "zyzzyvsa"); len(r.Suggest) == 0 || r.Suggest[0].Word != "zyzzyvas" {
		t.Errorf("没有词频的生僻词拼错了也要能找到：%+v", r.Suggest)
	}
}

func TestFixPhonetic(t *testing.T) {
	for in, want := range map[string]string{
		"'ei,bɔm":               "ˈeiˌbɔm",            // 紧跟音标字母：次重音
		",(f)θælәu'saiәni:n":    "ˌ(f)θæləuˈsaiəniːn", // 字母可以在括号里
		"æb'keiʒә, -zi:ә":       "æbˈkeiʒə, -ziːə",    // 隔开几种读音
		"ә'kju:liәt,-eitid":     "əˈkjuːliət, -eitid",
		"eәr,'eiәr":             "eər, ˈeiər",
		"si'rætәdәs,,serә'tәud": "siˈrætədəs, ˌserəˈtəud",
		"blɑ:st, blæstik":       "blɑːst, blæstik",
		".eiprai":               "ˌeiprai",
		"hәuld,":                "həuld",
	} {
		if got := fixPhonetic(in); got != want {
			t.Errorf("%q → %q，想要 %q", in, got, want)
		}
	}
}

func TestContainsWord(t *testing.T) {
	for _, c := range []struct {
		text, word string
		want       bool
	}{
		{"He said “word” twice.", "word", true},
		{"One—word—more", "word", true},
		{"‘Word’ is a word", "word", true},
		{"Don’t go", "don't", true},
		{"password words", "word", false},
		{"the 1st of May", "st", false},
		{"caféword wordé", "word", false}, // 带重音符号的也是字母
		{"我说word这个词", "word", false},      // 汉字是字母：和旧的判断一样
		{"Élan vital", "élan", true},
		{"anything", "", false},
	} {
		if got := containsWord(c.text, c.word); got != c.want {
			t.Errorf("containsWord(%q, %q) = %v", c.text, c.word, got)
		}
	}
}

// 词组、变化形式、多字词：先按索引取交集，再逐句核对。
func TestExampleIndex(t *testing.T) {
	dir := t.TempDir()
	pairs := []Example{{"Look it up before you go to bed.", "睡觉前查一下。"}, {"They look up to her.", "他们尊敬她。"}, {"I took a walk.", "我去散步，路行不远。"}, {"The bank is closed.", "银行关门了。"}}
	for i := range 3000 { // 撑开好几块
		pairs = append(pairs, Example{fmt.Sprintf("Filler sentence number %d goes here, take it.", i), fmt.Sprintf("第%d句填充的话。", i)})
	}
	if err := writeExamples(filepath.Join(dir, fileExamples), pairs); err != nil {
		t.Fatal(err)
	}
	write(t, dir, "examples.json", []byte(`{"count":1}`))
	m := New(dir, t.TempDir())
	defer m.Close()
	en := func(words ...string) string {
		list, err := m.examplesOf(keyEnglish, words, func(en, _ string) bool {
			return slices.ContainsFunc(words, func(w string) bool { return containsWord(en, w) })
		})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range list {
			out = append(out, e.En)
		}
		return strings.Join(out, "|")
	}
	if got := en("look up to"); got != "They look up to her." {
		t.Errorf("词组要连着出现：%q", got)
	}
	if got := en("take", "took"); !strings.HasPrefix(got, "I took a walk.|Filler sentence number 0 ") || strings.Count(got, "|") != maxExamples-1 {
		t.Errorf("变化形式一起找，按原来的顺序给：%q", got)
	}
	if got := en("nothing"); got != "" {
		t.Errorf("没有的词：%q", got)
	}
	zh, err := m.examplesOf(keyHan, []string{"银行"}, func(_, zh string) bool { return strings.Contains(zh, "银行") })
	if err != nil || len(zh) != 1 || zh[0].En != "The bank is closed." {
		t.Errorf("多字词：%v %v", zh, err)
	}
}

// 旧版装的例句没有索引，打开时自动换成新的，不用重新下载。
func TestUpgradeExamples(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, fileExamplesOld, gz([]byte("I am happy today.\t我今天很快乐。\n")))
	write(t, dir, "examples.json", []byte(`{"count":1}`))
	changed := make(chan struct{}, 8)
	m := New(dir, t.TempDir())
	defer m.Close()
	m.OnChange = func() { changed <- struct{}{} }
	m.Upgrade()
	<-changed
	list, err := m.examplesOf(keyEnglish, []string{"happy"}, func(string, string) bool { return true })
	if err != nil || len(list) != 1 || m.oldExamples() {
		t.Errorf("换好之后：%v %v", list, err)
	}
	if _, err := os.Stat(filepath.Join(dir, fileExamplesOld)); !os.IsNotExist(err) {
		t.Error("旧文件应当删掉")
	}
	if s := m.Status()[2]; !s.Installed || s.Error != "" {
		t.Errorf("状态：%+v", s)
	}
}

func TestUnreachableHint(t *testing.T) {
	if s := unreachable(ecdictBase + "ecdict.csv").Error(); !strings.Contains(s, "镜像") {
		t.Errorf("GitHub 上的文件可以换镜像：%s", s)
	}
	for _, p := range packs[1:] {
		if s := unreachable(p.sources[0].URL).Error(); strings.Contains(s, "镜像") || !strings.Contains(s, "导入") {
			t.Errorf("%s 换镜像没有用：%s", p.id, s)
		}
	}
}

func TestWordNetAndExamples(t *testing.T) {
	src := t.TempDir()
	m := New(t.TempDir(), t.TempDir())
	defer m.Close()
	install(t, m, "wordnet", write(t, src, "wn3.1.dict.tar.gz", wordnetTar()))
	r := lookup(t, m, "happy")
	if strings.Join(r.Synonyms, ",") != "glad,cheerful" || strings.Join(r.Antonyms, ",") != "unhappy" {
		t.Errorf("近义词、反义词不对：%+v", r)
	}
	if len(r.Senses) != 1 || r.Senses[0].Gloss != "feeling joy" || len(r.Senses[0].Examples) != 2 {
		t.Errorf("释义不对：%+v", r.Senses)
	}

	// bz2 在标准库里只能解不能压，这里直接放处理好的例句。
	if err := writeExamples(filepath.Join(m.dir, fileExamples), []Example{
		{"Unhappy people rarely laugh.", "不快乐的人很少笑。"}, {"I am happy today.", "我今天很快樂。"}, {"The word “glad”—or cheerful—fits.", "乐意很快。"},
	}); err != nil {
		t.Fatal(err)
	}
	write(t, m.dir, "examples.json", []byte(`{"count":3}`))
	m.reopen()
	if r := lookup(t, m, "glad"); len(r.Examples) != 1 {
		t.Errorf("挨着弯引号和破折号也要找到：%+v", r.Examples)
	}
	if r := lookup(t, m, "happy"); len(r.Examples) != 1 || r.Examples[0].En != "I am happy today." {
		t.Errorf("例句要按整个单词找：%+v", r.Examples)
	}
	install(t, m, "cedict", write(t, src, "cedict_1_0_ts_utf-8_mdbg.txt.gz", gz([]byte("# comment\n快樂 快乐 [kuai4 le4] /happy/joyful/\n快樂幸福 快乐幸福 [kuai4 le4 xing4 fu2] /cheerful/\n綠 绿 [lu:4] /green/variant of 菉|菉[lu4]/\n"))))
	r = lookup(t, m, "快乐")
	if !r.Found || r.Hanzi[0].Pinyin != "kuài lè" || r.Hanzi[0].Trad != "快樂" || len(r.Hanzi[0].Defs) != 2 || r.Hanzi[0].Defs[1].Text != "joyful" {
		t.Errorf("汉英词条不对：%+v", r.Hanzi)
	}
	if len(r.Examples) != 2 || r.Examples[1].Zh != "我今天很快樂。" {
		t.Errorf("查简体也要找到繁体的例句：%+v", r.Examples)
	}
	if len(r.Suggest) != 1 || r.Suggest[0].Word != "快乐幸福" {
		t.Errorf("以它开头的词：%+v", r.Suggest)
	}
	if r := lookup(t, m, "很快"); r.Found || len(r.Examples) != 0 {
		t.Errorf("词典里没有的词不用找例句：%+v", r)
	}
	if r := lookup(t, m, "綠"); r.Hanzi[0].Pinyin != "lǜ" || r.Hanzi[0].Defs[1].Text != "variant of 菉(lù)" || r.Hanzi[0].Defs[1].Say != "" {
		t.Errorf("绿：%+v", r.Hanzi)
	}
}

func TestCleanQuery(t *testing.T) {
	for in, want := range map[string]string{
		"hello":      "hello|en",
		"look up to": "look up to|en",
		"don’t":      "don't|en",
		"，苹果。":       "苹果|zh",
		"The quick brown fox jumps over the lazy dog": "The quick brown fox jumps over the lazy dog|",
		"a := foo(b)": "a := foo(b|",
		"こんにちは":       "こんにちは|",
		"":            "|",
	} {
		q, kind := CleanQuery(in)
		if q+"|"+kind != want {
			t.Errorf("%q → %q，想要 %q", in, q+"|"+kind, want)
		}
	}
}

func TestTableAcrossBlocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.tbl")
	var records []Record
	for i := range 20000 {
		records = append(records, Record{fmt.Sprintf("k%06d", i), strings.Repeat("v", i%40)})
	}
	for range 3000 {
		records = append(records, Record{"k010000", "same"})
	}
	if err := writeTable(path, records); err != nil {
		t.Fatal(err)
	}
	tb, err := openTable(path)
	if err != nil {
		t.Fatal(err)
	}
	defer tb.close()
	if len(tb.blocks) < 3 || tb.count != 23000 {
		t.Fatalf("块数 %d，条数 %d", len(tb.blocks), tb.count)
	}
	for _, i := range []int{0, 1, 9999, 10001, 19999} {
		if v, _ := tb.get(fmt.Sprintf("k%06d", i)); len(v) != 1 || len(v[0]) != i%40 {
			t.Errorf("k%06d → %v", i, v)
		}
	}
	if v, _ := tb.get("k010000"); len(v) != 3001 {
		t.Errorf("同一个键的记录要全部给出：%d", len(v))
	}
	if v, _ := tb.get("zzz"); v != nil {
		t.Errorf("没有的键：%v", v)
	}
	n := 0
	_ = tb.prefix("k0001", 1000, func(Record) { n++ })
	if n != 100 {
		t.Errorf("前缀 k0001 应有 100 条，得到 %d", n)
	}
	// 截断的文件要报损坏，不能崩。
	data, _ := os.ReadFile(path)
	_ = os.WriteFile(path+"2", data[:len(data)/2], 0o644)
	if _, err := openTable(path + "2"); err == nil {
		t.Error("截断的文件应当打不开")
	}
}

func TestDownloadResumeAndVerify(t *testing.T) {
	body := bytes.Repeat([]byte("0123456789"), 60000)
	sum := sha256.Sum256(body)
	calls, ranges := 0, 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch {
		case strings.HasPrefix(r.URL.Path, "/bad"): // 镜像给了别的内容
			w.Write([]byte("<html>not found</html>"))
		case r.Header.Get("Range") == "": // 第一次传到一半断开
			w.Header().Set("Content-Length", fmt.Sprint(len(body)))
			w.Write(body[:len(body)/2])
			panic(http.ErrAbortHandler)
		default:
			ranges++
			http.ServeContent(w, r, "x", time.Time{}, bytes.NewReader(body))
		}
	}))
	defer srv.Close()
	m := New(t.TempDir(), t.TempDir())
	defer m.Close()
	src := Source{Name: "f", URL: srv.URL + "/f", Size: int64(len(body)), sha256: hex.EncodeToString(sum[:])}
	path := filepath.Join(t.TempDir(), "f")
	var last int64
	if err := m.download(context.Background(), src, path, func(n int64) { last = n }); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, body) || ranges != 1 || last != int64(len(body)) {
		t.Errorf("断点续传不对：%d 字节，续传 %d 次，进度 %d", len(got), ranges, last)
	}
	// 镜像内容不对，换下一个地址。
	m.Resolve = func(u string) []string { return []string{srv.URL + "/bad", u} }
	_ = os.Remove(path)
	if err := m.download(context.Background(), src, path, func(int64) {}); err != nil {
		t.Errorf("镜像不对时应当换原地址：%v", err)
	}
}

func TestInstallLifecycle(t *testing.T) {
	m := New(t.TempDir(), t.TempDir())
	defer m.Close()
	bad := write(t, t.TempDir(), "ecdict.csv", []byte("a,b\n1,2\n"))
	if err := m.Import("ecdict", []string{"/x/other.csv"}, nil); err == nil || !strings.Contains(err.Error(), "ecdict.csv") {
		t.Errorf("缺文件要说清楚：%v", err)
	}
	ch := make(chan error, 1)
	m.buildMu.Lock() // 前面还有别的词库在处理
	phase := make(chan string, 16)
	m.OnChange = func() { phase <- m.Status()[0].Phase }
	if err := m.Import("ecdict", []string{bad}, func(err error) { ch <- err }); err != nil {
		t.Fatal(err)
	}
	if p := <-phase; p != "wait" {
		t.Errorf("一开始导入就要通知界面：%q", p)
	}
	m.buildMu.Unlock()
	if err := <-ch; err == nil {
		t.Error("格式不对应当报错")
	}
	if s := m.Status()[0]; s.Installed || s.Error == "" || s.Phase != "" {
		t.Errorf("失败之后的状态：%+v", s)
	}
	install(t, m, "ecdict", write(t, t.TempDir(), "ecdict.csv", []byte(ecdictCSV)))
	if s := m.Status()[0]; !s.Installed || s.Count != 7 || s.Error != "" || s.Bytes == 0 {
		t.Errorf("装好之后的状态：%+v", s)
	}
	// 再装一次坏的，原来的词典还在。
	_ = m.Import("ecdict", []string{bad}, func(err error) { ch <- err })
	<-ch
	if r := lookup(t, m, "go"); !r.Found {
		t.Error("更新失败不能丢掉原来的词典")
	}
	if err := m.Remove("ecdict"); err != nil || m.Ready() || m.Status()[0].Installed {
		t.Errorf("删除：%v", err)
	}
	if left, _ := os.ReadDir(m.dir); len(left) != 0 {
		t.Errorf("删除之后还剩：%v", left)
	}
}

// 用真实的数据文件跑一遍：POCKET_DICT_SRC=目录 go test ./internal/dict -run Real -v
func TestRealData(t *testing.T) {
	src := os.Getenv("POCKET_DICT_SRC")
	if src == "" {
		t.Skip("没有设置 POCKET_DICT_SRC")
	}
	dir := os.Getenv("POCKET_DICT_OUT")
	if dir == "" {
		dir = t.TempDir()
	}
	m := New(dir, t.TempDir())
	defer m.Close()
	for _, p := range packs {
		var files []string
		for _, s := range p.sources {
			files = append(files, filepath.Join(src, s.Name))
		}
		start := time.Now()
		install(t, m, p.id, files...)
		t.Logf("%s 处理用时 %v", p.id, time.Since(start).Round(time.Millisecond))
	}
	for _, s := range m.Status() {
		t.Logf("%s：%d 条，%.1f MB", s.Name, s.Count, float64(s.Bytes)/1e6)
	}
	for _, q := range []string{"perceive", "went", "left", "look up to", "serendipity", "happy", "recieve", "perspicacious", "银行", "高兴", "打"} {
		start := time.Now()
		r := lookup(t, m, q)
		took := time.Since(start)
		t.Logf("== %s（%v）found=%v note=%q 词条=%d 汉字=%d 义项=%d 近义=%v 反义=%v 词根=%d 辨析=%v 例句=%d 候选=%v", q, took.Round(time.Millisecond), r.Found, r.Note, len(r.Entries), len(r.Hanzi), len(r.Senses), r.Synonyms, r.Antonyms, len(r.Roots), r.Compare != nil, len(r.Examples), r.Suggest)
		if len(r.Entries) > 0 {
			t.Logf("   %+v", r.Entries[0])
		}
		if len(r.Examples) > 0 {
			t.Logf("   %+v", r.Examples[0])
		}
		if len(r.Roots) > 0 {
			t.Logf("   %+v", r.Roots[0])
		}
		if len(r.Hanzi) > 0 {
			t.Logf("   %+v", r.Hanzi[0])
		}
	}
}

// 中文词的释义是英文：要能朗读英文，也要有音标。
func TestChineseDefPhonetics(t *testing.T) {
	src := t.TempDir()
	m := New(t.TempDir(), t.TempDir())
	defer m.Close()
	install(t, m, "cedict", write(t, src, "cedict_1_0_ts_utf-8_mdbg.txt.gz", gz([]byte("察覺 察觉 [cha2 jue2] /to perceive; to go (somewhere); blorp/to go perceive/CL:個|个[ge4],次[ci4]/\n"))))
	if d := lookup(t, m, "察觉").Hanzi[0].Defs[0]; d.Say != "to perceive; to go; blorp" || len(d.Words) != 0 {
		t.Errorf("没装英汉词典时照样能朗读：%+v", d)
	}
	install(t, m, "ecdict", write(t, src, "ecdict.csv", []byte(ecdictCSV)))
	defs := lookup(t, m, "察觉").Hanzi[0].Defs
	if w := defs[0].Words; len(w) != 2 || w[0] != (Word{"to perceive", "pəˈsiːv"}) || w[1] != (Word{"to go", "ɡəu"}) {
		t.Errorf("音标：%+v", defs[0])
	}
	if defs[2].Text != "量词：个(gè)、次(cì)" || defs[2].Say != "" {
		t.Errorf("量词不用朗读：%+v", defs[2])
	}
	for in, want := range map[string]string{"Perceive.": "pəˈsiːv", "go perceive": "ɡəu pəˈsiːv", "go blorp": "", "察觉": "", "go go go go go": ""} {
		if got := m.Phonetic(in); got != want {
			t.Errorf("Phonetic(%q) = %q，想要 %q", in, got, want)
		}
	}
}
