//go:build !windows

package platform

import "context"

// WatchForeground 在非 Windows 平台返回 false，由调用方回退至轻量轮询。
func WatchForeground(ctx context.Context, onChange func()) bool {
	return false
}
