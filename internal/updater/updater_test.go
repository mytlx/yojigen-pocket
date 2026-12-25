package updater

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMirrorSourceStableAndFallback(t *testing.T) {
	var directHits, mirrorHits atomic.Int32

	manifestPayload := Manifest{
		Version:   "0.4.0",
		Notes:     "### 新功能\n\n- 支持自动更新",
		Date:      "2026-12-15T12:00:00Z",
		URL:       "https://github.com/mytlx/yojigen-pocket/releases/download/v0.4.0/app.tar.gz",
		Size:      10240,
		Signature: "sig==",
		Deltas: []Delta{
			{From: "0.3.1", URL: "https://github.com/mytlx/yojigen-pocket/releases/download/v0.4.0/delta.delta", Size: 2048, Signature: "dsig=="},
		},
	}

	directSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		directHits.Add(1)
		switch r.URL.Path {
		case "/mytlx/yojigen-pocket/releases/latest/download/update-windows-amd64.json":
			_ = json.NewEncoder(w).Encode(manifestPayload)
		case "/archive.tar.gz":
			_, _ = w.Write([]byte("direct-archive"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer directSrv.Close()

	var mirrorFail atomic.Bool
	mirrorFail.Store(true)
	mirrorSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mirrorHits.Add(1)
		if mirrorFail.Load() {
			http.Error(w, "bad gateway", http.StatusBadGateway)
			return
		}
		if strings.HasSuffix(r.URL.Path, "update-windows-amd64.json") {
			_ = json.NewEncoder(w).Encode(manifestPayload)
			return
		}
		_, _ = w.Write([]byte("mirror-archive"))
	}))
	defer mirrorSrv.Close()

	mirrorURL := mirrorSrv.URL + "/"
	src := &MirrorSource{
		Repo:           "mytlx/yojigen-pocket",
		Target:         "windows-amd64",
		GitHubBase:     directSrv.URL,
		MirrorURL:      func() string { return mirrorURL },
		CurrentVersion: func() string { return "0.3.1" },
		Client:         directSrv.Client(),
	}

	// 镜像返回 502 时自动回退到直连
	m, meta, err := src.FetchManifest(context.Background(), false)
	if err != nil {
		t.Fatalf("FetchManifest failed: %v", err)
	}
	if m.Version != "0.4.0" || meta.ArchiveSize != 10240 || meta.DeltaSize != 2048 {
		t.Fatalf("unexpected manifest/meta: %+v %+v", m, meta)
	}
	if mirrorHits.Load() != 1 || directHits.Load() != 1 {
		t.Fatalf("expected 1 mirror hit and 1 direct fallback, got mirror=%d direct=%d", mirrorHits.Load(), directHits.Load())
	}

	// 镜像正常时优先命中镜像；WithBypassMirror 时绕过镜像直连
	mirrorFail.Store(false)
	rc, err := src.Open(context.Background(), directSrv.URL+"/archive.tar.gz")
	if err != nil {
		t.Fatalf("Open via mirror failed: %v", err)
	}
	got, _ := io.ReadAll(rc)
	rc.Close()
	if string(got) != "mirror-archive" {
		t.Fatalf("expected mirror body, got %q", got)
	}

	rc2, err := src.Open(WithBypassMirror(context.Background()), directSrv.URL+"/archive.tar.gz")
	if err != nil {
		t.Fatalf("Open bypass mirror failed: %v", err)
	}
	got2, _ := io.ReadAll(rc2)
	rc2.Close()
	if string(got2) != "direct-archive" {
		t.Fatalf("expected direct body when mirror bypassed, got %q", got2)
	}
}

