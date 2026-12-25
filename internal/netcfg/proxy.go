package netcfg

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/netproxy"
)

// Config 描述网络代理设置。
type Config struct {
	Mode     string `json:"mode"`               // system | manual | off
	Scheme   string `json:"scheme,omitempty"`   // http | socks5
	Host     string `json:"host,omitempty"`
	Port     int    `json:"port,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

type proxyFunc func(*http.Request) (*url.URL, error)

var (
	baseTransport = netproxy.Transport()
	systemProxy   = baseTransport.Proxy

	currentProxy atomic.Pointer[proxyFunc]

	regMu      sync.Mutex
	transports []*http.Transport
)

func init() {
	var fn proxyFunc = systemProxy
	if fn == nil {
		fn = http.ProxyFromEnvironment
	}
	systemProxy = fn
	currentProxy.Store(&fn)
}

func directProxy(*http.Request) (*url.URL, error) { return nil, nil }

func isBypassHost(host string) bool {
	h := strings.ToLower(strings.Trim(host, "[]"))
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".localhost") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsUnspecified()
	}
	return false
}

// ParseHostInput 允许用户在主机输入框里直接粘贴如 http://127.0.0.1:7890 的完整代理地址并自动拆解。
func ParseHostInput(raw string) (scheme, host string, port int, ok bool) {
	t := strings.TrimSpace(raw)
	if !strings.Contains(t, "://") {
		return "", "", 0, false
	}
	u, err := url.Parse(t)
	if err != nil || u.Hostname() == "" {
		return "", "", 0, false
	}
	sc := strings.ToLower(u.Scheme)
	if sc == "socks5h" {
		sc = "socks5"
	}
	if sc != "http" && sc != "socks5" {
		return "", "", 0, false
	}
	p := 0
	if ps := u.Port(); ps != "" {
		if n, err := strconv.Atoi(ps); err == nil && n >= 1 && n <= 65535 {
			p = n
		}
	}
	return sc, u.Hostname(), p, true
}

// BuildProxyFunc 根据代理配置生成供 http.Transport 使用的代理函数。
func BuildProxyFunc(cfg Config) (func(*http.Request) (*url.URL, error), error) {
	switch strings.ToLower(strings.TrimSpace(cfg.Mode)) {
	case "off":
		return directProxy, nil
	case "", "system":
		return systemProxy, nil
	case "manual":
		scheme := strings.ToLower(strings.TrimSpace(cfg.Scheme))
		host := strings.TrimSpace(cfg.Host)
		port := cfg.Port
		if sc, h, p, ok := ParseHostInput(host); ok {
			scheme, host = sc, h
			if port == 0 && p > 0 {
				port = p
			}
		}
		if scheme == "" {
			scheme = "http"
		}
		if scheme != "http" && scheme != "socks5" {
			return nil, fmt.Errorf("不支持的代理协议：%s（仅支持 HTTP 或 SOCKS5）", scheme)
		}
		if host == "" {
			return nil, errors.New("请填写代理服务器地址")
		}
		if port < 1 || port > 65535 {
			return nil, errors.New("代理端口需要在 1–65535 之间")
		}
		u := &url.URL{
			Scheme: scheme,
			Host:   net.JoinHostPort(host, strconv.Itoa(port)),
		}
		if cfg.Username != "" {
			if cfg.Password != "" {
				u.User = url.UserPassword(cfg.Username, cfg.Password)
			} else {
				u.User = url.User(cfg.Username)
			}
		}
		return func(req *http.Request) (*url.URL, error) {
			if req != nil && req.URL != nil && isBypassHost(req.URL.Hostname()) {
				return nil, nil
			}
			return u, nil
		}, nil
	default:
		return systemProxy, nil
	}
}

// Proxy 是动态读取当前全局代理设置的函数，可直接赋给 http.Transport.Proxy。
func Proxy(req *http.Request) (*url.URL, error) {
	if fn := currentProxy.Load(); fn != nil && *fn != nil {
		return (*fn)(req)
	}
	return systemProxy(req)
}

// Transport 返回一个绑定了动态代理函数的独立 *http.Transport，并在 Apply 时自动断开旧空闲连接以热生效。
func Transport() *http.Transport {
	tr := baseTransport.Clone()
	tr.Proxy = Proxy
	regMu.Lock()
	transports = append(transports, tr)
	regMu.Unlock()
	return tr
}

// Apply 立即应用新的代理配置。如果手动模式配置不完整，回退到直连避免崩溃，同时返回错误供上层记录。
func Apply(cfg Config) error {
	fn, err := BuildProxyFunc(cfg)
	var applied proxyFunc
	if err != nil {
		applied = directProxy
	} else {
		applied = fn
	}
	currentProxy.Store(&applied)

	regMu.Lock()
	list := append([]*http.Transport(nil), transports...)
	regMu.Unlock()
	for _, tr := range list {
		tr.CloseIdleConnections()
	}
	return err
}

// TestURL 是代理连通性测试的目标地址。
var TestURL = "https://cp.cloudflare.com/generate_204"

// Test 使用指定代理配置发起一次轻量请求，返回往返延迟（毫秒）。
func Test(ctx context.Context, cfg Config) (int64, error) {
	fn, err := BuildProxyFunc(cfg)
	if err != nil {
		return 0, err
	}
	tr := baseTransport.Clone()
	tr.Proxy = fn
	defer tr.CloseIdleConnections()

	client := &http.Client{
		Transport: tr,
		Timeout:   8 * time.Second,
	}
	reqCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, TestURL, nil)
	if err != nil {
		return 0, err
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, formatTestError(err)
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
	if resp.StatusCode >= 400 {
		return 0, fmt.Errorf("测试地址返回异常状态（HTTP %d）", resp.StatusCode)
	}
	return max(1, time.Since(start).Milliseconds()), nil
}

func formatTestError(err error) error {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "proxyconnect") && strings.Contains(msg, "refused"):
		return errors.New("连接代理服务器被拒绝，请确认代理软件已启动且地址端口正确")
	case strings.Contains(msg, "deadline exceeded") || strings.Contains(msg, "Timeout"):
		return errors.New("连接超时，请检查代理节点或网络状况")
	case strings.Contains(msg, "407") || strings.Contains(msg, "Proxy Authentication"):
		return errors.New("代理认证失败，请检查用户名和密码")
	default:
		return fmt.Errorf("连接失败：%v", err)
	}
}
