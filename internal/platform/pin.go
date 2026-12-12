package platform

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

// 窗口置顶：把别的程序的窗口固定在最上面，并在它四周画一圈边框提示。只有 Windows 能做到，
// macOS 不让一个程序改另一个程序窗口的层级。

// PinStyle 是置顶窗口四周边框的样子。
type PinStyle struct {
	Border    bool   // 画不画边框
	Color     string // #RRGGBB；空表示跟随系统的强调色
	Thickness int    // 粗细，按 100% 缩放时的像素算，在高分屏上按比例加粗
	Opacity   int    // 不透明度，0–100
	Rounded   bool   // 窗口本身是圆角时（Windows 11），边框也跟着画成圆角
	Sound     bool   // 置顶、取消置顶时响一声
}

// PinnedWindow 是一个置顶了的窗口。
type PinnedWindow struct {
	ID    uint64 `json:"id"`             // 窗口句柄
	Title string `json:"title"`          // 窗口标题
	App   string `json:"app"`            // 进程名，例如 notepad.exe
	Path  string `json:"path"`           // 程序的位置
	Icon  string `json:"icon,omitempty"` // 程序图标的地址（由应用填）
}

// PinResult 是按一次置顶快捷键的结果。
type PinResult struct {
	Pinned bool   `json:"pinned"` // 现在是置顶的（false 表示刚取消了置顶）
	Title  string `json:"title"`
	App    string `json:"app"`
}

// ErrPinUnsupported 表示这个系统不能置顶别的程序的窗口。
var ErrPinUnsupported = errors.New("只有 Windows 能把别的程序的窗口固定在最上面")

// ErrPinNoWindow 表示前台没有能置顶的窗口（桌面、任务栏这些不算）。
var ErrPinNoWindow = errors.New("前台没有可以置顶的窗口")

// ErrPinExcluded 表示前台窗口的程序在排除列表里。
var ErrPinExcluded = errors.New("这个程序在排除列表里，不置顶它")

// ParseHexColor 解析 #RGB 或 #RRGGBB，失败返回 ok=false。
func ParseHexColor(s string) (r, g, b uint8, ok bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return uint8(v >> 16), uint8(v >> 8), uint8(v), true
}

// pinExcluded 报告进程名是不是在排除列表里（不分大小写，.exe 可写可不写）。
func pinExcluded(app string, exclude []string) bool {
	name := strings.TrimSuffix(strings.ToLower(app), ".exe")
	if name == "" {
		return false
	}
	for _, e := range exclude {
		if strings.TrimSuffix(strings.ToLower(strings.TrimSpace(e)), ".exe") == name {
			return true
		}
	}
	return false
}

// frameGeometry 算出边框窗口的位置和画法。win 是目标窗口看得见的范围（不含 Windows 10/11 那圈透明的
// 缩放边），scale 是它所在屏幕的缩放（1 是 100%）。
// 平时边框画在窗口外面一圈，圆角窗口的边框内圈正好贴着窗口的圆角；窗口最大化时外面没地方了，画在里面一圈。
func frameGeometry(win rectI, style PinStyle, scale float64, maximized, roundedWindows bool) (frame rectI, thickness int, radius float64) {
	t := max(1, int(math.Round(float64(max(style.Thickness, 1))*scale)))
	if maximized {
		return win, t, 0
	}
	frame = rectI{win.X - t, win.Y - t, win.W + 2*t, win.H + 2*t}
	if style.Rounded && roundedWindows {
		radius = math.Round(8*scale) + float64(t) // Windows 11 的窗口圆角是 8 像素（100% 缩放时）
	}
	return frame, t, radius
}

type rectI struct{ X, Y, W, H int }

// drawFrame 画一圈边框：w×h 的 BGRA 像素（预乘透明度，UpdateLayeredWindow 要的格式），从外边缘往里 t 像素宽。
// radius 是外圈圆角的半径（0 是直角），内圈半径是 radius-t。边缘做了抗锯齿，其余地方全透明。
func drawFrame(w, h, t int, radius float64, r, g, b, a uint8) []byte {
	px := make([]byte, max(w*h*4, 0))
	paintFrame(px, w, h, t, radius, r, g, b, a)
	return px
}

// paintFrame 和 drawFrame 一样，画在现成的 px 上（先整个清成透明）。
func paintFrame(px []byte, w, h, t int, radius float64, r, g, b, a uint8) {
	clear(px)
	if w <= 0 || h <= 0 || t <= 0 || a == 0 || len(px) < w*h*4 {
		return
	}
	inner := max(radius-float64(t), 0)
	ft := float64(t)
	reach := t + int(math.Ceil(radius)) + 1 // 圆角附近要逐个算的范围
	for y := 0; y < h; y++ {
		dy := min(y, h-1-y)
		for x := 0; x < w; x++ {
			dx := min(x, w-1-x)
			if dx > t && dy > t && (dx > reach || dy > reach) {
				// 中间整块是透明的，直接跳到右边要画的地方（圆角所在的几行要从圆角那里开始）
				edge := t
				if dy <= reach {
					edge = reach
				}
				if next := w - 1 - edge - 1; x < next {
					x = next
				}
				continue
			}
			cx, cy := float64(x)+0.5, float64(y)+0.5
			outer := coverage(roundRectDist(cx, cy, 0, 0, float64(w), float64(h), radius))
			if outer == 0 {
				continue
			}
			in := coverage(roundRectDist(cx, cy, ft, ft, float64(w)-ft, float64(h)-ft, inner))
			cov := outer * (1 - in)
			if cov <= 0 {
				continue
			}
			alpha := cov * float64(a) / 255
			i := (y*w + x) * 4
			px[i] = uint8(math.Round(float64(b) * alpha))
			px[i+1] = uint8(math.Round(float64(g) * alpha))
			px[i+2] = uint8(math.Round(float64(r) * alpha))
			px[i+3] = uint8(math.Round(255 * alpha))
		}
	}
}

// roundRectDist 是点 (x, y) 到圆角矩形 [x0, x1]×[y0, y1] 边界的有向距离：里面为负，外面为正。
func roundRectDist(x, y, x0, y0, x1, y1, radius float64) float64 {
	if x1 <= x0 || y1 <= y0 {
		return 1e9
	}
	radius = min(radius, (x1-x0)/2, (y1-y0)/2)
	cx, cy := (x0+x1)/2, (y0+y1)/2
	qx := math.Abs(x-cx) - ((x1-x0)/2 - radius)
	qy := math.Abs(y-cy) - ((y1-y0)/2 - radius)
	return math.Hypot(max(qx, 0), max(qy, 0)) + min(max(qx, qy), 0) - radius
}

// coverage 把有向距离换成一个像素被盖住的比例（0–1），边界上的像素是半透明的，看起来平滑。
func coverage(d float64) float64 { return min(max(0.5-d, 0), 1) }
