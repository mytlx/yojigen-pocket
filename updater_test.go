package main

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"yojigen-pocket/internal/store"
	"yojigen-pocket/internal/updater"
)

func newTestUpdater(t *testing.T, mode string, cfg store.UpdateConfig) (*appUpdater, *store.UpdateConfig, *string) {
	t.Helper()
	cfgCopy := cfg
	mirror := ""
	ver := "0.3.1"
	statePath := filepath.Join(t.TempDir(), "update-state.json")

	u := newAppUpdater(nil, mode, statePath)
	u.autoCheckCfg = func() store.UpdateConfig { return cfgCopy }
	u.mirrorURLFn = func() string { return mirror }
	u.currentVerFn = func() string { return ver }
	u.setPrereleases = func(bool) {}
	u.relaunchFn = func() {}
	u.refreshTrayFn = func() {}
	u.emitFn = func(UpdateSnapshot) {}
	u.notifyFn = func(string, string, func()) {}
	t.Cleanup(u.Stop)
	return u, &cfgCopy, &mirror
}

func TestAppUpdaterSelfFlowAndMirrorFallback(t *testing.T) {
	u, _, mirror := newTestUpdater(t, "self", store.UpdateConfig{
		AutoCheck:     false,
		IntervalHours: 24,
		Channel:       "stable",
	})
	*mirror = "https://gh-proxy.com/"

	var emitted []string
	var emitMu sync.Mutex
	u.emitFn = func(s UpdateSnapshot) {
		emitMu.Lock()
		emitted = append(emitted, s.Status)
		emitMu.Unlock()
	}

	var installCalls atomic.Int32
	u.selfCheck = func(context.Context) (*checkedRelease, error) {
		return &checkedRelease{
			Version: "0.4.0",
			Notes:   "### 新功能\n\n- 在线更新",
			Date:    "2026-12-15T12:00:00Z",
			Meta: updater.Meta{
				Version:     "0.4.0",
				ReleaseURL:  "https://github.com/mytlx/yojigen-pocket/releases/tag/v0.4.0",
				ArchiveSize: 10 << 20,
				DeltaSize:   2 << 20,
			},
			Install: func(ctx context.Context, progress func(downloaded, total int64)) error {
				call := installCalls.Add(1)
				if call == 1 {
					// 模拟镜像返回损坏数据，期望自动绕过镜像直连重试一次。
					return errors.New("mirror returned corrupted archive")
				}
				progress(1<<20, 2<<20)
				progress(2<<20, 2<<20)
				return nil
			},
		}, nil
	}
	u.start()

	snap := u.Check(true)
	if snap.Status != "available" || !snap.HasBadge || snap.LatestVersion != "0.4.0" || snap.DeltaSize != 2<<20 {
		t.Fatalf("unexpected available snap: %+v", snap)
	}

	if err := u.DownloadAndInstall(true); err != nil {
		t.Fatalf("DownloadAndInstall failed: %v", err)
	}
	if installCalls.Load() != 2 {
		t.Fatalf("expected mirror fallback retry (2 calls), got %d", installCalls.Load())
	}
	final := u.State()
	if final.Status != "ready" || !final.HasBadge {
		t.Fatalf("expected ready state, got %+v", final)
	}
	if !final.UsingDelta || final.DownloadedBytes != 2<<20 {
		t.Fatalf("expected delta progress recorded, got %+v", final)
	}

	var relaunched atomic.Bool
	u.relaunchFn = func() { relaunched.Store(true) }
	u.Relaunch()
	if !relaunched.Load() {
		t.Fatal("expected Relaunch hook called")
	}

	emitMu.Lock()
	defer emitMu.Unlock()
	if len(emitted) < 4 {
		t.Fatalf("expected state transition emits, got %v", emitted)
	}
}

func TestAppUpdaterCancelAndConcurrentCheck(t *testing.T) {
	u, _, _ := newTestUpdater(t, "self", store.UpdateConfig{
		AutoCheck:     false,
		IntervalHours: 24,
		Channel:       "stable",
	})

	started := make(chan struct{})
	var startOnce sync.Once
	releaseCheck := make(chan struct{})
	var checkCount atomic.Int32
	u.selfCheck = func(ctx context.Context) (*checkedRelease, error) {
		checkCount.Add(1)
		startOnce.Do(func() { close(started) })
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-releaseCheck:
			return &checkedRelease{
				Version: "0.4.0",
				Meta:    updater.Meta{Version: "0.4.0", ArchiveSize: 1000},
				Install: func(ctx context.Context, _ func(int64, int64)) error {
					<-ctx.Done()
					return ctx.Err()
				},
			}, nil
		}
	}
	u.start()

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		u.Check(true)
	}()
	<-started

	// 并发检查应当直接返回 checking 快照而不重复发请求。
	dup := u.Check(true)
	if dup.Status != "checking" {
		t.Fatalf("expected concurrent Check to see checking, got %q", dup.Status)
	}
	close(releaseCheck)
	wg.Wait()
	if checkCount.Load() != 1 {
		t.Fatalf("expected single check execution, got %d", checkCount.Load())
	}

	// 开始下载后取消，应回到 available 且不报错。
	dlDone := make(chan error, 1)
	go func() {
		dlDone <- u.DownloadAndInstall(true)
	}()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if u.State().Status == "downloading" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	u.Cancel()
	if err := <-dlDone; err != nil {
		t.Fatalf("canceled DownloadAndInstall should return nil, got %v", err)
	}
	if st := u.State().Status; st != "available" {
		t.Fatalf("expected status restored to available after cancel, got %q", st)
	}
}

