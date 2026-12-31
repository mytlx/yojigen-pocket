package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
)

// 屏幕贴图（Snipaste 风格）：把截图、剪贴板图片或文字钉在屏幕最顶层，支持缩放、透明度、旋转翻转、标注、缩略图、鼠标穿透与多贴图管理。

type pinShotItem struct {
	id           string
	win          *mygo.Window
	mu           sync.RWMutex
	kind         string // "image" | "text"
	png          []byte
	text         string
	width        int
	height       int
	scale        float64
	opacity      float64
	shadow       bool
	allSpaces    bool
	clickThrough bool
	rev          int
}

type pinManager struct {
	a       *App
	mu      sync.RWMutex
	byID    map[string]*pinShotItem
	byWinID map[int]*pinShotItem
	hidden  atomic.Bool
}

func newPinManager(a *App) *pinManager {
	return &pinManager{
		a:       a,
		byID:    map[string]*pinShotItem{},
		byWinID: map[int]*pinShotItem{},
	}
}

func pinToken() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (m *pinManager) count() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.byID)
}

func (m *pinManager) hasClickThrough() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, it := range m.byID {
		it.mu.RLock()
		ct := it.clickThrough
		it.mu.RUnlock()
		if ct {
			return true
		}
	}
	return false
}

// serve 通过 pocketshot://screen/pin/<id>.png 提供贴图原图。
func (m *pinManager) serve(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/pin/")
	id := strings.TrimSuffix(name, ".png")
	m.mu.RLock()
	it := m.byID[id]
	m.mu.RUnlock()
	if it == nil {
		http.NotFound(w, r)
		return
	}
	it.mu.RLock()
	data := it.png
	it.mu.RUnlock()
	if len(data) == 0 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func decodePNGDataURL(dataURL string) ([]byte, int, int, error) {
	raw := strings.TrimSpace(dataURL)
	if idx := strings.Index(raw, ","); idx >= 0 && strings.HasPrefix(raw, "data:") {
		raw = raw[idx+1:]
	}
	b, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("图片数据无效：%w", err)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("解析图片尺寸失败：%w", err)
	}
	return b, cfg.Width, cfg.Height, nil
}

func ensurePNGBytes(raw []byte) ([]byte, int, int, error) {
	if len(raw) == 0 {
		return nil, 0, 0, errors.New("图片内容为空")
	}
	if cfg, format, err := image.DecodeConfig(bytes.NewReader(raw)); err == nil && format == "png" {
		return raw, cfg.Width, cfg.Height, nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("无法读取图片：%w", err)
	}
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, 0, 0, err
	}
	b := img.Bounds()
	return buf.Bytes(), b.Dx(), b.Dy(), nil
}

// openImage 创建一个悬浮图片贴图窗口。bounds 为空时自动居中在鼠标所在显示器。
func (m *pinManager) openImage(pngBytes []byte, imgW, imgH int, scale float64, bounds mygo.Rectangle) (string, error) {
	if len(pngBytes) == 0 || imgW <= 0 || imgH <= 0 {
		return "", errors.New("贴图内容为空")
	}
	if scale <= 0 {
		scale = 1
	}
	// 如果没有指定精确屏幕位置，按图片逻辑尺寸放在鼠标所在显示器居中，且不超出工作区 80%。
	if bounds.Width <= 0 || bounds.Height <= 0 {
		d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
		if d.ScaleFactor > 0 {
			scale = d.ScaleFactor
		}
		wa := d.WorkArea
		if wa.Width <= 0 || wa.Height <= 0 {
			wa = d.Bounds
		}
		w := int(math.Round(float64(imgW) / scale))
		h := int(math.Round(float64(imgH) / scale))
		maxW := max(240, int(float64(wa.Width)*0.78))
		maxH := max(180, int(float64(wa.Height)*0.78))
		if w > maxW || h > maxH {
			k := math.Min(float64(maxW)/float64(w), float64(maxH)/float64(h))
			w = max(80, int(math.Round(float64(w)*k)))
			h = max(60, int(math.Round(float64(h)*k)))
		}
		w = max(64, w)
		h = max(48, h)
		// 多个贴图依次错开 24px，防止完全叠在一起。
		offset := (m.count() % 6) * 24
		bounds = mygo.Rectangle{
			X:      wa.X + (wa.Width-w)/2 + offset,
			Y:      wa.Y + (wa.Height-h)/2 + offset,
			Width:  w,
			Height: h,
		}
	}
	id := pinToken()
	item := &pinShotItem{
		id:        id,
		kind:      "image",
		png:       pngBytes,
		width:     imgW,
		height:    imgH,
		scale:     scale,
		opacity:   1.0,
		shadow:    true,
		allSpaces: true,
		rev:       1,
	}
	return m.mount(item, bounds)
}

