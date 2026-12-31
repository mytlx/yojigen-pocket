//go:build windows

package platform

import (
	"context"
	"testing"
	"time"
)

func TestWatchForegroundLifecycle(t *testing.T) {
	if WatchForeground(context.Background(), nil) {
		t.Fatal("nil 回调应返回 false")
	}
	cancelled, stop := context.WithCancel(context.Background())
	stop()
	if WatchForeground(cancelled, func() {}) {
		t.Fatal("已取消的 ctx 应返回 false")
	}

	ctx, cancel := context.WithCancel(context.Background())
	if !WatchForeground(ctx, func() {}) {
		t.Fatal("Windows 下 WatchForeground 应成功挂载")
	}
	cancel()
	// 等待后台线程处理 WM_QUIT 并卸载钩子。
	deadline := time.Now().Add(500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if frontWatchCh.Load() == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("ctx 取消后 WatchForeground 未在预期时间内清理钩子")
}
