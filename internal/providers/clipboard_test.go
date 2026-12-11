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
	c.TogglePin(all[2].ID)
	if got := c.Entries("", "pinned", 0); len(got) != 1 || got[0].Text != "会议纪要" {
		t.Errorf("只看置顶的：%+v", got)
	}
	if got := c.Entries("", "", 0); got[0].Text != "会议纪要" {
		t.Errorf("置顶的排最前：%+v", got[0])
	}
	if got := c.Entries("备忘", "", 0); len(got) != 1 || got[0].Text != "会议纪要" {
		t.Errorf("按来源应用搜：%+v", got)
	}

	// 同样的内容又从别处复制了一次：提到最前，置顶和最早的来源都留着。
	must(c.Put(ClipEntry{Text: "会议纪要", App: "Yojigen Pocket"}, nil))
	if got := c.Entries("", "", 0)[0]; got.App != "备忘录" || !got.Pinned {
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
