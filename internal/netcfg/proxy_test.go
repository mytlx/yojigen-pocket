package netcfg

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
)

func TestBuildProxyFuncAndBypass(t *testing.T) {
	// off 模式恒直连
	fn, err := BuildProxyFunc(Config{Mode: "off"})
	if err != nil {
		t.Fatalf("off mode err: %v", err)
	}
	req, _ := http.NewRequest(http.MethodGet, "https://example.com", nil)
	if u, err := fn(req); err != nil || u != nil {
		t.Fatalf("off mode expected nil proxy, got (%v, %v)", u, err)
	}

	// manual HTTP + 账密
	fn, err = BuildProxyFunc(Config{
		Mode: "manual", Scheme: "http", Host: "127.0.0.1", Port: 7890, Username: "u", Password: "p",
	})
	if err != nil {
		t.Fatalf("manual http err: %v", err)
	}
	u, err := fn(req)
	if err != nil || u == nil {
		t.Fatalf("manual http expected proxy url, got (%v, %v)", u, err)
	}
	if u.Scheme != "http" || u.Host != "127.0.0.1:7890" {
		t.Fatalf("unexpected proxy url: %s", u.String())
	}
	if u.User.Username() != "u" {
		t.Fatalf("expected username u, got %q", u.User.Username())
	}
	if pw, ok := u.User.Password(); !ok || pw != "p" {
		t.Fatalf("expected password p, got (%q, %v)", pw, ok)
	}

	// 自动绕过本机/回环地址
	for _, target := range []string{"http://localhost:8080/a", "http://127.0.0.1:3000", "http://[::1]:9000", "http://printer.local"} {
		r, _ := http.NewRequest(http.MethodGet, target, nil)
		if pu, err := fn(r); err != nil || pu != nil {
			t.Errorf("expected bypass for %s, got (%v, %v)", target, pu, err)
		}
	}

	// manual SOCKS5 + URL 粘贴自动拆解
	fn, err = BuildProxyFunc(Config{Mode: "manual", Host: "socks5h://proxy.example.com:1080"})
	if err != nil {
		t.Fatalf("manual socks5 paste err: %v", err)
	}
	if pu, err := fn(req); err != nil || pu == nil || pu.Scheme != "socks5" || pu.Host != "proxy.example.com:1080" {
		t.Fatalf("unexpected socks5 url: (%v, %v)", pu, err)
	}

	// 非法参数报错
	if _, err := BuildProxyFunc(Config{Mode: "manual", Host: "", Port: 7890}); err == nil {
		t.Error("expected error for empty host")
	}
	if _, err := BuildProxyFunc(Config{Mode: "manual", Host: "127.0.0.1", Port: 70000}); err == nil {
		t.Error("expected error for invalid port")
	}
}

func TestApplyAndTestWithMockProxy(t *testing.T) {
	origURL := TestURL
	t.Cleanup(func() {
		TestURL = origURL
		_ = Apply(Config{Mode: "system"})
	})

	var hit atomic.Int32
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer proxySrv.Close()

	pu, _ := url.Parse(proxySrv.URL)
	var port int
	for _, ch := range pu.Port() {
		port = port*10 + int(ch-'0')
	}

	// 使用非回环主机名，避免触发 localhost/127.0.0.1 自动绕过
	TestURL = "http://probe.example.invalid/generate_204"
	cfg := Config{Mode: "manual", Scheme: "http", Host: pu.Hostname(), Port: port}

	ms, err := Test(context.Background(), cfg)
	if err != nil {
		t.Fatalf("Test via mock proxy failed: %v", err)
	}
	if ms < 1 || hit.Load() != 1 {
		t.Fatalf("expected ms>=1 and hit=1, got ms=%d hit=%d", ms, hit.Load())
	}

	// 验证 Apply 热切换
	if err := Apply(cfg); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	req, _ := http.NewRequest(http.MethodGet, TestURL, nil)
	got, err := Proxy(req)
	if err != nil || got == nil || !strings.HasPrefix(got.String(), "http://") {
		t.Fatalf("Proxy after Apply = (%v, %v)", got, err)
	}

	if err := Apply(Config{Mode: "off"}); err != nil {
		t.Fatalf("Apply off failed: %v", err)
	}
	if got, err := Proxy(req); err != nil || got != nil {
		t.Fatalf("Proxy after off = (%v, %v)", got, err)
	}
}