// openText 创建一个文字卡片贴图窗口（剪贴板文字快速贴图，类似 Snipaste F3 贴文字）。
func (m *pinManager) openText(text string) (string, error) {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return "", errors.New("剪贴板里没有图片或文字可以贴图")
	}
	d := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	wa := d.WorkArea
	if wa.Width <= 0 || wa.Height <= 0 {
		wa = d.Bounds
	}
	lines := strings.Split(trimmed, "\n")
	maxRunes := 0
	for _, ln := range lines {
		if n := len([]rune(ln)); n > maxRunes {
			maxRunes = n
		}
	}
	w := min(max(240, maxRunes*10+56), 540)
	h := min(max(92, len(lines)*24+56), 460)
	offset := (m.count() % 6) * 24
	bounds := mygo.Rectangle{
		X:      wa.X + (wa.Width-w)/2 + offset,
		Y:      wa.Y + (wa.Height-h)/2 + offset,
		Width:  w,
		Height: h,
	}
	id := pinToken()
	item := &pinShotItem{
		id:        id,
		kind:      "text",
		text:      trimmed,
		width:     w,
		height:    h,
		scale:     max(1, d.ScaleFactor),
		opacity:   1.0,
		shadow:    true,
		allSpaces: true,
		rev:       1,
	}
	return m.mount(item, bounds)
}

func (m *pinManager) mount(item *pinShotItem, bounds mygo.Rectangle) (string, error) {
	win := newWindow(mygo.WindowOptions{
		Title:         "贴图",
		URL:           "/pinshot.html?id=" + item.id,
		Width:         max(48, bounds.Width),
		Height:        max(48, bounds.Height),
		MinWidth:      48,
		MinHeight:     48,
		Hidden:        true,
		Panel:         true,
		Frameless:     true,
		Transparent:   true,
		AlwaysOnTop:   true,
		SkipTaskbar:   true,
		DisableShadow: false,
		DisableResize: true, // 由滚轮缩放/缩略图/旋转精准控制，避免系统边框干扰
	})
	item.win = win
	m.mu.Lock()
	m.byID[item.id] = item
	m.byWinID[win.ID()] = item
	m.mu.Unlock()
	m.hidden.Store(false)

	win.SetBounds(bounds)
	win.SetVisibleOnAllWorkspaces(item.allSpaces)
	win.OnReadyToShow(func() {
		win.SetBounds(bounds)
		win.Show()
		win.Focus()
		m.a.windowsChanged()
	})
	win.OnClosed(func() {
		m.mu.Lock()
		delete(m.byID, item.id)
		delete(m.byWinID, win.ID())
		m.mu.Unlock()
		m.a.dragMu.Lock()
		delete(m.a.dragOrigin, win.ID())
		m.a.dragMu.Unlock()
		m.a.windowsChanged()
	})
	m.a.windowsChanged()
	return item.id, nil
}

func (m *pinManager) byWindow(win *mygo.Window) *pinShotItem {
	if win == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.byWinID[win.ID()]
}

func (m *pinManager) toggleAllVisible() {
	m.mu.RLock()
	list := make([]*pinShotItem, 0, len(m.byID))
	for _, it := range m.byID {
		list = append(list, it)
	}
	m.mu.RUnlock()
	if len(list) == 0 {
		return
	}
	hide := !m.hidden.Load()
	m.hidden.Store(hide)
	for _, it := range list {
		if it.win.IsDestroyed() {
			continue
		}
		if hide {
			it.win.Hide()
			it.win.Page().SetMemoryTarget(mygo.MemoryLow)
			it.win.Page().Suspend(nil)
		} else {
			it.win.Page().SetMemoryTarget(mygo.MemoryNormal)
			it.win.Page().Resume()
			it.win.ShowInactive()
		}
	}
	if hide {
		debug.FreeOSMemory()
	}
	m.a.windowsChanged()
}

