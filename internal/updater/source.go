package updater

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/netproxy"

	"yojigen-pocket/internal/providers"
)

const (
	// DefaultRepo 是主程序发布的 GitHub 仓库。
	DefaultRepo = "mytlx/yojigen-pocket"
	// DefaultGitHubAPI 是默认的 GitHub REST API 基址。
	DefaultGitHubAPI = "https://api.github.com"
	// DefaultGitHubBase 是默认的 GitHub 站点基址。
	DefaultGitHubBase = "https://github.com"
	// MaxManifestSize 限制单个 update-<target>.json 清单的最大读取字节数。
	MaxManifestSize = 1 << 20
)

const (
	defaultHeaderTimeout = 20 * time.Second
	defaultStallTimeout  = 60 * time.Second
	userAgent            = "yojigen-pocket-updater"
)

type bypassMirrorKey struct{}

// WithBypassMirror 返回一个绕过加速镜像、直连源地址的 context（用于镜像失败或验签不通过后的自动兜底重试）。
func WithBypassMirror(ctx context.Context) context.Context {
	return context.WithValue(ctx, bypassMirrorKey{}, true)
}

func mirrorBypassed(ctx context.Context) bool {
	v, _ := ctx.Value(bypassMirrorKey{}).(bool)
	return v
}

