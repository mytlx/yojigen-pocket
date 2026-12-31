package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/png"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/platform"
)

// 截图之后要做的事。框选界面的工具条上可以临时换一个。
const (
	shotOCR       = "ocr"       // 识别文字，打开识别页
	shotOCRCopy   = "ocr-copy"  // 识别文字，直接复制
	shotTranslate = "translate" // 识别文字，打开翻译
	shotCopy      = "copy"      // 复制图片
	shotSave      = "save"      // 存成文件，在框选界面里就做完了
	shotPin       = "pin"       // 贴图到屏幕（Snipaste 悬浮置顶）
)

// Shot 是截好的图。Path 为空表示用户取消了。
type Shot struct {
	Path   string
	Action string
	Bounds mygo.Rectangle
	Scale  float64
	Width  int
	Height int
}

// --- 框选界面 ---
//
// 先把每个显示器的画面截下来，再各盖一个铺满的窗口显示这张画面，用户在上面框选。画面是定住的，
// 菜单、悬停提示这些一动就没的东西也能截到。窗口用完先藏着，几分钟没再用才关掉，连着截图时不用重新加载页面。

// shotSession 是一次截图。
type shotSession struct {
	token  string // 画面的地址里带着它，别的页面猜不到
	action string
	views  map[int]*shotView // 按窗口编号
	done   chan shotPick
	closed bool // 已经有结果，正在收起窗口
}

// shotView 是一个显示器上的框选窗口。
type shotView struct {
	win     *mygo.Window
	display mygo.Display
	frame   *platform.Frame
	windows []image.Rectangle
	focus   bool // 鼠标在这个显示器上：由它拿键盘
}

type shotPick struct {
	img      *image.NRGBA // 未标注时直接从原帧裁剪
	pngBytes []byte       // 带标注时由前端高分画布导出
	width    int
	height   int
	scale    float64
	bounds   mygo.Rectangle
	action   string
}

// shooter 管着框选窗口和正在进行的截图。
type shooter struct {
	a       *App
	mu      sync.Mutex
	session *shotSession
	windows map[int64]*mygo.Window // 按显示器编号
	idle    *time.Timer
	grab    func(display int64) (*platform.Frame, error) // 测试里换成假的画面
}

func newShooter(a *App) *shooter {
	return &shooter{a: a, windows: map[int64]*mygo.Window{}, grab: platform.GrabDisplay}
}

var errShotBusy = errors.New("正在截图")

const shotEscape = "Escape"

// run 显示框选界面，等用户选好或者取消。
func (s *shooter) run(ctx context.Context, action string) (shotPick, error) {
	session := &shotSession{token: shotToken(), action: action, views: map[int]*shotView{}, done: make(chan shotPick, 1)}
	s.mu.Lock()
	if s.session != nil {
		s.mu.Unlock()
		return shotPick{}, errShotBusy
	}
	s.session = session
	if s.idle != nil {
		s.idle.Stop()
	}
	s.mu.Unlock()

	err := s.open(session)
	var pick shotPick
	if err == nil {
		s.watchEscape(session)
		defer mygo.GlobalShortcut.Unregister(shotEscape)
		defer mygo.Screen.OnDisplaysChanged(func() { s.finish(session.token, shotPick{}) })()
		select {
		case pick = <-session.done:
		case <-ctx.Done():
		}
	}
	s.close(session)
	return pick, err
}

// watchEscape 让 Esc 在哪都能退出截图：框选窗口万一没拿到键盘，也不会一直盖在屏幕上。
func (s *shooter) watchEscape(session *shotSession) {
	if err := mygo.GlobalShortcut.Register(shotEscape, func() { s.finish(session.token, shotPick{}) }); err != nil {
		logDebug("app", "截图时没能注册 Esc：%v", err)
	}
}

func shotToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// open 截下每个显示器的画面，再打开框选窗口。窗口要等页面把画面画好才显示（见 Screenshot.Ready）。
func (s *shooter) open(session *shotSession) error {
	displays := mygo.Screen.Displays()
	if len(displays) == 0 {
		return errors.New("没有找到显示器")
	}
	cursor := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint()).ID
	views := make([]*shotView, len(displays))
	errs := make([]error, len(displays))
	var wg sync.WaitGroup
	for i, d := range displays {
		wg.Go(func() {
			frame, err := s.grab(d.ID)
			if err != nil {
				errs[i] = err
				return
			}
			views[i] = &shotView{display: d, frame: frame, windows: platform.DisplayWindows(d.ID, frame.Width), focus: d.ID == cursor}
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		return err
	}
	s.mu.Lock()
	for _, v := range views {
		v.win = s.windows[v.display.ID]
	}
	s.mu.Unlock()
	for _, v := range views {
		if v.win == nil || v.win.IsDestroyed() {
			v.win = newShotWindow()
		}
		v.win.SetBounds(v.display.Bounds) // 创建时给 0,0 会被当成居中，所以建好了再放
		s.mu.Lock()
		s.windows[v.display.ID] = v.win
		session.views[v.win.ID()] = v
		s.mu.Unlock()
		mygo.RunOnMain(func() { platform.CoverDisplay(v.win.NativeHandle(), v.display.ID) })
		if !v.win.IsDestroyed() {
			v.win.Page().SetMemoryTarget(mygo.MemoryNormal)
			v.win.Page().Resume()
		}
		_ = ShotChanged.Emit(v.win, session.token) // 新窗口的页面加载好以后会自己来问
	}
	// 页面没能画出来就别让用户干等。
	time.AfterFunc(8*time.Second, func() {
		for _, v := range views {
			if !v.win.IsDestroyed() && v.win.IsVisible() {
				return
			}
		}
		s.finish(session.token, shotPick{})
	})
	return nil
}

func newShotWindow() *mygo.Window {
	return newWindow(mygo.WindowOptions{
		Title: "截图", URL: "/capture.html",
		Hidden: true, Panel: true, Frameless: true, Transparent: true, AlwaysOnTop: true, DisableShadow: true,
		DisableResize: true, DisableMove: true, DisableMinimize: true, DisableMaximize: true, DisableFullScreen: true,
	})
}

// finish 交出结果。重复交的、上一次截图的都不算。
func (s *shooter) finish(token string, pick shotPick) {
	s.mu.Lock()
	session := s.session
	s.mu.Unlock()
	if session == nil || session.token != token {
		return
	}
	select {
	case session.done <- pick:
	default:
	}
}

// close 收起框选窗口。先让页面变回透明再藏：藏着的页面不会重画，不这样下次出来会先闪一下这次的画面。
func (s *shooter) close(session *shotSession) {
	s.mu.Lock()
	session.closed = true
	views := session.views
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.session = nil
		s.idle = time.AfterFunc(3*time.Minute, s.destroy)
		s.mu.Unlock()
	}()
	for _, v := range views {
		if !v.win.IsDestroyed() && v.win.IsVisible() {
			_ = ShotChanged.Emit(v.win, "")
		}
	}
	deadline := time.Now().Add(250 * time.Millisecond)
	for _, v := range views {
		for !v.win.IsDestroyed() && v.win.IsVisible() {
			if time.Now().After(deadline) {
				v.win.Hide()
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	for _, v := range views {
		if !v.win.IsDestroyed() && !v.win.IsVisible() {
			v.win.Page().SetMemoryTarget(mygo.MemoryLow)
			v.win.Page().Suspend(nil)
		}
	}
}

// destroy 关掉闲着的框选窗口，把内存还回去。
func (s *shooter) destroy() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session != nil {
		return
	}
	for id, w := range s.windows {
		if !w.IsDestroyed() {
			go w.Destroy()
		}
		delete(s.windows, id)
	}
}

// view 返回一个窗口在这次截图里的画面。
func (s *shooter) view(win *mygo.Window) (*shotSession, *shotView) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.session == nil || s.session.closed || win == nil {
		return nil, nil
	}
	return s.session, s.session.views[win.ID()]
}

// serve 提供画面：pocketshot://screen/<这次截图的编号>/<窗口编号>.bmp
func (s *shooter) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	var frame *platform.Frame
	if s.session != nil {
		for id, v := range s.session.views {
			if r.URL.Path == fmt.Sprintf("/%s/%d.bmp", s.session.token, id) {
				frame = v.frame
			}
		}
	}
	s.mu.Unlock()
	if frame == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/bmp")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(append(frame.BMPHeader(), frame.Pix...))
}

