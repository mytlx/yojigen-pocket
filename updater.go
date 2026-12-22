package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/store"
	"yojigen-pocket/internal/updater"
)

const (
	updateInitialDelay   = 20 * time.Second
	updateProgressWindow = 100 * time.Millisecond
	updateNotifyID       = "app-update"
)

// UpdateSnapshot 描述主程序版本更新的实时状态，供设置页与托盘菜单展示。
type UpdateSnapshot struct {
	CurrentVersion  string `json:"currentVersion"`
	Platform        string `json:"platform"`
	Arch            string `json:"arch"`
	Mode            string `json:"mode"`   // self | manual | dev
	Status          string `json:"status"` // idle | checking | up_to_date | available | downloading | installing | ready | error
	Channel         string `json:"channel"`
	LatestVersion   string `json:"latestVersion,omitempty"`
	ReleaseNotes    string `json:"releaseNotes,omitempty"`
	ReleaseDate     string `json:"releaseDate,omitempty"`
	ReleaseURL      string `json:"releaseUrl,omitempty"`
	ArchiveSize     int64  `json:"archiveSize,omitempty"`
	DeltaSize       int64  `json:"deltaSize,omitempty"`
	UsingDelta      bool   `json:"usingDelta,omitempty"`
	DownloadedBytes int64  `json:"downloadedBytes,omitempty"`
	TotalBytes      int64  `json:"totalBytes,omitempty"`
	LastCheckAt     string `json:"lastCheckAt,omitempty"`
	SkippedVersion  string `json:"skippedVersion,omitempty"`
	HasBadge        bool   `json:"hasBadge"` // 有未跳过的新版本或已就绪待重启
	Error           string `json:"error,omitempty"`
	MirrorActive    bool   `json:"mirrorActive,omitempty"`
}

// Updater 是暴露给前端设置页的软件更新服务。
type Updater struct{ a *App }

// State 返回当前更新状态快照。
func (u *Updater) State() UpdateSnapshot {
	if u.a.updater == nil {
		return UpdateSnapshot{
			CurrentVersion: u.a.version,
			Platform:       runtime.GOOS,
			Arch:           runtime.GOARCH,
			Mode:           "dev",
			Status:         "idle",
			Channel:        "stable",
		}
	}
	return u.a.updater.State()
}

// Check 检查主程序是否有新版本；manual 为 true 时显示曾忽略的版本并保留错误信息。
func (u *Updater) Check(_ context.Context, manual bool) UpdateSnapshot {
	if u.a.updater == nil {
		return u.State()
	}
	return u.a.updater.Check(manual)
}

// DownloadAndInstall 下载并安装已发现的新版本（使用应用生命周期上下文，关闭设置窗口后仍继续）。
func (u *Updater) DownloadAndInstall(_ context.Context) error {
	if u.a.updater == nil {
		return errors.New("更新服务尚未就绪")
	}
	return u.a.updater.DownloadAndInstall(true)
}

// Cancel 取消正在进行的检查或下载。
func (u *Updater) Cancel() {
	if u.a.updater != nil {
		u.a.updater.Cancel()
	}
}

// SkipVersion 忽略指定版本，后台自动检查不再提示该版本。
func (u *Updater) SkipVersion(version string) UpdateSnapshot {
	if u.a.updater == nil {
		return u.State()
	}
	return u.a.updater.SkipVersion(version)
}

// Relaunch 重启应用以启用已安装的新版本。
func (u *Updater) Relaunch() {
	if u.a.updater != nil {
		u.a.updater.Relaunch()
		return
	}
	mygo.App.Relaunch()
}

// OpenURL 在默认浏览器中打开外部链接（用于更新日志链接或发布页，不隐藏当前窗口）。
func (u *Updater) OpenURL(target string) error {
	if !strings.HasPrefix(target, "http://") && !strings.HasPrefix(target, "https://") {
		return errors.New("只能打开 http / https 链接")
	}
	return openExternal(target)
}

type checkedRelease struct {
	Version string
	Notes   string
	Date    string
	Meta    updater.Meta
	Install func(ctx context.Context, progress func(downloaded, total int64)) error
}

