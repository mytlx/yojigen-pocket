package main

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestCalcOverlayBounds(t *testing.T) {
	wa := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}

	right := calcOverlayBounds("drawer-right", wa, mygo.Point{X: 500, Y: 500})
	if right.Width != 360 || right.Height != 1020 || right.X != 1550 || right.Y != 10 {
		t.Fatalf("drawer-right 坐标不对：%+v", right)
	}

	left := calcOverlayBounds("drawer-left", wa, mygo.Point{X: 500, Y: 500})
	if left.Width != 360 || left.Height != 1020 || left.X != 10 || left.Y != 10 {
		t.Fatalf("drawer-left 坐标不对：%+v", left)
	}

	caretNormal := calcOverlayBounds("caret", wa, mygo.Point{X: 400, Y: 300})
	if caretNormal.X != 408 || caretNormal.Y != 312 || caretNormal.Width != 360 || caretNormal.Height != 460 {
		t.Fatalf("caret 常规位置不对：%+v", caretNormal)
	}

	// 底部空间不足时应自动翻到锚点上方，右边超出时夹紧到工作区内留 12px。
	caretFlip := calcOverlayBounds("caret", wa, mygo.Point{X: 1850, Y: 900})
	if caretFlip.X != 1920-360-12 {
		t.Fatalf("caret 右边应夹紧：%+v", caretFlip)
	}
	if caretFlip.Y != 900-460-12 {
		t.Fatalf("caret 底部不足应向上翻转：%+v", caretFlip)
	}

	// 极小屏幕夹紧测试
	smallWA := mygo.Rectangle{X: 0, Y: 0, Width: 300, Height: 400}
	small := calcOverlayBounds("caret", smallWA, mygo.Point{X: 10, Y: 10})
	if small.X < 12 || small.Y < 12 || small.Width > 280 || small.Height > 376 {
		t.Fatalf("小屏夹紧不对：%+v", small)
	}
}
