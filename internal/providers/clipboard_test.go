package providers

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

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