func (r *checkedRelease) preferredSize() int64 {
	if r.Meta.DeltaSize > 0 {
		return r.Meta.DeltaSize
	}
	return r.Meta.ArchiveSize
}

type appUpdater struct {
	a         *App
	source    *updater.MirrorSource
	stateFile string
	mode      string

	baseCtx    context.Context
	baseCancel context.CancelFunc

	// 可替换钩子，方便单元测试完全脱离 GUI/网络依赖运行。
	now            func() time.Time
	selfCheck      func(ctx context.Context) (*checkedRelease, error)
	manualCheck    func(ctx context.Context, beta bool) (*updater.Manifest, updater.Meta, error)
	setPrereleases func(on bool)
	relaunchFn     func()
	notifyFn       func(title, body string, onClick func())
	emitFn         func(UpdateSnapshot)
	refreshTrayFn  func()
	autoCheckCfg   func() store.UpdateConfig
	mirrorURLFn    func() string
	currentVerFn   func() string

	mu               sync.Mutex
	rt               updater.RuntimeState
	snap             UpdateSnapshot
	pending          *checkedRelease
	opCancel         context.CancelFunc
	opToken          uint64
	timer            *time.Timer
	lastFail         time.Time
	hasChecked       bool
	stopped          bool
	lastTrayKey      string
	lastProgressEmit time.Time
	powerOff         func()
}

func (a *App) initUpdater() {
	if runtime.GOOS == "windows" && !mygo.IsDev() {
		platform.SyncInstalledVersion("com.yojigen.pocket", a.version)
	}
	mode := "manual"
	if mygo.IsDev() {
		mode = "dev"
	} else if mygo.Updater.Enabled() {
		mode = "self"
	}

	u := newAppUpdater(a, mode, filepath.Join(a.paths.Data, "update-state.json"))
	mygo.Updater.SetSource(u.source)
	u.powerOff = mygo.Power.OnResume(func() { u.reschedule() })
	u.start()
	a.updater = u
}

func newAppUpdater(a *App, mode, stateFile string) *appUpdater {
	baseCtx, baseCancel := context.WithCancel(context.Background())
	u := &appUpdater{
		a:          a,
		stateFile:  stateFile,
		mode:       mode,
		baseCtx:    baseCtx,
		baseCancel: baseCancel,
		now:        time.Now,
		setPrereleases: func(on bool) {
			mygo.Updater.SetPrereleases(on)
		},
		relaunchFn: func() {
			mygo.App.Relaunch()
		},
		emitFn: func(s UpdateSnapshot) {
			UpdateChanged.Broadcast(s)
		},
		refreshTrayFn: func() {
			if a != nil {
				a.refreshTray(a.windowList())
			}
		},
		notifyFn: func(title, body string, onClick func()) {
			go func() {
				n := mygo.NewNotification(mygo.NotificationOptions{
					ID:    updateNotifyID,
					Title: title,
					Body:  body,
				})
				if onClick != nil {
					n.OnClick(onClick)
				}
				if err := n.Show(); err != nil {
					logError("updater", "发送更新通知失败：%v", err)
				}
			}()
		},
		autoCheckCfg: func() store.UpdateConfig {
			if a != nil && a.config != nil {
				return a.config.Get().Update
			}
			return store.DefaultConfig().Update
		},
		mirrorURLFn: func() string {
			if a != nil && a.config != nil {
				return a.config.Get().Plugins.MirrorURL
			}
			return ""
		},
		currentVerFn: func() string {
			if a != nil {
				return a.version
			}
			return ""
		},
	}

	u.source = &updater.MirrorSource{
		MirrorURL:      u.mirrorURLFn,
		CurrentVersion: u.currentVerFn,
	}
	u.selfCheck = func(ctx context.Context) (*checkedRelease, error) {
		up, err := mygo.Updater.Check(ctx)
		if err != nil || up == nil {
			return nil, err
		}
		meta := u.source.LastMeta()
		date := meta.Date
		if date == "" && !up.Date.IsZero() {
			date = up.Date.UTC().Format(time.RFC3339)
		}
		notes := up.Notes
		if notes == "" {
			notes = meta.Notes
		}
		return &checkedRelease{
			Version: up.Version,
			Notes:   notes,
			Date:    date,
			Meta:    meta,
			Install: up.Install,
		}, nil
	}
	u.manualCheck = func(ctx context.Context, beta bool) (*updater.Manifest, updater.Meta, error) {
		return u.source.FetchManifest(ctx, beta)
	}
	return u
}

