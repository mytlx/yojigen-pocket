package platform

import (
	"testing"

	"github.com/ebitengine/purego"
)

func TestDisplayWindowsOnThisMac(t *testing.T) {
	if err := loadScreen(); err != nil {
		t.Skip(err)
	}
	cg, _ := purego.Dlopen(coreGraphicsPath, purego.RTLD_NOW)
	var mainDisplay func() uint32
	purego.RegisterLibFunc(&mainDisplay, cg, "CGMainDisplayID")
	id := mainDisplay()
	area := cgDisplayBounds(id)
	if area.W <= 0 {
		t.Skip("没有接显示器")
	}
	width := int(area.W) * 2
	for _, r := range DisplayWindows(int64(id), width) {
		if r.Min.X < 0 || r.Min.Y < 0 || r.Max.X > width || r.Max.Y > int(area.H)*2 || r.Empty() {
			t.Errorf("窗口的位置超出了显示器：%v（%v）", r, area)
		}
	}
	t.Logf("主屏 %v，%d 个窗口", area, len(DisplayWindows(int64(id), width)))
}