func (m *pinManager) resetClickThrough() {
	m.mu.RLock()
	list := make([]*pinShotItem, 0, len(m.byID))
	for _, it := range m.byID {
		list = append(list, it)
	}
	m.mu.RUnlock()
	for _, it := range list {
		it.mu.Lock()
		was := it.clickThrough
		it.clickThrough = false
		it.mu.Unlock()
		if was && !it.win.IsDestroyed() {
			it.win.SetIgnoreMouseEvents(false)
			_ = PinShotStateChanged.Emit(it.win, PinShotPatch{ClickThrough: ptrBool(false)})
		}
	}
	m.a.windowsChanged()
}

func (m *pinManager) closeAll() {
	m.mu.RLock()
	list := make([]*pinShotItem, 0, len(m.byID))
	for _, it := range m.byID {
		list = append(list, it)
	}
	m.mu.RUnlock()
	for _, it := range list {
		if !it.win.IsDestroyed() {
			it.win.Close()
		}
	}
}

func ptrBool(v bool) *bool { return &v }

// --- 给贴图窗口和剪贴板页面用的服务接口 ---

// PinShotPatch 通知贴图窗口后端修改了某个状态（例如从托盘取消鼠标穿透）。
type PinShotPatch struct {
	ClickThrough *bool `json:"clickThrough,omitempty"`
}

// PinShotStateChanged 后端向贴图窗口推送状态变化。
var PinShotStateChanged = mygo.NewEvent[PinShotPatch]("pinshot:state")

// PinShotInfo 是贴图窗口启动时读取的完整描述。
type PinShotInfo struct {
	ID           string  `json:"id"`
	Kind         string  `json:"kind"` // "image" | "text"
	URL          string  `json:"url,omitempty"`
	Text         string  `json:"text,omitempty"`
	Width        int     `json:"width"`
	Height       int     `json:"height"`
	Scale        float64 `json:"scale"`
	Opacity      float64 `json:"opacity"`
	Shadow       bool    `json:"shadow"`
	AllSpaces    bool    `json:"allSpaces"`
	ClickThrough bool    `json:"clickThrough"`
	Platform     string  `json:"platform"`
}

// PinShot 是屏幕贴图前端调用的 Go 服务。
type PinShot struct{ a *App }

// Info 返回当前贴图窗口的元数据。
func (p *PinShot) Info(ctx context.Context) *PinShotInfo {
	it := p.a.pinShots.byWindow(mygo.CallerWindow(ctx))
	if it == nil {
		return nil
	}
	it.mu.RLock()
	defer it.mu.RUnlock()
	imgURL := ""
	if it.kind == "image" {
		imgURL = schemeURL("pocketshot", "screen", fmt.Sprintf("/pin/%s.png?v=%d", it.id, it.rev))
	}
	return &PinShotInfo{
		ID:           it.id,
		Kind:         it.kind,
		URL:          imgURL,
		Text:         it.text,
		Width:        it.width,
		Height:       it.height,
		Scale:        it.scale,
		Opacity:      it.opacity,
		Shadow:       it.shadow,
		AllSpaces:    it.allSpaces,
		ClickThrough: it.clickThrough,
		Platform:     runtime.GOOS,
	}
}

// Bounds 返回当前贴图窗口的屏幕坐标与逻辑宽高 [x, y, w, h]。
func (p *PinShot) Bounds(ctx context.Context) []int {
	win := mygo.CallerWindow(ctx)
	if win == nil {
		return nil
	}
	r := win.Bounds()
	return []int{r.X, r.Y, r.Width, r.Height}
}

// SetBounds 原子设置贴图窗口位置和大小（用于滚轮缩放、旋转、缩略图切换、方向键微调）。
func (p *PinShot) SetBounds(ctx context.Context, x, y, width, height int) {
	win := mygo.CallerWindow(ctx)
	if win == nil || width < 48 || height < 48 {
		return
	}
	win.SetBounds(mygo.Rectangle{X: x, Y: y, Width: width, Height: height})
}

// DragStart 记录贴图窗口开始拖动时的原点。
func (p *PinShot) DragStart(ctx context.Context) {
	if win := mygo.CallerWindow(ctx); win != nil {
		x, y := win.Position()
		p.a.dragMu.Lock()
		p.a.dragOrigin[win.ID()] = mygo.Point{X: x, Y: y}
		p.a.dragMu.Unlock()
	}
}