func (u *appUpdater) start() {
	cfg := u.autoCheckCfg()
	u.setPrereleases(cfg.Channel == "beta")

	curVer := u.currentVerFn()
	rt := updater.LoadState(u.stateFile)
	dirty := updater.ClearStaleForVersion(&rt, curVer)
	if cfg.Channel != "beta" && strings.Contains(rt.CachedVersion, "-") {
		updater.ClearCachedRelease(&rt)
		dirty = true
	}
	if dirty {
		_ = updater.SaveState(u.stateFile, rt)
	}

	snap := UpdateSnapshot{
		CurrentVersion: curVer,
		Platform:       runtime.GOOS,
		Arch:           runtime.GOARCH,
		Mode:           u.mode,
		Status:         "idle",
		Channel:        cfg.Channel,
		LastCheckAt:    rt.LastCheckAt,
		SkippedVersion: rt.SkippedVersion,
		MirrorActive:   strings.TrimSpace(u.mirrorURLFn()) != "",
	}
	if rt.CachedVersion != "" && updater.IsNewerVersion(rt.CachedVersion, u.compareVersion()) {
		ver := strings.TrimPrefix(rt.CachedVersion, "v")
		if rt.SkippedVersion != ver {
			snap.Status = "available"
			snap.LatestVersion = ver
			snap.ReleaseNotes = rt.CachedNotes
			snap.ReleaseDate = rt.CachedDate
			snap.ReleaseURL = rt.CachedReleaseURL
			snap.ArchiveSize = rt.CachedArchiveSize
			snap.DeltaSize = rt.CachedDeltaSize
			snap.HasBadge = true
		}
	}

	u.mu.Lock()
	u.rt = rt
	u.snap = snap
	u.lastTrayKey = trayUpdateKey(snap)
	u.mu.Unlock()

	logDebug("updater", "更新器已初始化（模式：%s，通道：%s，当前版本：%s）", u.mode, cfg.Channel, curVer)
	u.reschedule()
}

func (u *appUpdater) State() UpdateSnapshot {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.snap
}

func (u *appUpdater) ApplyConfig(cfg *store.Config) {
	if cfg == nil {
		return
	}
	u.setPrereleases(cfg.Update.Channel == "beta")

	var cancelOld context.CancelFunc
	var needRefreshTray bool
	u.mu.Lock()
	channelChanged := u.snap.Channel != cfg.Update.Channel
	u.snap.Channel = cfg.Update.Channel
	u.snap.MirrorActive = strings.TrimSpace(cfg.Plugins.MirrorURL) != ""
	if channelChanged {
		if u.snap.Status == "checking" && u.opCancel != nil {
			cancelOld = u.opCancel
			u.opToken++
			u.opCancel = nil
		}
		if u.snap.Status != "downloading" && u.snap.Status != "installing" && u.snap.Status != "ready" {
			u.pending = nil
			updater.ClearCachedRelease(&u.rt)
			_ = updater.SaveState(u.stateFile, u.rt)
			u.snap.Status = "idle"
			u.snap.LatestVersion = ""
			u.snap.ReleaseNotes = ""
			u.snap.ReleaseDate = ""
			u.snap.ReleaseURL = ""
			u.snap.ArchiveSize = 0
			u.snap.DeltaSize = 0
			u.snap.Error = ""
			u.snap.HasBadge = false
		}
	}
	snap := u.snap
	needRefreshTray = u.trayKeyChangedLocked(snap)
	u.mu.Unlock()

	if cancelOld != nil {
		cancelOld()
	}
	u.emitFn(snap)
	if needRefreshTray {
		u.refreshTrayFn()
	}
	u.reschedule()
}

