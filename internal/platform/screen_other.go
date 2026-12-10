//go:build !darwin && !windows

package platform

import "image"

// GrabDisplay 其他系统不支持。
func GrabDisplay(int64) (*Frame, error) { return nil, ErrUnsupported }

// DisplayWindows 其他系统不支持。
func DisplayWindows(int64, int) []image.Rectangle { return nil }

// CoverDisplay 其他系统不支持。
func CoverDisplay(uintptr, int64) {}
