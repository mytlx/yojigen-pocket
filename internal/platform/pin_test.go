package platform

import (
	"math"
	"testing"
)

func alphaAt(px []byte, w, x, y int) uint8 { return px[(y*w+x)*4+3] }

func TestDrawFrameSquare(t *testing.T) {
	w, h, th := 40, 30, 4
	px := drawFrame(w, h, th, 0, 0x22, 0x88, 0xff, 255)
	for _, p := range [][2]int{{0, 0}, {39, 29}, {3, 15}, {20, 3}, {36, 15}, {20, 26}} {
		if a := alphaAt(px, w, p[0], p[1]); a != 255 {
			t.Errorf("边框上 %v 的不透明度是 %d，应该是 255", p, a)
		}
	}
	for _, p := range [][2]int{{4, 4}, {20, 15}, {35, 25}} {
		if a := alphaAt(px, w, p[0], p[1]); a != 0 {
			t.Errorf("中间 %v 应该全透明，不透明度是 %d", p, a)
		}
	}
	// BGRA，颜色不透明时原样
	i := (15*w + 1) * 4
	if px[i] != 0xff || px[i+1] != 0x88 || px[i+2] != 0x22 {
		t.Errorf("颜色是 %x %x %x", px[i], px[i+1], px[i+2])
	}
}

func TestDrawFrameRoundedAndTranslucent(t *testing.T) {
	w, h, th := 60, 50, 4
	px := drawFrame(w, h, th, 12, 200, 100, 0, 128)
	if a := alphaAt(px, w, 0, 0); a != 0 {
		t.Errorf("圆角外面的角应该透明，不透明度是 %d", a)
	}
	if a := alphaAt(px, w, w-1, h-1); a != 0 {
		t.Errorf("右下角圆角外面应该透明，不透明度是 %d", a)
	}
	// 直边上：一半透明，颜色按透明度预乘
	i := (25*w + 1) * 4
	if a := px[i+3]; a < 126 || a > 130 {
		t.Errorf("半透明的边不透明度是 %d", a)
	}
	if r := px[i+2]; r < 98 || r > 102 {
		t.Errorf("预乘后的红色是 %d，应该约 100", r)
	}
	// 圆角那一段也画上了（四个角都要有，右边的不能被跳过）
	for _, p := range [][2]int{{4, 4}, {w - 5, 4}, {4, h - 5}, {w - 5, h - 5}} {
		if a := alphaAt(px, w, p[0], p[1]); a == 0 {
			t.Errorf("圆角处 %v 没有画上", p)
		}
	}
	// 四个角对称
	for y := 0; y < 14; y++ {
		for x := 0; x < 14; x++ {
			a, b := alphaAt(px, w, x, y), alphaAt(px, w, w-1-x, y)
			c, d := alphaAt(px, w, x, h-1-y), alphaAt(px, w, w-1-x, h-1-y)
			if a != b || a != c || a != d {
				t.Fatalf("角上 (%d,%d) 不对称：%d %d %d %d", x, y, a, b, c, d)
			}
		}
	}
	if a := alphaAt(px, w, 30, 25); a != 0 {
		t.Errorf("中间应该透明，不透明度是 %d", a)
	}
}

func TestFrameGeometry(t *testing.T) {
	win := rectI{100, 50, 800, 600}
	st := PinStyle{Thickness: 4, Rounded: true}
	f, th, r := frameGeometry(win, st, 1.5, false, true)
	if th != 6 || f != (rectI{94, 44, 812, 612}) || r != 18 {
		t.Errorf("150%% 缩放的圆角窗口：%v %d %v", f, th, r)
	}
	f, th, r = frameGeometry(win, st, 1, true, true)
	if f != win || th != 4 || r != 0 {
		t.Errorf("最大化的窗口画在里面一圈、直角：%v %d %v", f, th, r)
	}
	_, _, r = frameGeometry(win, st, 1, false, false)
	if r != 0 {
		t.Errorf("Windows 10 的窗口是直角：%v", r)
	}
	_, th, _ = frameGeometry(win, PinStyle{Thickness: 0}, 1, false, false)
	if th != 1 {
		t.Errorf("粗细至少 1 像素：%d", th)
	}
}

func TestRoundRectDist(t *testing.T) {
	if d := roundRectDist(5, 5, 0, 0, 10, 10, 0); d != -5 {
		t.Errorf("中心到边：%v", d)
	}
	if d := roundRectDist(0, 0, 0, 0, 10, 10, 4); math.Abs(d-(math.Sqrt2*4-4)) > 1e-9 {
		t.Errorf("圆角外的角：%v", d)
	}
}

func TestParseHexColorAndExclude(t *testing.T) {
	if r, g, b, ok := ParseHexColor("#0a8"); !ok || r != 0 || g != 0xaa || b != 0x88 {
		t.Errorf("#0a8 → %d %d %d %v", r, g, b, ok)
	}
	if _, _, _, ok := ParseHexColor("red"); ok {
		t.Error("red 不是十六进制颜色")
	}
	if !pinExcluded("Gw2-64.exe", []string{" gw2-64 "}) || pinExcluded("notepad.exe", []string{"gw2-64.exe"}) || pinExcluded("", []string{""}) {
		t.Error("排除列表按进程名比较，不分大小写，.exe 可写可不写")
	}
}