func (u *appUpdater) Check(manual bool) UpdateSnapshot {
	u.mu.Lock()
	if u.stopped {
		snap := u.snap
		u.mu.Unlock()
		return snap
	}
	switch u.snap.Status {
	case "checking", "downloading", "installing", "ready":
		snap := u.snap
		u.mu.Unlock()
		return snap
	}
	prevSnap := u.snap
	if u.timer != nil {
		u.timer.Stop()
		u.timer = nil
	}
	u.hasChecked = true
	u.opToken++
	token := u.opToken
	opCtx, cancel := context.WithCancel(u.baseCtx)
	u.opCancel = cancel
	u.snap.Status = "checking"
	u.snap.Error = ""
	u.snap.DownloadedBytes = 0
	u.snap.TotalBytes = 0
	u.snap.UsingDelta = false
	beta := u.snap.Channel == "beta"
	mode := u.mode
	compareVer := u.compareVersion()
	checkingSnap := u.snap
	u.mu.Unlock()

	u.emitFn(checkingSnap)

	var rel *checkedRelease
	var err error
	if mode == "self" {
		rel, err = u.selfCheck(opCtx)
	} else {
		var m *updater.Manifest
		var meta updater.Meta
		m, meta, err = u.manualCheck(opCtx, beta)
		if err == nil && m != nil && updater.IsNewerVersion(m.Version, compareVer) {
			date := meta.Date
			if date == "" {
				date = m.Date
			}
			rel = &checkedRelease{
				Version: m.Version,
				Notes:   m.Notes,
				Date:    date,
				Meta:    meta,
			}
		}
	}

	canceled := opCtx.Err() != nil
	cancel()

	var (
		finalSnap       UpdateSnapshot
		needTrayRefresh bool
		notifyVer       string
		shouldAutoDL    bool
	)

	u.mu.Lock()
	if u.opToken != token {
		snap := u.snap
		u.mu.Unlock()
		return snap
	}
	u.opCancel = nil

	if canceled {
		u.snap = prevSnap
		u.snap.Channel = u.autoCheckCfg().Channel
		u.snap.MirrorActive = strings.TrimSpace(u.mirrorURLFn()) != ""
		finalSnap = u.snap
		needTrayRefresh = u.trayKeyChangedLocked(finalSnap)
		u.mu.Unlock()
		u.emitFn(finalSnap)
		if needTrayRefresh {
			u.refreshTrayFn()
		}
		u.reschedule()
		return finalSnap
	}

	if err != nil {
		u.lastFail = u.now()
		logWarn("updater", "检查更新失败：%v", err)
		if manual {
			u.snap.Status = "error"
			u.snap.Error = friendlyUpdateError(err)
		} else {
			u.snap = prevSnap
			u.snap.Channel = u.autoCheckCfg().Channel
			u.snap.MirrorActive = strings.TrimSpace(u.mirrorURLFn()) != ""
		}
		finalSnap = u.snap
		needTrayRefresh = u.trayKeyChangedLocked(finalSnap)
		u.mu.Unlock()
		u.emitFn(finalSnap)
		if needTrayRefresh {
			u.refreshTrayFn()
		}
		u.reschedule()
		return finalSnap
	}

	u.lastFail = time.Time{}
	nowStr := u.now().UTC().Format(time.RFC3339)
	u.rt.LastCheckAt = nowStr
	u.snap.LastCheckAt = nowStr
	u.snap.Error = ""

	if rel == nil {
		u.pending = nil
		updater.ClearCachedRelease(&u.rt)
		u.snap.Status = "up_to_date"
		u.snap.LatestVersion = ""
		u.snap.ReleaseNotes = ""
		u.snap.ReleaseDate = ""
		u.snap.ReleaseURL = ""
		u.snap.ArchiveSize = 0
		u.snap.DeltaSize = 0
		u.snap.HasBadge = false
		_ = updater.SaveState(u.stateFile, u.rt)
		finalSnap = u.snap
		needTrayRefresh = u.trayKeyChangedLocked(finalSnap)
		u.mu.Unlock()
		u.emitFn(finalSnap)
		if needTrayRefresh {
			u.refreshTrayFn()
		}
		u.reschedule()
		return finalSnap
	}

	ver := strings.TrimPrefix(strings.TrimSpace(rel.Version), "v")
	skipped := u.rt.SkippedVersion == ver
	if !manual && skipped {
		u.pending = nil
		u.snap.Status = "up_to_date"
		u.snap.LatestVersion = ""
		u.snap.ReleaseNotes = ""
		u.snap.ReleaseDate = ""
		u.snap.ReleaseURL = ""
		u.snap.ArchiveSize = 0
		u.snap.DeltaSize = 0
		u.snap.HasBadge = false
		_ = updater.SaveState(u.stateFile, u.rt)
		finalSnap = u.snap
		needTrayRefresh = u.trayKeyChangedLocked(finalSnap)
		u.mu.Unlock()
		u.emitFn(finalSnap)
		if needTrayRefresh {
			u.refreshTrayFn()
		}
		u.reschedule()
		return finalSnap
	}

	u.pending = rel
	u.rt.CachedVersion = ver
	u.rt.CachedNotes = rel.Notes
	u.rt.CachedDate = rel.Date
	u.rt.CachedReleaseURL = rel.Meta.ReleaseURL
	u.rt.CachedArchiveSize = rel.Meta.ArchiveSize
	u.rt.CachedDeltaSize = rel.Meta.DeltaSize

	u.snap.Status = "available"
	u.snap.LatestVersion = ver
	u.snap.ReleaseNotes = rel.Notes
	u.snap.ReleaseDate = rel.Date
	u.snap.ReleaseURL = rel.Meta.ReleaseURL
	u.snap.ArchiveSize = rel.Meta.ArchiveSize
	u.snap.DeltaSize = rel.Meta.DeltaSize
	u.snap.HasBadge = !skipped

	cfg := u.autoCheckCfg()
	shouldAutoDL = !manual && mode == "self" && cfg.AutoDownload && !skipped
	if !manual && !skipped && !shouldAutoDL && u.rt.NotifiedVersion != ver {
		u.rt.NotifiedVersion = ver
		notifyVer = ver
	}
	_ = updater.SaveState(u.stateFile, u.rt)
	finalSnap = u.snap
	needTrayRefresh = u.trayKeyChangedLocked(finalSnap)
	u.mu.Unlock()

	logInfo("updater", "发现新版本 v%s", ver)
	u.emitFn(finalSnap)
	if needTrayRefresh {
		u.refreshTrayFn()
	}
	if notifyVer != "" {
		u.notifyAvailable(notifyVer)
	}
	if shouldAutoDL {
		if dlErr := u.DownloadAndInstall(false); dlErr != nil {
			logWarn("updater", "后台自动下载更新失败：%v", dlErr)
		}
		return u.State()
	}
	u.reschedule()
	return finalSnap
}

