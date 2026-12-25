package providers

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/store"
)

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		img.Set(x, 0, color.NRGBA{uint8(x), 0, 0, 255})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestClipboardPutAndEntries(t *testing.T) {
	cfg := store.DefaultConfig()
	c := &Clipboard{Config: func() *store.Config { return cfg }, Source: &fakeClip{}, Dir: t.TempDir()}
	c.Load()
	now := time.Now()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(c.Put(ClipEntry{Text: "会议纪要", App: "备忘录", AppPath: "/Applications/Notes.app", Time: now.Add(-3 * time.Minute)}, nil))
	must(c.Put(ClipEntry{Files: []string{"/tmp/a.pdf"}, Time: now.Add(-2 * time.Minute)}, nil))
	must(c.Put(ClipEntry{Time: now.Add(-time.Minute)}, pngOf(t, 1200, 300)))

	all := c.Entries("", "", 0)
	if len(all) != 3 || all[0].Kind != "image" || all[0].W != 1200 || all[0].H != 300 {
		t.Fatalf("新的在前，图片带尺寸：%+v", all)
	}
	if all[2].App != "备忘录" || all[2].AppPath != "/Applications/Notes.app" || all[2].Lines != 1 || all[2].Chars != 4 {
		t.Errorf("文字带来源和字数：%+v", all[2])
	}
	c.ToggleFavorite(all[2].ID)
	if got := c.Entries("", "favorite", 0); len(got) != 1 || got[0].Text != "会议纪要" {
		t.Errorf("只看收藏的：%+v", got)
	}
	if got := c.Entries("", "", 0); got[0].Text != "会议纪要" {
		t.Errorf("收藏的排最前：%+v", got[0])
	}
	if got := c.Entries("备忘", "", 0); len(got) != 1 || got[0].Text != "会议纪要" {
		t.Errorf("按来源应用搜：%+v", got)
	}

	// 同样的内容又从别处复制了一次：提到最前，收藏、备注和最早的来源都留着。
	c.SetNote(all[2].ID, "周会")
	must(c.Put(ClipEntry{Text: "会议纪要", App: "Yojigen Pocket"}, nil))
	if got := c.Entries("", "", 0)[0]; got.App != "备忘录" || !got.Favorite || got.Note != "周会" {
		t.Errorf("重复复制：%+v", got)
	}

	// 删掉图片时连缩略图一起删。
	img := c.Entries("", "image", 0)[0]
	path := img.Image
	thumb, err := ClipThumb(path)
	must(err)
	if thumb != ClipThumbPath(path) {
		t.Fatalf("大图要做缩略图：%s", thumb)
	}
	c.Remove(img.ID)
	for _, p := range []string{path, thumb} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("没删干净：%s", p)
		}
	}
}

