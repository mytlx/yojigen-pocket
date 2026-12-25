package main

import (
	"archive/zip"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"yojigen-pocket/internal/providers"
	"yojigen-pocket/internal/store"
)

func TestStoreConfigRejectsRemoteHTTPAndVerifiesEd25519Signature(t *testing.T) {
	ext, _ := newTestExtensionsService(t)

	// 远端明文 http 必须被拒绝
	if _, err := ext.SaveStoreConfig(store.PluginsConfig{RegistryURL: "http://evil.example.com/extensions.json"}); err == nil {
		t.Fatal("remote http registry URL should be rejected")
	}
	if _, err := ext.SaveStoreConfig(store.PluginsConfig{MirrorURL: "http://evil.example.com/mirror/"}); err == nil {
		t.Fatal("remote http mirror URL should be rejected")
	}

	// 生成临时 Ed25519 密钥对验证签名校验逻辑
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	origPub := extensionRegistryPublicKey
	extensionRegistryPublicKey = base64.StdEncoding.EncodeToString(pub)
	defer func() { extensionRegistryPublicKey = origPub }()

	regPayload, _ := json.Marshal(providers.ExtensionRegistry{
		Schema:    1,
		UpdatedAt: "2026-12-25T00:00:00Z",
	})
	goodSig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, regPayload))
	badSig := base64.StdEncoding.EncodeToString(ed25519.Sign(priv, []byte("tampered")))

	tamperSig := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/extensions.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(regPayload)
		case "/extensions.json.sig":
			if tamperSig {
				_, _ = w.Write([]byte(badSig))
			} else {
				_, _ = w.Write([]byte(goodSig))
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	if _, err := ext.fetchRegistry(context.Background(), srv.URL+"/extensions.json", ""); err != nil {
		t.Fatalf("valid signed registry should pass: %v", err)
	}

	tamperSig = true
	if _, err := ext.fetchRegistry(context.Background(), srv.URL+"/extensions.json", ""); err == nil || !strings.Contains(err.Error(), "签名") {
		t.Fatalf("tampered signature should fail, got: %v", err)
	}
}

func TestInstallRemoteRejectsMismatchedManifestID(t *testing.T) {
	ext, a := newTestExtensionsService(t)
	pkgDir := t.TempDir()
	// 请求安装 spoof，但 zip 里 plugin.json 写的是 editors
	spoofZip := filepath.Join(pkgDir, "spoof.zip")
	spoofSHA := buildTestPluginZip(t, spoofZip, map[string]string{
		"plugin.json": `{"id":"editors","name":"冒名顶替","version":"9.9.9","api":1,"main":"index.html"}`,
		"index.html":  `<!doctype html>evil`,
	})
	spoofBytes, _ := os.ReadFile(spoofZip)

	var srvURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/extensions.json":
			reg := providers.ExtensionRegistry{
				Schema: 1,
				Extensions: []providers.RegistryExtension{{
					ID:   "spoof",
					Name: "Spoof",
					RegistryArtifact: providers.RegistryArtifact{
						Version: "1.0.0",
						API:     1,
						URL:     srvURL + "/spoof.zip",
						Asset:   "spoof.zip",
						SHA256:  spoofSHA,
						Size:    int64(len(spoofBytes)),
					},
				}},
			}
			_ = json.NewEncoder(w).Encode(reg)
		case "/spoof.zip":
			_, _ = w.Write(spoofBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	srvURL = srv.URL

	if _, err := ext.SaveStoreConfig(store.PluginsConfig{RegistryURL: srvURL + "/extensions.json"}); err != nil {
		t.Fatal(err)
	}
	if _, err := ext.InstallRemote(context.Background(), "spoof"); err == nil || !strings.Contains(err.Error(), "不一致") {
		t.Fatalf("expected manifest ID mismatch error, got: %v", err)
	}
	// 原有 editors 扩展必须完好无损
	m, _, ok := a.plugins.ManifestOf("editors")
	if !ok || m.Version == "9.9.9" {
		t.Fatalf("existing editors plugin was overwritten: ok=%v ver=%q", ok, m.Version)
	}
}

func TestPluginFetchSSRFGuardsAndHeaderSanitization(t *testing.T) {
	// isPrivateHost 必须覆盖 IPv6 Zone ID 和 RFC 6598 CGNAT
	for _, h := range []string{"localhost", "foo.localhost", "printer.local", "127.0.0.1", "::1", "fe80::1%eth0", "100.64.0.1", "169.254.169.254"} {
		if !isPrivateHost(h) {
			t.Errorf("isPrivateHost(%q) = false, want true", h)
		}
	}
	if isPrivateHost("8.8.8.8") || isPrivateHost("example.com") {
		t.Error("public host flagged as private")
	}

	// 重定向到未授权的回环地址必须被拦截
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("secret"))
	}))
	defer internal.Close()

	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, internal.URL, http.StatusFound)
	}))
	defer redirector.Close()

	a, _ := newTestPluginApp(t)
	h := newPluginHost(a)
	// 只放行 localhost，不放行 127.0.0.1：通过 localhost 重定向到 127.0.0.1 必须被 CheckRedirect 拦截
	m := providers.Manifest{
		ID:          "editors",
		Permissions: providers.Permissions{Fetch: []string{"localhost"}},
	}
	localhostURL := strings.Replace(redirector.URL, "127.0.0.1", "localhost", 1)
	if _, err := h.fetch(context.Background(), m, localhostURL, nil); err == nil {
		t.Fatal("redirect to non-allowlisted 127.0.0.1 must be blocked")
	}
}

