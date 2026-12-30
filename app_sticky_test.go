package main

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestClampStickyBounds(t *testing.T) {
	wa := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}

	// 拔掉外接显示器后的越界坐标应夹紧回主屏工作区
	b := clampStickyBounds(mygo.Rectangle{X: 2500, Y: 1400, Width: 300, Height: 260}, wa, false)
	if b.X != 1620 || b.Y != 780 || b.Width != 300 || b.Height != 260 {
		t.Fatalf("off-screen bounds not clamped: %+v", b)
	}

	// 收起态固定为标题条高度
	c := clampStickyBounds(mygo.Rectangle{X: 100, Y: 100, Width: 280, Height: 320}, wa, true)
	if c.Height != stickyCollapsedH {
		t.Fatalf("collapsed height = %d, want %d", c.Height, stickyCollapsedH)
	}
}

func TestCalcStickyResize(t *testing.T) {
	wa := mygo.Rectangle{X: 0, Y: 0, Width: 1920, Height: 1040}
	origin := mygo.Rectangle{X: 400, Y: 200, Width: 280, Height: 240}

	// 展开态支持四角缩放
	se := calcStickyResize(origin, wa, "se", 100, 80, false)
	if se.Width != 380 || se.Height != 320 || se.X != 400 || se.Y != 200 {
		t.Fatalf("se resize wrong: %+v", se)
	}
	nw := calcStickyResize(origin, wa, "nw", -60, -40, false)
	if nw.X != 340 || nw.Y != 160 || nw.Width != 340 || nw.Height != 280 {
		t.Fatalf("nw resize wrong: %+v", nw)
	}

	// 最小尺寸夹紧
	tiny := calcStickyResize(origin, wa, "se", -500, -500, false)
	if tiny.Width != 180 || tiny.Height != 120 {
		t.Fatalf("min clamp wrong: %+v", tiny)
	}

	// 收起态仅调宽不改高
	col := calcStickyResize(mygo.Rectangle{X: 400, Y: 200, Width: 280, Height: stickyCollapsedH}, wa, "se", 80, 120, true)
	if col.Width != 360 || col.Height != stickyCollapsedH {
		t.Fatalf("collapsed resize wrong: %+v", col)
	}
}