// Delta 描述一个从指定旧版本到新版本的 bsdiff 增量更新包。
type Delta struct {
	From      string `json:"from"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}

// Manifest 对应 `mygo build` 生成的 update-<target>.json 更新清单格式。
type Manifest struct {
	Version   string  `json:"version"`
	Notes     string  `json:"notes,omitempty"`
	Date      string  `json:"date,omitempty"`
	URL       string  `json:"url"`
	Size      int64   `json:"size"`
	Signature string  `json:"signature"`
	Deltas    []Delta `json:"deltas,omitempty"`
}

// Meta 保存最近一次成功解析的更新清单摘要，供 UI 展示体积、日志与发布页链接。
type Meta struct {
	Version     string `json:"version"`
	Notes       string `json:"notes,omitempty"`
	Date        string `json:"date,omitempty"`
	Tag         string `json:"tag,omitempty"`
	ReleaseURL  string `json:"releaseUrl,omitempty"`
	ArchiveSize int64  `json:"archiveSize,omitempty"`
	DeltaSize   int64  `json:"deltaSize,omitempty"`
}

// MirrorSource 实现 mygo.UpdateSource，在保留 Ed25519 签名验证的同时支持系统代理与 GitHub 加速镜像回退。
type MirrorSource struct {
	Repo           string
	Target         string
	GitHubAPI      string
	GitHubBase     string
	MirrorURL      func() string
	CurrentVersion func() string
	Client         *http.Client
	StallTimeout   time.Duration

	mu       sync.Mutex
	lastMeta Meta
	client   *http.Client
}

// LastMeta 返回最近一次通过 Manifest 或 FetchManifest 解析得到的版本摘要。
func (s *MirrorSource) LastMeta() Meta {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastMeta
}

// Manifest 实现 mygo.UpdateSource：获取当前平台的 update-<target>.json 并缓存摘要。
func (s *MirrorSource) Manifest(ctx context.Context, prereleases bool) (io.ReadCloser, error) {
	raw, _, _, err := s.fetchManifestRaw(ctx, prereleases)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(raw)), nil
}

// FetchManifest 拉取并解析更新清单及元信息（供只读安装目录或开发态的检查降级模式使用）。
func (s *MirrorSource) FetchManifest(ctx context.Context, prereleases bool) (*Manifest, Meta, error) {
	_, m, meta, err := s.fetchManifestRaw(ctx, prereleases)
	if err != nil {
		return nil, Meta{}, err
	}
	return m, meta, nil
}

// Open 实现 mygo.UpdateSource：打开清单中的下载链接，优先尝试加速镜像并在失败时回退原地址。
func (s *MirrorSource) Open(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	return s.openWithHeaders(ctx, rawURL, "")
}

func (s *MirrorSource) fetchManifestRaw(ctx context.Context, prereleases bool) ([]byte, *Manifest, Meta, error) {
	target := s.target()
	manifestName := "update-" + target + ".json"

	var manifestURL, resolvedTag string
	if !prereleases {
		manifestURL = fmt.Sprintf("%s/%s/releases/latest/download/%s", s.githubBase(), s.repo(), url.PathEscape(manifestName))
	} else {
		tag, err := s.findHighestPrereleaseTag(ctx)
		if err != nil {
			return nil, nil, Meta{}, err
		}
		resolvedTag = tag
		manifestURL = fmt.Sprintf("%s/%s/releases/download/%s/%s", s.githubBase(), s.repo(), url.PathEscape(tag), url.PathEscape(manifestName))
	}

	urls, err := s.candidateURLs(ctx, manifestURL)
	if err != nil {
		return nil, nil, Meta{}, err
	}

	var lastErr error
	for _, u := range urls {
		body, err := s.doGet(ctx, u, "application/json")
		if err != nil {
			lastErr = err
			if ctx.Err() != nil {
				break
			}
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(body, MaxManifestSize+1))
		body.Close()
		if readErr != nil {
			lastErr = readErr
			if ctx.Err() != nil {
				break
			}
			continue
		}
		if len(raw) > MaxManifestSize {
			lastErr = errors.New("更新清单体积超过限制")
			continue
		}
		m, parseErr := parseManifest(raw)
		if parseErr != nil {
			// 镜像偶尔会返回 200 的错误提示页；解析失败时继续尝试回退地址。
			lastErr = parseErr
			continue
		}
		meta := s.buildMeta(m, resolvedTag)
		s.mu.Lock()
		s.lastMeta = meta
		s.mu.Unlock()
		return raw, m, meta, nil
	}
	if ctx.Err() != nil {
		return nil, nil, Meta{}, ctx.Err()
	}
	if lastErr == nil {
		lastErr = errors.New("获取更新清单失败")
	}
	return nil, nil, Meta{}, lastErr
}

func (s *MirrorSource) openWithHeaders(ctx context.Context, rawURL, accept string) (io.ReadCloser, error) {
	urls, err := s.candidateURLs(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for _, u := range urls {
		rc, err := s.doGet(ctx, u, accept)
		if err == nil {
			return rc, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if lastErr == nil {
		lastErr = errors.New("下载更新文件失败")
	}
	return nil, lastErr
}

func (s *MirrorSource) candidateURLs(ctx context.Context, rawURL string) ([]string, error) {
	mirror := ""
	if !mirrorBypassed(ctx) && s.MirrorURL != nil {
		mirror = strings.TrimSpace(s.MirrorURL())
	}
	urls, err := providers.ResolveDownloadURLs(rawURL, mirror)
	if err != nil {
		return nil, err
	}
	filtered := make([]string, 0, len(urls))
	for _, u := range urls {
		if isAllowedURL(u) {
			filtered = append(filtered, u)
		}
	}
	if len(filtered) == 0 {
		return nil, fmt.Errorf("拒绝不安全的更新下载地址：%s", rawURL)
	}
	return filtered, nil
}

func (s *MirrorSource) doGet(ctx context.Context, rawURL, accept string) (io.ReadCloser, error) {
	if !isAllowedURL(rawURL) {
		return nil, fmt.Errorf("更新地址必须使用 HTTPS：%s", rawURL)
	}
	reqCtx, cancel := context.WithCancel(ctx)
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	resp, err := s.httpClient().Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		return nil, fmt.Errorf("请求失败（HTTP %d）", resp.StatusCode)
	}
	return newStalledReadCloser(resp.Body, cancel, s.stallTimeout()), nil
}

func (s *MirrorSource) findHighestPrereleaseTag(ctx context.Context) (string, error) {
	const perPage = 100
	const maxPages = 5

	type ghRelease struct {
		TagName    string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}

	var bestTag, bestVer string
	for page := 1; page <= maxPages; page++ {
		apiURL := fmt.Sprintf("%s/repos/%s/releases?per_page=%d&page=%d", s.githubAPI(), s.repo(), perPage, page)
		body, err := s.openWithHeaders(ctx, apiURL, "application/vnd.github+json")
		if err != nil {
			return "", err
		}
		var releases []ghRelease
		decErr := json.NewDecoder(io.LimitReader(body, 16<<20)).Decode(&releases)
		body.Close()
		if decErr != nil {
			return "", fmt.Errorf("解析 GitHub 发布列表失败：%w", decErr)
		}

		seenStable := false
		for _, r := range releases {
			if r.Draft {
				continue
			}
			ver, ok := parseReleaseTagVersion(r.TagName)
			if !ok {
				continue
			}
			if !r.Prerelease {
				seenStable = true
			}
			if bestTag == "" || providers.CompareSemver(ver, bestVer) > 0 {
				bestTag, bestVer = r.TagName, ver
			}
		}
		if seenStable || len(releases) < perPage {
			break
		}
	}
	if bestTag == "" {
		return "", errors.New("未找到已发布的主程序版本")
	}
	return bestTag, nil
}

func (s *MirrorSource) buildMeta(m *Manifest, tag string) Meta {
	ver := strings.TrimPrefix(strings.TrimSpace(m.Version), "v")
	if tag == "" && ver != "" {
		tag = "v" + ver
	}
	releaseURL := ""
	if tag != "" {
		releaseURL = fmt.Sprintf("%s/%s/releases/tag/%s", s.githubBase(), s.repo(), url.PathEscape(tag))
	}
	var deltaSize int64
	if s.CurrentVersion != nil {
		cur := strings.TrimPrefix(strings.TrimSpace(s.CurrentVersion()), "v")
		if cur != "" {
			for _, d := range m.Deltas {
				if strings.TrimPrefix(strings.TrimSpace(d.From), "v") == cur {
					deltaSize = d.Size
					break
				}
			}
		}
	}
	return Meta{
		Version:     ver,
		Notes:       m.Notes,
		Date:        m.Date,
		Tag:         tag,
		ReleaseURL:  releaseURL,
		ArchiveSize: m.Size,
		DeltaSize:   deltaSize,
	}
}

func (s *MirrorSource) repo() string {
	if r := strings.TrimSpace(s.Repo); r != "" {
		return r
	}
	return DefaultRepo
}

func (s *MirrorSource) target() string {
	if t := strings.TrimSpace(s.Target); t != "" {
		return t
	}
	return runtime.GOOS + "-" + runtime.GOARCH
}

func (s *MirrorSource) githubAPI() string {
	if u := strings.TrimRight(strings.TrimSpace(s.GitHubAPI), "/"); u != "" {
		return u
	}
	return DefaultGitHubAPI
}

func (s *MirrorSource) githubBase() string {
	if u := strings.TrimRight(strings.TrimSpace(s.GitHubBase), "/"); u != "" {
		return u
	}
	return DefaultGitHubBase
}

func (s *MirrorSource) stallTimeout() time.Duration {
	if s.StallTimeout > 0 {
		return s.StallTimeout
	}
	return defaultStallTimeout
}

func (s *MirrorSource) httpClient() *http.Client {
	if s.Client != nil {
		return s.Client
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client == nil {
		t := netproxy.Transport().Clone()
		t.ResponseHeaderTimeout = defaultHeaderTimeout
		s.client = &http.Client{
			Transport: t,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return errors.New("更新重定向次数过多")
				}
				if !isAllowedURL(req.URL.String()) {
					return fmt.Errorf("拒绝不安全的更新重定向地址：%s", req.URL.String())
				}
				return nil
			},
		}
	}
	return s.client
}

func parseManifest(raw []byte) (*Manifest, error) {
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, fmt.Errorf("更新清单格式无效：%w", err)
	}
	if strings.TrimSpace(m.Version) == "" || strings.TrimSpace(m.URL) == "" || strings.TrimSpace(m.Signature) == "" {
		return nil, errors.New("更新清单缺少必要字段")
	}
	return &m, nil
}

func parseReleaseTagVersion(tag string) (string, bool) {
	ver, ok := strings.CutPrefix(strings.TrimSpace(tag), "v")
	if !ok || ver == "" || ver[0] < '0' || ver[0] > '9' {
		return "", false
	}
	if !strings.Contains(ver, ".") {
		return "", false
	}
	return ver, true
}

func isAllowedURL(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	if u.Scheme == "https" && u.Hostname() != "" {
		return true
	}
	if u.Scheme == "http" {
		host := strings.ToLower(u.Hostname())
		return host == "127.0.0.1" || host == "localhost" || host == "::1"
	}
	return false
}

// stalledReadCloser 在响应体长时间无新数据时取消底层请求，防止慢断开或半开连接无限挂起。
type stalledReadCloser struct {
	body    io.ReadCloser
	cancel  context.CancelFunc
	timeout time.Duration
	last    atomic.Int64
	stalled atomic.Bool
	closed  atomic.Bool
	mu      sync.Mutex
	timer   *time.Timer
}

func newStalledReadCloser(body io.ReadCloser, cancel context.CancelFunc, timeout time.Duration) *stalledReadCloser {
	b := &stalledReadCloser{
		body:    body,
		cancel:  cancel,
		timeout: timeout,
	}
	b.last.Store(time.Now().UnixNano())
	b.mu.Lock()
	b.timer = time.AfterFunc(timeout/4, b.watch)
	b.mu.Unlock()
	return b
}

func (b *stalledReadCloser) watch() {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed.Load() {
		return
	}
	elapsed := time.Since(time.Unix(0, b.last.Load()))
	if elapsed >= b.timeout {
		b.stalled.Store(true)
		b.cancel()
		return
	}
	b.timer.Reset(max(b.timeout-elapsed, b.timeout/4))
}

func (b *stalledReadCloser) Read(p []byte) (int, error) {
	n, err := b.body.Read(p)
	if n > 0 {
		b.last.Store(time.Now().UnixNano())
	}
	if err != nil && b.stalled.Load() {
		return n, fmt.Errorf("下载超时：超过 %s 未收到数据", b.timeout)
	}
	return n, err
}

func (b *stalledReadCloser) Close() error {
	if b.closed.CompareAndSwap(false, true) {
		b.mu.Lock()
		if b.timer != nil {
			b.timer.Stop()
		}
		b.mu.Unlock()
		b.cancel()
	}
	return b.body.Close()
}

// CompareVersions 按 SemVer 规则比较版本号（自动去掉前缀 v）。
func CompareVersions(a, b string) int {
	return providers.CompareSemver(
		strings.TrimPrefix(strings.TrimSpace(a), "v"),
		strings.TrimPrefix(strings.TrimSpace(b), "v"),
	)
}

// FormatReleaseTag 返回规范的 GitHub Release 标签名。
func FormatReleaseTag(version string) string {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if v == "" {
		return ""
	}
	return "v" + v
}

// IsNewerVersion 报告 latest 是否严格高于 current。
func IsNewerVersion(latest, current string) bool {
	l := strings.TrimPrefix(strings.TrimSpace(latest), "v")
	c := strings.TrimPrefix(strings.TrimSpace(current), "v")
	if l == "" {
		return false
	}
	if c == "" {
		return true
	}
	return providers.CompareSemver(l, c) > 0
}