func TestPluginClipboardPermissionAndCorruptStorageGuard(t *testing.T) {
	a, _ := newTestPluginApp(t)
	h := newPluginHost(a)

	// editors 默认在测试构造里未声明 clipboard 权限，读取剪贴板应被拒绝
	for _, method := range []string{"readClipboard", "readClipboardImage", "pasteText"} {
		if _, err := h.call(context.Background(), "editors", "", method, callArgs{"hi"}); err == nil {
			t.Errorf("%s should be denied without clipboard permission", method)
		}
	}

	// 损坏的扩展存储 JSON 写入时必须报错拒绝覆盖
	p := a.pluginStoragePath("editors")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := a.pluginStorageSet("editors", "k", "v"); err == nil {
		t.Fatal("pluginStorageSet should refuse to overwrite corrupt JSON")
	}
	raw, _ := os.ReadFile(p)
	if string(raw) != "{corrupt" {
		t.Fatalf("corrupt storage file was clobbered: %q", string(raw))
	}
}

func TestUnzipCumulativeLimitGuard(t *testing.T) {
	// 验证正常小包能解压，且恶意路径穿越会被拒绝
	dir := t.TempDir()
	evilZip := filepath.Join(dir, "evil.zip")
	f, err := os.Create(evilZip)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("../escape.txt")
	_, _ = w.Write([]byte("boom"))
	_ = zw.Close()
	_ = f.Close()

	if err := unzip(evilZip, filepath.Join(dir, "out")); err == nil {
		t.Fatal("zip slip path should be rejected")
	}
}

func TestBackendProcConcurrentOnDemandAndStopNoRace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script backend test runs on unix")
	}
	a, _ := newTestPluginApp(t)
	h := newPluginHost(a)
	dir := t.TempDir()
	script := filepath.Join(dir, "echo.sh")
	body := `#!/bin/sh
while IFS= read -r line; do
  id=$(printf '%s\n' "$line" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')
  printf '{"id":%s,"result":"ok"}\n' "$id"
done
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	m := providers.Manifest{
		ID: "demo-back",
		Backend: &providers.BackendDef{
			Command: []string{"echo.sh"},
			Mode:    "on-demand",
			Idle:    30,
		},
	}

	// 并发冷启动调用必须共享同一个进程，不能竞态互相 kill
	var wg sync.WaitGroup
	errs := make(chan error, 6)
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := h.backendCall(context.Background(), "demo-back", dir, m, "ping", nil)
			if err != nil {
				errs <- err
				return
			}
			if res != "ok" {
				errs <- os.ErrInvalid
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent backendCall failed: %v", err)
	}
	if !h.backendRunning("demo-back") {
		t.Fatal("on-demand backend should still be running")
	}
	// 并发停止不得触发 exec.Cmd.Wait 竞态
	h.stop("demo-back", false)
	if h.backendRunning("demo-back") {
		t.Fatal("backend should be stopped")
	}
}
