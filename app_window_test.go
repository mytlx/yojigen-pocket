package main

import (
	"testing"

	"github.com/egoist/mygo"
)

func TestDragEdge(t *testing.T) {
	r := mygo.Rectangle{X: 100, Y: 100, Width: 760, Height: 600}
	for _, c := range []struct {
		edge   string
		dx, dy int
		want   mygo.Rectangle
	}{
		{"e", 40, 99, mygo.Rectangle{X: 100, Y: 100, Width: 800, Height: 600}},
		{"w", -40, 0, mygo.Rectangle{X: 60, Y: 100, Width: 800, Height: 600}},
		{"se", 10, 20, mygo.Rectangle{X: 100, Y: 100, Width: 770, Height: 620}},
		{"nw", 10, 20, mygo.Rectangle{X: 110, Y: 120, Width: 750, Height: 580}},
		// 缩到最小就停，对面那条边不动
		{"w", 9999, 0, mygo.Rectangle{X: 440, Y: 100, Width: 420, Height: 600}},
		{"se", -9999, -9999, mygo.Rectangle{X: 100, Y: 100, Width: 420, Height: 300}},
		{"n", 0, 9999, mygo.Rectangle{X: 100, Y: 400, Width: 760, Height: 300}},
	} {
		if got := dragEdge(r, c.edge, c.dx, c.dy); got != c.want {
			t.Errorf("%s %d,%d：%+v，应为 %+v", c.edge, c.dx, c.dy, got, c.want)
		}
	}
}

func TestBuiltinCapture(t *testing.T) {
	for _, c := range []struct {
		setting, goos string
		want          bool
	}{
		{"", "windows", true}, {"", "darwin", true},
		{"system", "windows", false}, {"system", "darwin", false},
		{"builtin", "darwin", true},
	} {
		if got := builtinCapture(c.setting, c.goos); got != c.want {
			t.Errorf("%q %s：%v", c.setting, c.goos, got)
		}
	}
}

func TestModuleCategory(t *testing.T) {
	if got := moduleCategory("ports"); got != "开发工具" {
		t.Errorf("moduleCategory(ports) = %q, want 开发工具", got)
	}
	if got := moduleCategory("apps"); got != "内置模块" {
		t.Errorf("moduleCategory(apps) = %q, want 内置模块", got)
	}
}