// --- 给框选页面用的接口 ---

// ShotChanged 通知框选页面：开始了一次新的截图，或者（空字符串）收起来。
var ShotChanged = mygo.NewEvent[string]("shot:changed")

// ShotClaimed 通知其他显示器上的框选页面：用户开始在别处框选了。
var ShotClaimed = mygo.NewEvent[struct{}]("shot:claimed")

// Screenshot 是框选页面的后端。
type Screenshot struct{ a *App }

// ShotInfo 是一个框选窗口要显示的内容。坐标的单位都是画面的像素。
type ShotInfo struct {
	Token   string  `json:"token"`
	URL     string  `json:"url"`
	Width   int     `json:"width"`
	Height  int     `json:"height"`
	Windows [][]int `json:"windows"` // 窗口的位置：左、上、宽、高，从前到后
	Action  string  `json:"action"`  // 按回车、双击时做什么
	Instant bool    `json:"instant"` // 松开鼠标就完成，不用再确认
}

// Info 返回调用它的窗口现在要显示什么；没有在截图时返回空。
func (s *Screenshot) Info(ctx context.Context) *ShotInfo {
	win := mygo.CallerWindow(ctx)
	session, v := s.a.shooter.view(win)
	if v == nil {
		return nil
	}
	info := &ShotInfo{
		Token: session.token, URL: schemeURL("pocketshot", "screen", fmt.Sprintf("/%s/%d.bmp", session.token, win.ID())),
		Width: v.frame.Width, Height: v.frame.Height, Action: session.action, Instant: s.a.config.Get().OCR.CaptureInstant,
		Windows: [][]int{},
	}
	for _, r := range v.windows {
		info.Windows = append(info.Windows, []int{r.Min.X, r.Min.Y, r.Dx(), r.Dy()})
	}
	return info
}

// Ready 在页面画好画面以后调用，这时才显示窗口。
func (s *Screenshot) Ready(ctx context.Context, token string) {
	session, v := s.a.shooter.view(mygo.CallerWindow(ctx))
	if v == nil || session.token != token {
		return
	}
	if v.focus {
		v.win.Show()
		v.win.Focus()
	} else {
		v.win.ShowInactive()
	}
	mygo.RunOnMain(func() { platform.CoverDisplay(v.win.NativeHandle(), v.display.ID) })
}

// Hidden 在页面变回透明以后调用，这时才收起窗口。
func (s *Screenshot) Hidden(ctx context.Context) {
	win := mygo.CallerWindow(ctx)
	if _, v := s.a.shooter.view(win); win != nil && v == nil {
		win.Hide()
	}
}

// Claim 在用户开始框选时调用：其他显示器上选好的作废。
func (s *Screenshot) Claim(ctx context.Context) {
	win := mygo.CallerWindow(ctx)
	session, v := s.a.shooter.view(win)
	if v == nil {
		return
	}
	s.a.shooter.mu.Lock()
	views := maps.Clone(session.views)
	s.a.shooter.mu.Unlock()
	for id, other := range views {
		if id != win.ID() {
			_ = ShotClaimed.Emit(other.win, struct{}{})
		}
	}
}

// Finish 用选好的区域完成截图（未绘制标注时走零编码开销原图裁剪）。保存时先问存在哪：不想存了就回到框选界面，选好的还在。
func (s *Screenshot) Finish(ctx context.Context, token, action string, x, y, width, height int) error {
	session, v := s.a.shooter.view(mygo.CallerWindow(ctx))
	if v == nil || session.token != token {
		return nil
	}
	img := v.frame.Crop(image.Rect(x, y, x+width, y+height))
	if img == nil {
		return errors.New("选的区域是空的")
	}
	bounds, scale := shotLogicalBounds(v, x, y, width, height)
	if action != shotSave {
		s.a.shooter.finish(token, shotPick{
			img:    img,
			width:  img.Bounds().Dx(),
			height: img.Bounds().Dy(),
			scale:  scale,
			bounds: bounds,
			action: action,
		})
		return nil
	}
	return s.saveWithDialog(session, v, func(dst string) error { return writeShot(dst, img) })
}