func TestAppUpdaterSkipAutoDownloadAndManualMode(t *testing.T) {
	u, cfg, _ := newTestUpdater(t, "self", store.UpdateConfig{
		AutoCheck:     false,
		IntervalHours: 24,
		AutoDownload:  true,
		Channel:       "stable",
	})

	var notifications []string
	u.notifyFn = func(title, body string, _ func()) {
		notifications = append(notifications, title+":"+body)
	}
	u.selfCheck = func(context.Context) (*checkedRelease, error) {
		return &checkedRelease{
			Version: "0.4.0",
			Meta:    updater.Meta{Version: "0.4.0", ArchiveSize: 512},
			Install: func(context.Context, func(int64, int64)) error {
				return nil
			},
		}, nil
	}
	u.start()

	// 先忽略 0.4.0，后台检查不应触发自动下载或角标。
	u.SkipVersion("0.4.0")
	bgSnap := u.Check(false)
	if bgSnap.HasBadge || bgSnap.Status != "up_to_date" {
		t.Fatalf("skipped version should be silent in background check: %+v", bgSnap)
	}

	// 手动检查仍可看到 0.4.0；若切换通道为 stable/beta 后会清除缓存。
	manualSnap := u.Check(true)
	if manualSnap.Status != "available" || manualSnap.LatestVersion != "0.4.0" {
		t.Fatalf("manual check should still show skipped version: %+v", manualSnap)
	}

	// 清掉跳过并测试新版本 0.4.1 自动静默下载就绪通知。
	u.selfCheck = func(context.Context) (*checkedRelease, error) {
		return &checkedRelease{
			Version: "0.4.1",
			Meta:    updater.Meta{Version: "0.4.1", ArchiveSize: 512},
			Install: func(context.Context, func(int64, int64)) error {
				return nil
			},
		}, nil
	}
	autoSnap := u.Check(false)
	if autoSnap.Status != "ready" || !autoSnap.HasBadge {
		t.Fatalf("expected AutoDownload to reach ready, got %+v", autoSnap)
	}
	if len(notifications) != 1 {
		t.Fatalf("expected 1 ready notification, got %v", notifications)
	}

	// 切换通道时，ready 状态保留，不打断已安装待重启。
	cfg.Channel = "beta"
	u.ApplyConfig(&store.Config{Update: *cfg})
	if u.State().Status != "ready" {
		t.Fatalf("switching channel should not drop already-installed ready update")
	}

	// 只读目录 manual 模式：可检查新版本，但拒绝自安装。
	um, _, _ := newTestUpdater(t, "manual", store.UpdateConfig{Channel: "stable"})
	um.manualCheck = func(context.Context, bool) (*updater.Manifest, updater.Meta, error) {
		return &updater.Manifest{Version: "0.5.0", Notes: "notes", URL: "https://example.com/a.tar.gz", Size: 100, Signature: "sig"},
			updater.Meta{Version: "0.5.0", ReleaseURL: "https://github.com/mytlx/yojigen-pocket/releases/tag/v0.5.0", ArchiveSize: 100},
			nil
	}
	um.start()
	mSnap := um.Check(true)
	if mSnap.Status != "available" || mSnap.Mode != "manual" || mSnap.LatestVersion != "0.5.0" {
		t.Fatalf("unexpected manual mode check snapshot: %+v", mSnap)
	}
	if err := um.DownloadAndInstall(true); err == nil {
		t.Fatal("expected manual mode DownloadAndInstall to return error")
	}
}

// 增量补丁下载完但用不上时，mygo 会改下完整包，进度从 0 重新开始：状态要从「安装中」切回「下载中」。
func TestAppUpdaterDeltaFallbackBackToDownloading(t *testing.T) {
	u, _, _ := newTestUpdater(t, "self", store.UpdateConfig{
		AutoCheck:     false,
		IntervalHours: 24,
		Channel:       "stable",
	})
	var phases []UpdateSnapshot
	u.selfCheck = func(context.Context) (*checkedRelease, error) {
		return &checkedRelease{
			Version: "0.4.0",
			Meta:    updater.Meta{Version: "0.4.0", ArchiveSize: 10 << 20, DeltaSize: 2 << 20},
			Install: func(_ context.Context, progress func(downloaded, total int64)) error {
				progress(2<<20, 2<<20) // 增量补丁下载完
				phases = append(phases, u.State())
				progress(1<<20, 10<<20) // 补丁用不上，改下完整包
				phases = append(phases, u.State())
				progress(10<<20, 10<<20)
				phases = append(phases, u.State())
				return nil
			},
		}, nil
	}
	u.start()
	u.Check(true)
	if err := u.DownloadAndInstall(true); err != nil {
		t.Fatalf("DownloadAndInstall failed: %v", err)
	}
	if len(phases) != 3 {
		t.Fatalf("expected 3 progress phases, got %d", len(phases))
	}
	if s := phases[0]; s.Status != "installing" || !s.UsingDelta {
		t.Fatalf("after delta downloaded: %+v", s)
	}
	if s := phases[1]; s.Status != "downloading" || s.UsingDelta || s.DownloadedBytes != 1<<20 || s.TotalBytes != 10<<20 {
		t.Fatalf("after falling back to the archive: %+v", s)
	}
	if s := phases[2]; s.Status != "installing" {
		t.Fatalf("after archive downloaded: %+v", s)
	}
	if s := u.State(); s.Status != "ready" {
		t.Fatalf("expected ready, got %+v", s)
	}
}
