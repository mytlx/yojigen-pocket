package main

import (
	"testing"

	"github.com/egoist/mygo"

	"yojigen-pocket/internal/store"
)

func TestCalcOverlayBounds(t *testing.T) {
	wa := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}
	cfg := store.ClipboardConfig{DrawerWidth: 360, CaretWidth: 360, CaretHeight: 460}

	// 贴边模式：0px 真贴边，高度铺满工作区
	right := calcOverlayBounds("drawer-right", wa, mygo.Point{X: 500, Y: 500}, cfg)
	if right.Width != 360 || right.Height != 1040 || right.X != 1560 || right.Y != 0 {
		t.Fatalf("drawer-right 应 0px 贴齐右上右下：%+v", right)
	}

	left := calcOverlayBounds("drawer-left", wa, mygo.Point{X: 500, Y: 500}, cfg)
	if left.Width != 360 || left.Height != 1040 || left.X != 0 || left.Y != 0 {
		t.Fatalf("drawer-left 应 0px 贴齐左上左下：%+v", left)
	}

	custom := store.ClipboardConfig{DrawerWidth: 480, CaretWidth: 420, CaretHeight: 520}
	rightCustom := calcOverlayBounds("drawer-right", wa, mygo.Point{}, custom)
	if rightCustom.Width != 480 || rightCustom.X != 1440 || rightCustom.Y != 0 || rightCustom.Height != 1040 {
		t.Fatalf("drawer-right 自定义宽度不对：%+v", rightCustom)
	}

	caretNormal := calcOverlayBounds("caret", wa, mygo.Point{X: 400, Y: 300}, cfg)
	if caretNormal.X != 408 || caretNormal.Y != 312 || caretNormal.Width != 360 || caretNormal.Height != 460 {
		t.Fatalf("caret 常规位置不对：%+v", caretNormal)
	}

	caretCustom := calcOverlayBounds("caret", wa, mygo.Point{X: 400, Y: 300}, custom)
	if caretCustom.Width != 420 || caretCustom.Height != 520 {
		t.Fatalf("caret 自定义尺寸不对：%+v", caretCustom)
	}

	// 底部空间不足时应自动翻到锚点上方，右边超出时夹紧到工作区内留 12px。
	caretFlip := calcOverlayBounds("caret", wa, mygo.Point{X: 1850, Y: 900}, cfg)
	if caretFlip.X != 1920-360-12 {
		t.Fatalf("caret 右边应夹紧：%+v", caretFlip)
	}
	if caretFlip.Y != 900-460-12 {
		t.Fatalf("caret 底部不足应向上翻转：%+v", caretFlip)
	}

	// 极小屏幕夹紧测试
	smallWA := mygo.Rectangle{X: 0, Y: 0, Width: 300, Height: 400}
	small := calcOverlayBounds("caret", smallWA, mygo.Point{X: 10, Y: 10}, cfg)
	if small.X < 12 || small.Y < 12 || small.Width > 276 || small.Height > 376 {
		t.Fatalf("小屏夹紧不对：%+v", small)
	}
}

func TestCalcOverlayResize(t *testing.T) {
	wa := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}

	// 右侧贴边只能拖西边，且贴死右边/上下
	drOrigin := mygo.Rectangle{X: 1560, Y: 0, Width: 360, Height: 1040}
	if got := calcOverlayResize("drawer-right", drOrigin, wa, "w", -100, 50); got.Width != 460 || got.X != 1460 || got.Y != 0 || got.Height != 1040 {
		t.Fatalf("drawer-right 拉宽不对：%+v", got)
	}
	if got := calcOverlayResize("drawer-right", drOrigin, wa, "w", 500, 0); got.Width != 280 || got.X != 1640 {
		t.Fatalf("drawer-right 最小宽度夹紧不对：%+v", got)
	}
	if got := calcOverlayResize("drawer-right", drOrigin, wa, "w", -900, 0); got.Width != 640 || got.X != 1280 {
		t.Fatalf("drawer-right 最大宽度夹紧不对：%+v", got)
	}
	if got := calcOverlayResize("drawer-right", drOrigin, wa, "e", 100, 0); got != drOrigin {
		t.Fatalf("drawer-right 非内侧边应忽略：%+v", got)
	}

	// 左侧贴边只能拖东边，且贴死左边/上下
	dlOrigin := mygo.Rectangle{X: 0, Y: 0, Width: 360, Height: 1040}
	if got := calcOverlayResize("drawer-left", dlOrigin, wa, "e", 80, -30); got.Width != 440 || got.X != 0 || got.Y != 0 || got.Height != 1040 {
		t.Fatalf("drawer-left 拉宽不对：%+v", got)
	}
	if got := calcOverlayResize("drawer-left", dlOrigin, wa, "w", -80, 0); got != dlOrigin {
		t.Fatalf("drawer-left 非内侧边应忽略：%+v", got)
	}

	// 光标浮窗支持四边和四角缩放并夹紧
	cOrigin := mygo.Rectangle{X: 400, Y: 200, Width: 360, Height: 460}
	if got := calcOverlayResize("caret", cOrigin, wa, "se", 100, 80); got.X != 400 || got.Y != 200 || got.Width != 460 || got.Height != 540 {
		t.Fatalf("caret se 缩放不对：%+v", got)
	}
	if got := calcOverlayResize("caret", cOrigin, wa, "nw", -60, -40); got.X != 340 || got.Y != 160 || got.Width != 420 || got.Height != 500 {
		t.Fatalf("caret nw 缩放不对：%+v", got)
	}
	if got := calcOverlayResize("caret", cOrigin, wa, "se", -500, -500); got.Width != 280 || got.Height != 300 {
		t.Fatalf("caret 最小尺寸夹紧不对：%+v", got)
	}
	if got := calcOverlayResize("caret", cOrigin, wa, "w", -600, 0); got.X < 12 || got.X+got.Width != 760 {
		t.Fatalf("caret 西边贴界夹紧不对：%+v", got)
	}
}
