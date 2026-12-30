//go:build windows

package platform

import (
	"testing"
	"time"
)

func TestWaitModifiersReleased(t *testing.T) {
	if !waitModifiersReleased(50*time.Millisecond, func() bool { return false }) {
		t.Fatal("修饰键已松开时应立即返回 true")
	}

	calls := 0
	if !waitModifiersReleased(200*time.Millisecond, func() bool {
		calls++
		return calls < 3
	}) {
		t.Fatal("修饰键在超时前松开应返回 true")
	}

	if waitModifiersReleased(30*time.Millisecond, func() bool { return true }) {
		t.Fatal("超时后修饰键仍未松开应返回 false，绝不能注入 Ctrl+C")
	}
}