// DragMove 移动贴图窗口到原点 + 偏移量。
func (p *PinShot) DragMove(ctx context.Context, dx, dy int) {
	win := mygo.CallerWindow(ctx)
	if win == nil {
		return
	}
	p.a.dragMu.Lock()
	origin, ok := p.a.dragOrigin[win.ID()]
	p.a.dragMu.Unlock()
	if ok {
		win.SetPosition(origin.X+dx, origin.Y+dy)
	}
}

// SetOpacity 设置贴图窗口透明度（0.15–1.0）。
func (p *PinShot) SetOpacity(ctx context.Context, opacity float64) float64 {
	win := mygo.CallerWindow(ctx)
	it := p.a.pinShots.byWindow(win)
	if it == nil {
		return 1
	}
	v := min(max(opacity, 0.15), 1.0)
	it.mu.Lock()
	it.opacity = v
	it.mu.Unlock()
	win.SetOpacity(v)
	return v
}

// SetShadow 开关原生窗口阴影。
func (p *PinShot) SetShadow(ctx context.Context, on bool) {
	win := mygo.CallerWindow(ctx)
	it := p.a.pinShots.byWindow(win)
	if it == nil {
		return
	}
	it.mu.Lock()
	it.shadow = on
	it.mu.Unlock()
	win.SetHasShadow(on)
}

// SetAllSpaces 开关跨虚拟桌面/工作区跟随。
func (p *PinShot) SetAllSpaces(ctx context.Context, on bool) {
	win := mygo.CallerWindow(ctx)
	it := p.a.pinShots.byWindow(win)
	if it == nil {
		return
	}
	it.mu.Lock()
	it.allSpaces = on
	it.mu.Unlock()
	win.SetVisibleOnAllWorkspaces(on)
}

// SetClickThrough 开启/关闭鼠标穿透；开启后可通过托盘菜单或命令恢复。
func (p *PinShot) SetClickThrough(ctx context.Context, on bool) {
	win := mygo.CallerWindow(ctx)
	it := p.a.pinShots.byWindow(win)
	if it == nil {
		return
	}
	it.mu.Lock()
	it.clickThrough = on
	it.mu.Unlock()
	win.SetIgnoreMouseEvents(on)
	p.a.windowsChanged()
	if on {
		p.a.host.Notify("贴图已开启鼠标穿透", "可在菜单栏托盘「屏幕贴图」或命令中取消穿透")
	}
}

// UpdateImage 将贴图窗口中旋转/翻转/标注后的新 PNG 回写到后端存储。
func (p *PinShot) UpdateImage(ctx context.Context, pngDataURL string) (string, error) {
	it := p.a.pinShots.byWindow(mygo.CallerWindow(ctx))
	if it == nil {
		return "", errors.New("找不到贴图")
	}
	raw, w, h, err := decodePNGDataURL(pngDataURL)
	if err != nil {
		return "", err
	}
	it.mu.Lock()
	it.kind = "image"
	it.png = raw
	it.width = w
	it.height = h
	it.rev++
	rev := it.rev
	it.mu.Unlock()
	return schemeURL("pocketshot", "screen", fmt.Sprintf("/pin/%s.png?v=%d", it.id, rev)), nil
}

// Copy 复制当前贴图（若传入 pngDataURL 则复制编辑后的图像；文字贴图未传则复制原文字）。
func (p *PinShot) Copy(ctx context.Context, pngDataURL string) error {
	it := p.a.pinShots.byWindow(mygo.CallerWindow(ctx))
	if it == nil {
		return errors.New("找不到贴图")
	}
	if pngDataURL != "" {
		raw, _, _, err := decodePNGDataURL(pngDataURL)
		if err != nil {
			return err
		}
		mygo.Clipboard.WriteImage(raw)
		return nil
	}
	it.mu.RLock()
	kind, raw, text := it.kind, it.png, it.text
	it.mu.RUnlock()
	if kind == "text" && len(raw) == 0 {
		mygo.Clipboard.WriteText(text)
		return nil
	}
	if len(raw) == 0 {
		return errors.New("贴图为空")
	}
	mygo.Clipboard.WriteImage(raw)
	return nil
}