func (u *appUpdater) DownloadAndInstall(manual bool) error {
	u.mu.Lock()
	if u.stopped {
		u.mu.Unlock()
		return errors.New("应用正在退出")
	}
	if u.mode != "self" {
		u.mu.Unlock()
		return errors.New("当前安装方式不支持自动替换，请前往发布页下载安装包")
	}
	switch u.snap.Status {
	case "ready":
		u.mu.Unlock()
		return nil
	case "downloading", "installing":
		u.mu.Unlock()
		return errors.New("正在下载安装更新")
	}
	rel := u.pending
	u.mu.Unlock()

	if rel == nil {
		snap := u.Check(true)
		u.mu.Lock()
		rel = u.pending
		u.mu.Unlock()
		if rel == nil {
			if snap.Error != "" {
				return errors.New(snap.Error)
			}
			return errors.New("当前已是最新版本")
		}
	}

	u.mu.Lock()
	if u.snap.Status == "downloading" || u.snap.Status == "installing" || u.snap.Status == "ready" {
		u.mu.Unlock()
		return nil
	}
	if u.timer != nil {
		u.timer.Stop()
		u.timer = nil
	}
	prevSnap := u.snap
	u.opToken++
	token := u.opToken
	opCtx, cancel := context.WithCancel(u.baseCtx)
	u.opCancel = cancel
	u.lastProgressEmit = time.Time{}

	u.snap.Status = "downloading"
	u.snap.Error = ""
	u.snap.DownloadedBytes = 0
	u.snap.TotalBytes = rel.preferredSize()
	u.snap.UsingDelta = rel.Meta.DeltaSize > 0
	hasMirror := u.snap.MirrorActive
	ver := strings.TrimPrefix(strings.TrimSpace(rel.Version), "v")
	startSnap := u.snap
	u.mu.Unlock()

	u.emitFn(startSnap)

	progressFn := func(downloaded, total int64) {
		var emitSnap *UpdateSnapshot
		u.mu.Lock()
		if u.opToken == token && opCtx.Err() == nil {
			u.snap.DownloadedBytes = downloaded
			if total > 0 {
				u.snap.TotalBytes = total
			}
			u.snap.UsingDelta = rel.Meta.DeltaSize > 0 && total == rel.Meta.DeltaSize
			// 下载完转入「安装中」；增量补丁下完却用不上时，mygo 会改下完整包，进度从头开始，这时要切回「下载中」。
			phase := "downloading"
			if total > 0 && downloaded >= total {
				phase = "installing"
			}
			phaseChanged := u.snap.Status != phase
			u.snap.Status = phase
			now := time.Now()
			if phaseChanged || u.lastProgressEmit.IsZero() || now.Sub(u.lastProgressEmit) >= updateProgressWindow {
				u.lastProgressEmit = now
				cp := u.snap
				emitSnap = &cp
			}
		}
		u.mu.Unlock()
		if emitSnap != nil {
			u.emitFn(*emitSnap)
		}
	}

	err := rel.Install(opCtx, progressFn)
	if err != nil && opCtx.Err() == nil && hasMirror {
		logWarn("updater", "通过镜像下载或校验 v%s 失败，尝试直连 GitHub 重试：%v", ver, err)
		u.mu.Lock()
		if u.opToken == token {
			u.snap.Status = "downloading"
			u.snap.DownloadedBytes = 0
			u.snap.TotalBytes = rel.preferredSize()
			u.lastProgressEmit = time.Time{}
			cp := u.snap
			u.mu.Unlock()
			u.emitFn(cp)
		} else {
			u.mu.Unlock()
		}
		err = rel.Install(updater.WithBypassMirror(opCtx), progressFn)
	}

	canceled := opCtx.Err() != nil
	cancel()

	u.mu.Lock()
	if u.opToken != token {
		u.mu.Unlock()
		return nil
	}
	u.opCancel = nil

	if canceled {
		u.snap = prevSnap
		u.snap.Channel = u.autoCheckCfg().Channel
		u.snap.MirrorActive = strings.TrimSpace(u.mirrorURLFn()) != ""
		cp := u.snap
		needTray := u.trayKeyChangedLocked(cp)
		u.mu.Unlock()
		u.emitFn(cp)
		if needTray {
			u.refreshTrayFn()
		}
		u.reschedule()
		return nil
	}

	if err != nil {
		msg := friendlyUpdateError(err)
		logWarn("updater", "安装 v%s 失败：%v", ver, err)
		if manual {
			u.snap.Status = "error"
			u.snap.Error = msg
		} else {
			u.snap = prevSnap
			u.snap.Channel = u.autoCheckCfg().Channel
			u.snap.MirrorActive = strings.TrimSpace(u.mirrorURLFn()) != ""
		}
		cp := u.snap
		needTray := u.trayKeyChangedLocked(cp)
		u.mu.Unlock()
		u.emitFn(cp)
		if needTray {
			u.refreshTrayFn()
		}
		u.reschedule()
		return errors.New(msg)
	}

	u.snap.Status = "ready"
	if u.snap.TotalBytes > 0 {
		u.snap.DownloadedBytes = u.snap.TotalBytes
	}
	u.snap.HasBadge = true
	u.snap.Error = ""
	if u.rt.SkippedVersion == ver {
		u.rt.SkippedVersion = ""
		u.snap.SkippedVersion = ""
	}
	notifyReady := !manual && u.rt.NotifiedVersion != "ready:"+ver
	if notifyReady {
		u.rt.NotifiedVersion = "ready:" + ver
	}
	_ = updater.SaveState(u.stateFile, u.rt)
	cp := u.snap
	needTray := u.trayKeyChangedLocked(cp)
	u.mu.Unlock()

	logInfo("updater", "新版本 v%s 已下载并安装就绪，重启后生效", ver)
	u.emitFn(cp)
	if needTray {
		u.refreshTrayFn()
	}
	if notifyReady {
		u.notifyReady(ver)
	}
	return nil
}