// FinishAnnotated 用带标注的合成 PNG 完成截图（复制、保存、贴图、识别文字、翻译均包含全部标注）。
func (s *Screenshot) FinishAnnotated(ctx context.Context, token, action, pngDataURL string, x, y, width, height int) error {
	session, v := s.a.shooter.view(mygo.CallerWindow(ctx))
	if v == nil || session.token != token {
		return nil
	}
	raw, imgW, imgH, err := decodePNGDataURL(pngDataURL)
	if err != nil {
		return err
	}
	bounds, scale := shotLogicalBounds(v, x, y, width, height)
	if action != shotSave {
		s.a.shooter.finish(token, shotPick{
			pngBytes: raw,
			width:    imgW,
			height:   imgH,
			scale:    scale,
			bounds:   bounds,
			action:   action,
		})
		return nil
	}
	return s.saveWithDialog(session, v, func(dst string) error { return os.WriteFile(dst, raw, 0o600) })
}

func shotLogicalBounds(v *shotView, x, y, width, height int) (mygo.Rectangle, float64) {
	if v == nil || v.display.Bounds.Width <= 0 || v.display.Bounds.Height <= 0 || v.frame.Width <= 0 || v.frame.Height <= 0 {
		return mygo.Rectangle{}, 1
	}
	kx := float64(v.display.Bounds.Width) / float64(v.frame.Width)
	ky := float64(v.display.Bounds.Height) / float64(v.frame.Height)
	scale := float64(v.frame.Width) / float64(v.display.Bounds.Width)
	if scale <= 0 {
		scale = 1
	}
	lw := max(48, int(float64(width)*kx+0.5))
	lh := max(48, int(float64(height)*ky+0.5))
	return mygo.Rectangle{
		X:      v.display.Bounds.X + int(float64(x)*kx+0.5),
		Y:      v.display.Bounds.Y + int(float64(y)*ky+0.5),
		Width:  lw,
		Height: lh,
	}, scale
}

func (s *Screenshot) saveWithDialog(session *shotSession, v *shotView, writer func(dst string) error) error {
	mygo.GlobalShortcut.Unregister(shotEscape) // 对话框里的 Esc 是关对话框
	dir, _ := mygo.App.Path(mygo.PathPictures)
	dst, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: v.win, Title: "保存截图", DefaultPath: filepath.Join(dir, "截图 "+time.Now().Format("2006-01-02 15.04.05")+".png"),
		Filters: []mygo.FileFilter{{Name: "PNG 图片", Extensions: []string{"png"}}},
	})
	if err == nil && dst != "" {
		err = writer(dst)
	}
	if err != nil || dst == "" {
		s.a.shooter.watchEscape(session)
		return err
	}
	s.a.shooter.finish(session.token, shotPick{})
	return nil
}

func writeShot(path string, img image.Image) error {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return err
	}
	return os.WriteFile(path, buf.Bytes(), 0o600)
}

// Cancel 取消截图。
func (s *Screenshot) Cancel(token string) { s.a.shooter.finish(token, shotPick{}) }

// --- 截图，以及截完以后 ---

// builtinCapture 报告用不用内置截图与贴图界面。默认在所有平台启用自带 Snipaste 风格框选，仅当明确选择「系统的」时走系统截图。
func builtinCapture(setting, _ string) bool {
	return setting != "system"
}

// captureScreen 让用户框选屏幕上的一块，存成图片。action 是截完要做的事，用户可能在工具条上换成别的。
func (a *App) captureScreen(ctx context.Context, action string) (Shot, error) {
	dir := filepath.Join(a.paths.Cache, "ocr")
	_ = os.MkdirAll(dir, 0o700)
	cleanupOld(dir, 20)
	path := filepath.Join(dir, time.Now().Format("20060102-150405.000")+".png")

	if builtinCapture(a.config.Get().OCR.Capture, runtime.GOOS) {
		pick, err := a.shooter.run(ctx, action)
		switch {
		case err == nil && pick.img == nil && len(pick.pngBytes) == 0:
			return Shot{}, nil
		case err == nil:
			var werr error
			if len(pick.pngBytes) > 0 {
				werr = os.WriteFile(path, pick.pngBytes, 0o600)
			} else {
				werr = writeShot(path, pick.img)
			}
			return Shot{
				Path:   path,
				Action: pick.action,
				Bounds: pick.bounds,
				Scale:  pick.scale,
				Width:  pick.width,
				Height: pick.height,
			}, werr
		case errors.Is(err, errShotBusy):
			return Shot{}, nil
		}
		logError("app", "内置截图不可用，改用系统的：%v", err)
	}
	ok, err := a.systemCapture(ctx, path)
	if err != nil || !ok {
		return Shot{}, err
	}
	return Shot{Path: path, Action: action}, nil
}