// Save 弹出保存对话框将贴图导出为 PNG。
func (p *PinShot) Save(ctx context.Context, pngDataURL string) (bool, error) {
	win := mygo.CallerWindow(ctx)
	it := p.a.pinShots.byWindow(win)
	if it == nil {
		return false, errors.New("找不到贴图")
	}
	var raw []byte
	var err error
	if pngDataURL != "" {
		raw, _, _, err = decodePNGDataURL(pngDataURL)
		if err != nil {
			return false, err
		}
	} else {
		it.mu.RLock()
		raw = it.png
		it.mu.RUnlock()
	}
	if len(raw) == 0 {
		return false, errors.New("当前贴图没有可保存的图片")
	}
	dir, _ := mygo.App.Path(mygo.PathPictures)
	dst, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      win,
		Title:       "保存贴图",
		DefaultPath: filepath.Join(dir, "贴图 "+time.Now().Format("2006-01-02 15.04.05")+".png"),
		Filters:     []mygo.FileFilter{{Name: "PNG 图片", Extensions: []string{"png"}}},
	})
	if err != nil || dst == "" {
		return false, err
	}
	if err := os.WriteFile(dst, raw, 0o600); err != nil {
		return false, err
	}
	return true, nil
}

// OCR 将当前贴图发送到 Pocket 文字识别页。
func (p *PinShot) OCR(ctx context.Context, pngDataURL string) error {
	it := p.a.pinShots.byWindow(mygo.CallerWindow(ctx))
	if it == nil {
		return errors.New("找不到贴图")
	}
	var raw []byte
	var err error
	if pngDataURL != "" {
		raw, _, _, err = decodePNGDataURL(pngDataURL)
		if err != nil {
			return err
		}
	} else {
		it.mu.RLock()
		raw = it.png
		it.mu.RUnlock()
	}
	if len(raw) == 0 {
		return errors.New("当前贴图没有可识别的图片")
	}
	dir := filepath.Join(p.a.paths.Cache, "ocr")
	_ = os.MkdirAll(dir, 0o700)
	cleanupOld(dir, 20)
	dst := filepath.Join(dir, "pin-"+time.Now().Format("20060102-150405.000")+".png")
	if err := os.WriteFile(dst, raw, 0o600); err != nil {
		return err
	}
	p.a.showOCR(map[string]string{"image": dst})
	return nil
}

// Close 关闭当前贴图窗口。
func (p *PinShot) Close(ctx context.Context) {
	if win := mygo.CallerWindow(ctx); win != nil && !win.IsDestroyed() {
		win.Close()
	}
}

// CloseAll 关闭全部贴图窗口。
func (p *PinShot) CloseAll() { p.a.pinShots.closeAll() }

// ToggleAllVisible 隐藏或显示全部贴图窗口。
func (p *PinShot) ToggleAllVisible() { p.a.pinShots.toggleAllVisible() }

// ResetClickThrough 取消全部贴图的鼠标穿透。
func (p *PinShot) ResetClickThrough() { p.a.pinShots.resetClickThrough() }

// PinFromClipboard 将当前系统剪贴板中的图片或文字直接贴图到屏幕（类似 Snipaste F3）。
func (p *PinShot) PinFromClipboard() error { return p.a.pinFromClipboard() }

// PinFile 将指定本地图片文件贴图到屏幕（剪贴板历史右键/预览一键贴图）。
func (p *PinShot) PinFile(path string) error {
	if strings.TrimSpace(path) == "" {
		return errors.New("图片路径为空")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	pngBytes, w, h, err := ensurePNGBytes(raw)
	if err != nil {
		return err
	}
	_, err = p.a.pinShots.openImage(pngBytes, w, h, 0, mygo.Rectangle{})
	return err
}

// PinClip 根据剪贴板历史条目 ID 直接贴图到屏幕（支持图片和文字）。
func (p *PinShot) PinClip(id string) error {
	e, ok := p.a.clipboard.Entry(id)
	if !ok {
		return errors.New("找不到这条剪贴板记录")
	}
	if e.Kind == "image" && e.Image != "" {
		return p.PinFile(e.Image)
	}
	if e.Kind == "text" && strings.TrimSpace(e.Text) != "" {
		_, err := p.a.pinShots.openText(e.Text)
		return err
	}
	return errors.New("这条记录不支持贴图")
}

func (a *App) pinFromClipboard() error {
	if raw := mygo.Clipboard.ReadImage(); len(raw) > 0 {
		pngBytes, w, h, err := ensurePNGBytes(raw)
		if err != nil {
			return err
		}
		_, err = a.pinShots.openImage(pngBytes, w, h, 0, mygo.Rectangle{})
		return err
	}
	if text := strings.TrimSpace(mygo.Clipboard.ReadText()); text != "" {
		_, err := a.pinShots.openText(text)
		return err
	}
	return errors.New("剪贴板里没有图片或文字")
}
