//go:build darwin

package platform

import "testing"

// 只确认锁屏接口找得到，不调用（调用会真的锁屏）。
func TestLockScreenAvailable(t *testing.T) {
	if fn, err := lockScreenFunc(); err != nil || fn == 0 {
		t.Fatalf("找不到 SACLockScreenImmediate：%v", err)
	}
}
