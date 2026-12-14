package dict

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// stallTimeout 内一个字节都没收到，就当这次连接断了。整个下载不限时：慢网络下几十 MB 要好几分钟。
var stallTimeout = 30 * time.Second

// download 把一个文件下载到 path。断了接着下，几个地址轮着试；内容固定的文件最后核对摘要。
func (m *Manager) download(ctx context.Context, s Source, path string, progress func(int64)) error {
	if s.sha256 != "" && fileSHA256(path) == s.sha256 {
		progress(s.Size)
		return nil
	}
	part := path + ".part"
	if s.sha256 == "" {
		_ = os.Remove(part) // 每天更新的文件，上次剩下的半个接不上
	}
	urls := []string{s.URL}
	if m.Resolve != nil {
		if r := m.Resolve(s.URL); len(r) > 0 {
			urls = r
		}
	}
	var last error
	for round := 0; round < 4 && len(urls) > 0; round++ {
		if round > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(round) * time.Second):
			}
		}
		for _, u := range append([]string(nil), urls...) {
			last = m.fetch(ctx, u, part, progress)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if errors.Is(last, errUnreachable) {
				last = unreachable(s.URL)
			}
			if last != nil {
				continue
			}
			if s.sha256 != "" && fileSHA256(part) != s.sha256 {
				_ = os.Remove(part)
				last = errors.New("内容和预期的不一样，可能是下载地址被劫持或镜像有问题")
				// 这个地址给的不是要的文件，别再用它，免得盖掉别处下到一半的。
				urls = slices.DeleteFunc(urls, func(x string) bool { return x == u })
				continue
			}
			_ = os.Remove(path)
			return os.Rename(part, path)
		}
	}
	return fmt.Errorf("下载 %s 失败：%w", filepath.Base(path), last)
}

var errUnreachable = errors.New("连接不上")

// unreachable 说明连不上时可以怎么办。下载镜像只管 GitHub 上的文件，别的网站换镜像没有用。
func unreachable(source string) error {
	u, err := url.Parse(source)
	if err != nil {
		return errUnreachable
	}
	switch u.Hostname() {
	case "github.com", "raw.githubusercontent.com":
		return errors.New("连接不上，检查网络或在「设置 → 扩展」里换一个下载镜像")
	}
	return fmt.Errorf("连接不上 %s，检查网络或代理；也可以用浏览器下载好，再点「从文件导入」", u.Hostname())
}

func (m *Manager) fetch(ctx context.Context, target, part string, progress func(int64)) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stall := time.AfterFunc(stallTimeout, cancel)
	defer stall.Stop()

	var have int64
	if st, err := os.Stat(part); err == nil {
		have = st.Size()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept-Encoding", "identity") // 要原样的字节，断点才对得上
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	client := m.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return errUnreachable
	}
	defer resp.Body.Close()
	flags := os.O_CREATE | os.O_WRONLY | os.O_TRUNC
	switch resp.StatusCode {
	case http.StatusOK:
		have = 0
	case http.StatusPartialContent:
		flags = os.O_WRONLY | os.O_APPEND
	case http.StatusRequestedRangeNotSatisfiable: // 已经下全了，或者对不上：从头来
		_ = os.Remove(part)
		return errors.New("断点续传失败")
	default:
		return fmt.Errorf("服务器返回 %d", resp.StatusCode)
	}
	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	buf := make([]byte, 128<<10)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			stall.Reset(stallTimeout)
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			have += int64(n)
			progress(have)
		}
		if err == io.EOF {
			return f.Close()
		}
		if err != nil {
			return errors.New("连接中断")
		}
	}
}

func fileSHA256(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}