func TestClipThumb(t *testing.T) {
	dir := t.TempDir()
	big, small := dir+"/big.png", dir+"/small.png"
	if err := os.WriteFile(big, pngOf(t, 2000, 500), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(small, pngOf(t, 40, 30), 0o600); err != nil {
		t.Fatal(err)
	}
	thumb, err := ClipThumb(big)
	if err != nil || !strings.HasSuffix(thumb, ".thumb.png") {
		t.Fatalf("%s %v", thumb, err)
	}
	if w, h := imageSize(thumb); w != ClipThumbSize || h != 160 {
		t.Errorf("按比例缩到最长边 %d：%d×%d", ClipThumbSize, w, h)
	}
	if again, _ := ClipThumb(big); again != thumb {
		t.Errorf("第二次直接用做好的：%s", again)
	}
	if got, _ := ClipThumb(small); got != small {
		t.Errorf("小图不另做：%s", got)
	}
	if _, err := ClipThumb(dir + "/none.png"); err == nil {
		t.Error("不存在的图片应报错")
	}
	for _, c := range [][4]int{{100, 50, 640, 0}, {1280, 640, 640, 320}, {300, 3000, 64, 300}} {
		w, h := thumbFit(c[0], c[1], 640)
		if c[3] == 0 && (w != c[0] || h != c[1]) || c[3] != 0 && (w > 640 || h > 640) {
			t.Errorf("thumbFit(%d,%d)=%d×%d", c[0], c[1], w, h)
		}
	}
}

func TestClipboardFavorites(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.Clipboard.MaxItems = 2
	cfg.Clipboard.MaxDays = 30
	c := &Clipboard{Config: func() *store.Config { return cfg }, Source: &fakeClip{}, Dir: t.TempDir()}
	c.Load()
	now := time.Now()
	put := func(text string, ago time.Duration) string {
		t.Helper()
		if err := c.Put(ClipEntry{Text: text, Time: now.Add(-ago)}, nil); err != nil {
			t.Fatal(err)
		}
		return hashText("text:" + text)
	}
	texts := func(kind string) string {
		var out []string
		for _, v := range c.Entries("", kind, 0) {
			out = append(out, v.Text)
		}
		return strings.Join(out, ",")
	}
	old := put("二十天前的", 20*24*time.Hour)
	if !c.ToggleFavorite(old) {
		t.Fatal("应该收藏上了")
	}
	c.SetNote(put("服务器地址", 3*time.Hour), "  测试环境  ")
	put("a", 2*time.Hour)
	put("b", time.Hour)
	// 两条收藏不占条数：普通的还能留两条。
	if got := texts(""); got != "服务器地址,二十天前的,b,a" {
		t.Errorf("收藏不占条数：%s", got)
	}
	if got := c.Entries("测试", "", 0); len(got) != 1 || got[0].Note != "测试环境" || !got[0].Favorite {
		t.Errorf("写备注同时收藏，备注能搜到：%+v", got)
	}
	if got := c.Entries("csh", "", 0); len(got) != 1 || got[0].Text != "服务器地址" {
		t.Errorf("备注支持拼音：%+v", got)
	}
	// 取消收藏：从现在重新算，排到最前，不会因为是二十天前复制的马上被清掉；超出的条数淘汰最旧的。
	if c.ToggleFavorite(old) {
		t.Fatal("应该取消了")
	}
	if got := texts(""); got != "服务器地址,二十天前的,b" {
		t.Errorf("取消收藏后：%s", got)
	}
	if got := c.Entries("", "", 0)[1]; time.Since(time.UnixMilli(got.Time)) > time.Minute {
		t.Errorf("取消收藏要刷新时间：%+v", got)
	}
	c.SetNote(c.Entries("服务器", "", 0)[0].ID, "")
	if got := c.Entries("服务器", "", 0)[0]; got.Note != "" || !got.Favorite {
		t.Errorf("清掉备注不影响收藏：%+v", got)
	}
	// 按时间段列出
	if got := c.EntriesBetween("", "", now.Add(-90*time.Minute), now.Add(time.Minute), 0); len(got) != 2 {
		t.Errorf("只列一段时间里的：%+v", got)
	}
	// 老的存盘文件里 pinned 就是收藏。
	if err := c.Flush(); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(c.file())
	if !strings.Contains(string(raw), `"pinned":true`) {
		t.Errorf("存盘沿用 pinned：%s", raw)
	}
}

// countingClip 记下内容被读了几次：被忽略的应用复制的东西一次都不该读。
type countingClip struct {
	fakeClip
	reads int
}

func (f *countingClip) ReadText() string  { f.reads++; return f.fakeClip.ReadText() }
func (f *countingClip) ReadImage() []byte { f.reads++; return f.fakeClip.ReadImage() }

func TestClipboardIgnoredAppImageNeverSaved(t *testing.T) {
	front := platform.FrontApp()
	if front.Name == "" {
		t.Skip("这个环境拿不到前台应用")
	}
	cfg := store.DefaultConfig()
	cfg.Clipboard.Images = true
	cfg.Clipboard.IgnoreApps = []string{strings.ToUpper(front.Name)} // 不分大小写
	src := &countingClip{fakeClip: fakeClip{image: pngOf(t, 5, 5)}}
	c := &Clipboard{Config: func() *store.Config { return cfg }, Source: src, Dir: t.TempDir()}
	_ = c.Load()
	c.capture()
	if src.reads != 0 {
		t.Errorf("被忽略的应用复制的内容不该去读，读了 %d 次", src.reads)
	}
	if files, _ := os.ReadDir(filepath.Join(c.Dir, "clipboard")); len(files) != 0 {
		t.Errorf("被忽略的图片不该存到磁盘：%v", files)
	}
	if got := c.Entries("", "", 0); len(got) != 0 {
		t.Errorf("历史里不该有它：%+v", got)
	}
}

func TestClipboardBrokenHistoryIsBackedUp(t *testing.T) {
	cfg := store.DefaultConfig()
	c := &Clipboard{Config: func() *store.Config { return cfg }, Source: &fakeClip{}, Dir: t.TempDir()}
	original := `["incomplete"`
	if err := os.WriteFile(c.file(), []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.Load(); err == nil {
		t.Fatal("损坏的历史应返回错误（写日志用）")
	}
	backups, _ := filepath.Glob(c.file() + ".broken-*")
	if len(backups) != 1 {
		t.Fatalf("应留一份备份：%v", backups)
	}
	if data, _ := os.ReadFile(backups[0]); string(data) != original {
		t.Fatalf("备份内容变了：%q", data)
	}
	if err := c.Put(ClipEntry{Text: "新的一条"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Flush(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(backups[0]); string(data) != original {
		t.Fatalf("保存新历史后备份被改了：%q", data)
	}
}

func TestClipboardUnreadableHistoryNotOverwritten(t *testing.T) {
	cfg := store.DefaultConfig()
	c := &Clipboard{Config: func() *store.Config { return cfg }, Source: &fakeClip{}, Dir: t.TempDir()}
	// 历史文件的位置是个文件夹：读得到错误、又不是「不存在」，模拟没有权限之类的情况。
	if err := os.MkdirAll(filepath.Join(c.file(), "keep"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := c.Load(); err == nil {
		t.Fatal("读不出来应返回错误")
	}
	if err := c.Flush(); err == nil {
		t.Fatal("读不出来的历史不该被写回")
	}
	if info, err := os.Stat(filepath.Join(c.file(), "keep")); err != nil || !info.IsDir() {
		t.Fatalf("原来的东西被动了：%v", err)
	}
}

func TestClipboardEmptyHistorySavesArray(t *testing.T) {
	cfg := store.DefaultConfig()
	c := &Clipboard{Config: func() *store.Config { return cfg }, Source: &fakeClip{}, Dir: t.TempDir()}
	_ = c.Load()
	if err := c.Flush(); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(c.file()); string(data) != "[]" {
		t.Fatalf("空历史应存成 []，得到 %q", data)
	}
}

func TestClipboardRemovesOrphanImagesOnLoad(t *testing.T) {
	cfg := store.DefaultConfig()
	dir := t.TempDir()
	c := &Clipboard{Config: func() *store.Config { return cfg }, Source: &fakeClip{}, Dir: dir}
	_ = c.Load()
	if err := c.Put(ClipEntry{}, pngOf(t, 4, 4)); err != nil {
		t.Fatal(err)
	}
	if err := c.Flush(); err != nil {
		t.Fatal(err)
	}
	kept := c.Entries("", "", 0)[0]
	imgDir := filepath.Join(dir, "clipboard")
	thumb := filepath.Base(ClipThumbPath(filepath.Join(imgDir, kept.ID+".png")))
	for _, name := range []string{"orphan.png", "orphan.thumb.png", thumb} {
		if err := os.WriteFile(filepath.Join(imgDir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c2 := &Clipboard{Config: func() *store.Config { return cfg }, Source: &fakeClip{}, Dir: dir}
	if err := c2.Load(); err != nil {
		t.Fatal(err)
	}
	var names []string
	files, _ := os.ReadDir(imgDir)
	for _, f := range files {
		names = append(names, f.Name())
	}
	if len(names) != 2 || !slices.Contains(names, kept.ID+".png") || !slices.Contains(names, thumb) {
		t.Fatalf("应只剩历史里的图片和它的缩略图：%v", names)
	}
}

func TestClipboardRecentClearedOnRemoveAndClear(t *testing.T) {
	cfg := store.DefaultConfig()
	src := &fakeClip{}
	c := &Clipboard{Config: func() *store.Config { return cfg }, Source: src, Dir: t.TempDir()}
	_ = c.Load()
	copyText := func(s string) string {
		src.text = s
		e := c.read(cfg)
		c.mu.Lock()
		recent := *e
		c.last = &recent
		c.mu.Unlock()
		c.add(e, cfg)
		return e.ID
	}
	id := copyText("刚复制的密码")
	c.Remove(id)
	if got := c.Recent(time.Minute); got != nil {
		t.Fatalf("删掉的这条不该再被带入：%+v", got)
	}
	copyText("又复制了一段")
	c.Clear()
	if got := c.Recent(time.Minute); got != nil {
		t.Fatalf("清空后不该再带入：%+v", got)
	}
}

func TestClipboardPruneWithoutNewCopy(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.Clipboard.MaxDays = 30
	c := &Clipboard{Config: func() *store.Config { return cfg }, Source: &fakeClip{}, Dir: t.TempDir()}
	_ = c.Load()
	if err := c.Put(ClipEntry{Text: "十天前", Time: time.Now().AddDate(0, 0, -10)}, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Put(ClipEntry{Text: "收藏的老记录", Time: time.Now().AddDate(0, 0, -10)}, nil); err != nil {
		t.Fatal(err)
	}
	for _, e := range c.Entries("", "", 0) {
		if e.Text == "收藏的老记录" {
			c.ToggleFavorite(e.ID)
		}
	}
	cfg.Clipboard.MaxDays = 1
	c.Prune()
	got := c.Entries("", "", 0)
	if len(got) != 1 || got[0].Text != "收藏的老记录" {
		t.Fatalf("改短保留天数后应马上清掉过期的，收藏的留下：%+v", got)
	}
	// 重新加载时也按保留天数清理。
	if err := c.Put(ClipEntry{Text: "又一条十天前的", Time: time.Now().AddDate(0, 0, -10)}, nil); err != nil {
		t.Fatal(err)
	}
	cfg.Clipboard.MaxDays = 30
	if err := c.Flush(); err != nil {
		t.Fatal(err)
	}
	cfg.Clipboard.MaxDays = 1
	c2 := &Clipboard{Config: func() *store.Config { return cfg }, Source: &fakeClip{}, Dir: c.Dir}
	if err := c2.Load(); err != nil {
		t.Fatal(err)
	}
	if got := c2.Entries("", "", 0); len(got) != 1 {
		t.Fatalf("加载时应清掉过期的：%+v", got)
	}
}

func TestTruncateBytesKeepsRunes(t *testing.T) {
	head := strings.Repeat("a", 9)
	for _, tail := range []string{"好", "如", "😀"} {
		got := truncateBytes(head+tail+"bc", 10)
		if !utf8.ValidString(got) || got != head {
			t.Errorf("截断 %q：得到 %q", tail, got)
		}
	}
	if got := truncateBytes("短", 10); got != "短" {
		t.Errorf("不超长不截：%q", got)
	}
	if got := truncateBytes(strings.Repeat("a", 10), 10); len(got) != 10 {
		t.Errorf("刚好到上限不截：%d", len(got))
	}
}

func TestClipboardPruneClearsLastAndLongTextDistinctIDs(t *testing.T) {
	cfg := store.DefaultConfig()
	cfg.Clipboard.MaxItems = 1
	c := &Clipboard{Config: func() *store.Config { return cfg }, Source: &fakeClip{}, Dir: t.TempDir()}
	_ = c.Load()

	first := &ClipEntry{ID: hashText("text:first"), Kind: "text", Text: "first", Time: time.Now().Add(-time.Minute)}
	c.mu.Lock()
	recent := *first
	c.last = &recent
	c.mu.Unlock()
	c.add(first, cfg)

	// 再加一条触发 MaxItems=1 淘汰 first：c.last 必须同步清空，不能残留已淘汰记录
	second := &ClipEntry{ID: hashText("text:second"), Kind: "text", Text: "second", Time: time.Now()}
	c.add(second, cfg)

	c.mu.RLock()
	last := c.last
	c.mu.RUnlock()
	if last != nil {
		t.Fatalf("pruned recent entry should be cleared from c.last, got %+v", last)
	}

	// 两条超过 1 MiB 且前 1 MiB 相同的文本必须算出不同 ID，不能误去重
	cfg.Clipboard.MaxItems = 10
	prefix := strings.Repeat("x", maxClipText)
	if err := c.Put(ClipEntry{Text: prefix + "A"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := c.Put(ClipEntry{Text: prefix + "B"}, nil); err != nil {
		t.Fatal(err)
	}
	got := c.Entries("", "text", 10)
	if len(got) < 3 {
		t.Fatalf("distinct >1MiB entries should not collide on prefix hash, got %d entries", len(got))
	}
}