func (u *appUpdater) Cancel() {
	u.mu.Lock()
	cancel := u.opCancel
	u.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (u *appUpdater) SkipVersion(version string) UpdateSnapshot {
	u.mu.Lock()
	ver := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if ver == "" {
		ver = u.snap.LatestVersion
	}
	if ver != "" {
		u.rt.SkippedVersion = ver
		u.snap.SkippedVersion = ver
		if u.snap.LatestVersion == ver && u.snap.Status != "ready" {
			u.snap.HasBadge = false
		}
		_ = updater.SaveState(u.stateFile, u.rt)
	}
	cp := u.snap
	needTray := u.trayKeyChangedLocked(cp)
	u.mu.Unlock()

	u.emitFn(cp)
	if needTray {
		u.refreshTrayFn()
	}
	return cp
}

func (u *appUpdater) Relaunch() {
	u.relaunchFn()
}

func (u *appUpdater) Stop() {
	u.mu.Lock()
	u.stopped = true
	if u.timer != nil {
		u.timer.Stop()
		u.timer = nil
	}
	powerOff := u.powerOff
	u.powerOff = nil
	u.mu.Unlock()
	if powerOff != nil {
		powerOff()
	}
	u.baseCancel()
}

func (u *appUpdater) reschedule() {
	cfg := u.autoCheckCfg()
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.timer != nil {
		u.timer.Stop()
		u.timer = nil
	}
	if u.stopped || u.mode == "dev" || !cfg.AutoCheck {
		return
	}
	switch u.snap.Status {
	case "checking", "downloading", "installing", "ready":
		return
	}
	var lastCheck time.Time
	if u.rt.LastCheckAt != "" {
		lastCheck, _ = time.Parse(time.RFC3339, u.rt.LastCheckAt)
	}
	interval := time.Duration(max(cfg.IntervalHours, 1)) * time.Hour
	delay := updater.NextCheckDelay(u.now(), lastCheck, u.lastFail, interval, updateInitialDelay, u.hasChecked)
	u.timer = time.AfterFunc(delay, func() {
		u.Check(false)
	})
}

func (u *appUpdater) compareVersion() string {
	if v := strings.TrimSpace(u.currentVerFn()); v != "" {
		return v
	}
	return "0.0.0-dev"
}

func (u *appUpdater) trayKeyChangedLocked(snap UpdateSnapshot) bool {
	key := trayUpdateKey(snap)
	if key == u.lastTrayKey {
		return false
	}
	u.lastTrayKey = key
	return true
}

func trayUpdateKey(snap UpdateSnapshot) string {
	switch {
	case snap.Status == "ready" && snap.LatestVersion != "":
		return "ready:" + snap.LatestVersion
	case snap.Status == "available" && snap.HasBadge && snap.LatestVersion != "":
		return "available:" + snap.LatestVersion
	default:
		return "normal"
	}
}

func (u *appUpdater) notifyAvailable(ver string) {
	if u.notifyFn == nil {
		return
	}
	u.notifyFn(
		"Yojigen Pocket 有新版本",
		fmt.Sprintf("新版本 v%s 已发布，点击查看更新内容", ver),
		func() {
			if u.a != nil {
				u.a.openSettings("about", "")
			}
		},
	)
}

func (u *appUpdater) notifyReady(ver string) {
	if u.notifyFn == nil {
		return
	}
	u.notifyFn(
		"Yojigen Pocket 更新已就绪",
		fmt.Sprintf("新版本 v%s 已下载完成，重启或下次启动即可生效", ver),
		func() {
			if u.a != nil {
				u.a.openSettings("about", "")
			}
		},
	)
}

func friendlyUpdateError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	msg = strings.TrimPrefix(msg, "mygo: checking for updates: ")
	msg = strings.TrimPrefix(msg, "mygo: installing the update: ")
	return msg
}