// systemCapture 用系统自带的截图，存到 path。返回 false 表示用户取消了。
func (a *App) systemCapture(ctx context.Context, path string) (bool, error) {
	if runtime.GOOS != "windows" {
		return platform.CaptureRegion(ctx, path)
	}
	// Windows：调用系统截图工具，截好的图会放进剪贴板。
	before, _ := platform.ClipboardSeq()
	if err := platform.Command(ctx, "cmd", "/c", "start", "", "ms-screenclip:").Run(); err != nil {
		return false, fmt.Errorf("打开系统截图工具失败：%w", err)
	}
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
		if seq, _ := platform.ClipboardSeq(); seq != before {
			if data := mygo.Clipboard.ReadImage(); len(data) > 0 {
				return true, os.WriteFile(path, data, 0o600)
			}
			before = seq
		}
	}
	return false, nil
}

// captureCommand 是一条截图命令：先收起主窗口，截完再做 action。任何一步失败都回到识别页把原因说清楚，不会悄悄没了下文。
func (a *App) captureCommand(action string) func(context.Context, *core.Run) error {
	return func(_ context.Context, r *core.Run) error {
		r.Hide()
		go func() {
			if !platform.ScreenCaptureAllowed() {
				platform.RequestScreenCapture()
				a.showOCR(map[string]string{"error": errScreenPermission.Error()})
				return
			}
			time.Sleep(160 * time.Millisecond) // 等主窗口完全收起，免得截进图里
			shot, err := a.captureScreen(context.Background(), action)
			time.Sleep(120 * time.Millisecond) // 等截图界面退场
			switch {
			case err != nil:
				a.showOCR(map[string]string{"error": "截图失败：" + err.Error()})
			case shot.Path != "":
				a.useShot(shot)
			}
		}()
		return nil
	}
}

// useShot 处理截好的图。
func (a *App) useShot(shot Shot) {
	switch shot.Action {
	case shotOCR:
		a.showOCR(map[string]string{"image": shot.Path})
	case shotCopy:
		if err := a.host.CopyImageFile(shot.Path); err != nil {
			a.host.Notify("截图没有复制成功", err.Error())
		}
	case shotPin:
		raw, err := os.ReadFile(shot.Path)
		if err != nil {
			a.host.Notify("贴图失败", err.Error())
			return
		}
		pngBytes, w, h, err := ensurePNGBytes(raw)
		if err != nil {
			a.host.Notify("贴图失败", err.Error())
			return
		}
		if _, err := a.pinShots.openImage(pngBytes, w, h, shot.Scale, shot.Bounds); err != nil {
			a.host.Notify("贴图失败", err.Error())
		}
	case shotOCRCopy, shotTranslate:
		res, err := a.recognize(context.Background(), shot.Path)
		switch {
		case err != nil:
			a.showOCR(map[string]string{"image": shot.Path, "error": "识别失败：" + err.Error()})
		case strings.TrimSpace(res.Text) == "":
			a.showOCR(map[string]string{"image": shot.Path})
		case shot.Action == shotOCRCopy:
			mygo.Clipboard.WriteText(res.Text)
			a.host.Notify("已复制识别结果", fmt.Sprintf("%d 个字", len([]rune(res.Text))))
		default:
			a.blurGrace.Store(time.Now().Add(900 * time.Millisecond).UnixMilli())
			a.showPanelWithView(&core.View{Type: "feature", Feature: "translate", Title: "翻译", Icon: "svg:languages", Input: res.Text})
		}
	}
}