func TestMirrorSourcePrereleaseSelection(t *testing.T) {
	var ghSrv *httptest.Server
	ghSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/mytlx/yojigen-pocket/releases":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"tag_name": "extensions", "draft": false, "prerelease": true},
				{"tag_name": "ext-editors-v9.9.9", "draft": false, "prerelease": false},
				{"tag_name": "v0.5.0-alpha.1", "draft": true, "prerelease": true},
				{"tag_name": "v0.4.0-beta.10", "draft": false, "prerelease": true},
				{"tag_name": "v0.4.0-beta.2", "draft": false, "prerelease": true},
				{"tag_name": "v0.3.1", "draft": false, "prerelease": false},
			})
		case "/mytlx/yojigen-pocket/releases/download/v0.4.0-beta.10/update-darwin-arm64.json":
			_ = json.NewEncoder(w).Encode(Manifest{
				Version:   "0.4.0-beta.10",
				Notes:     "beta notes",
				URL:       ghSrv.URL + "/mytlx/yojigen-pocket/releases/download/v0.4.0-beta.10/app.tar.gz",
				Size:      5000,
				Signature: "sig==",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ghSrv.Close()

	src := &MirrorSource{
		Repo:       "mytlx/yojigen-pocket",
		Target:     "darwin-arm64",
		GitHubAPI:  ghSrv.URL,
		GitHubBase: ghSrv.URL,
		Client:     ghSrv.Client(),
	}

	m, meta, err := src.FetchManifest(context.Background(), true)
	if err != nil {
		t.Fatalf("FetchManifest prerelease failed: %v", err)
	}
	if m.Version != "0.4.0-beta.10" || meta.Tag != "v0.4.0-beta.10" {
		t.Fatalf("expected v0.4.0-beta.10, got version=%q tag=%q", m.Version, meta.Tag)
	}
}

func TestStateAndNextCheckDelay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data", "update-state.json")
	st := RuntimeState{
		LastCheckAt:       "2026-12-15T10:00:00Z",
		SkippedVersion:    "0.4.0",
		NotifiedVersion:   "0.4.0",
		CachedVersion:     "0.4.0",
		CachedNotes:       "notes",
		CachedArchiveSize: 1234,
	}
	if err := SaveState(path, st); err != nil {
		t.Fatalf("SaveState failed: %v", err)
	}
	loaded := LoadState(path)
	if loaded.SkippedVersion != "0.4.0" || loaded.CachedArchiveSize != 1234 {
		t.Fatalf("LoadState mismatch: %+v", loaded)
	}

	if !ClearStaleForVersion(&loaded, "0.4.0") {
		t.Fatal("expected stale fields cleared after upgrade to 0.4.0")
	}
	if loaded.CachedVersion != "" || loaded.SkippedVersion != "" || loaded.NotifiedVersion != "" {
		t.Fatalf("expected stale fields empty, got %+v", loaded)
	}

	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	const initDelay = 20 * time.Second
	const day = 24 * time.Hour

	// 从未检查过：启动后等待 initialDelay
	if d := NextCheckDelay(now, time.Time{}, time.Time{}, day, initDelay, false); d != initDelay {
		t.Errorf("never checked delay = %v, want %v", d, initDelay)
	}
	// 10 小时前刚检查过：剩余 14 小时
	if d := NextCheckDelay(now, now.Add(-10*time.Hour), time.Time{}, day, initDelay, false); d != 14*time.Hour {
		t.Errorf("not due delay = %v, want 14h", d)
	}
	// 上次检查超过 24 小时但 15 分钟前刚失败：45 分钟后重试
	if d := NextCheckDelay(now, now.Add(-25*time.Hour), now.Add(-15*time.Minute), day, initDelay, true); d != 45*time.Minute {
		t.Errorf("retry delay = %v, want 45m", d)
	}
	// 系统时钟回拨（lastCheck 在未来）：按 now 重新算 24 小时
	if d := NextCheckDelay(now, now.Add(2*time.Hour), time.Time{}, day, initDelay, true); d != day {
		t.Errorf("clock skew delay = %v, want 24h", d)
	}
}

func TestClearStaleForVersionReadyPrefixAndRedirectGuard(t *testing.T) {
	st := RuntimeState{
		NotifiedVersion: "ready:0.3.3",
		CachedVersion:   "0.3.3",
	}
	if !ClearStaleForVersion(&st, "0.3.3") {
		t.Fatal("expected ClearStaleForVersion to clear ready:0.3.3")
	}
	if st.NotifiedVersion != "" || st.CachedVersion != "" {
		t.Fatalf("stale ready marker was not cleared: %+v", st)
	}

	// 新版本的 ready 标记不应被旧当前版本清掉
	stFuture := RuntimeState{NotifiedVersion: "ready:0.4.0"}
	if ClearStaleForVersion(&stFuture, "0.3.3") {
		t.Fatal("future ready marker should not be cleared")
	}

	// 重定向到远端明文 HTTP 必须被 CheckRedirect 拦截
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://evil.example.com/update.zip", http.StatusFound)
	}))
	defer srv.Close()

	src := &MirrorSource{}
	if _, err := src.doGet(context.Background(), srv.URL+"/manifest.json", ""); err == nil || !strings.Contains(err.Error(), "不安全") {
		t.Fatalf("expected insecure redirect rejection, got: %v", err)
	}
}
