package platform

import (
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"unsafe"
)

const wsExToolWindow = 0x00000080

// FrontAppQuick 返回前台程序。Windows 上 FrontApp 本来就只是几个系统调用。
func FrontAppQuick() App { return FrontApp() }

// processPath 返回进程的程序位置。
func processPath(pid uint32) string {
	h, _, _ := procOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if h == 0 {
		return ""
	}
	defer procCloseHandle.Call(h)
	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	if ok, _, _ := procQueryFullProcessImageNameW.Call(h, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); ok == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:size])
}

// RunningApps 返回有看得见的窗口的程序（任务栏上那些），按名字排好。
func RunningApps() []App {
	var handles []uintptr
	procEnumWindows.Call(enumWindowsCallback, uintptr(unsafe.Pointer(&handles)))
	seen := map[string]bool{}
	var out []App
	title := make([]uint16, 256)
	for _, hwnd := range handles {
		if v, _, _ := procIsWindowVisible.Call(hwnd); v == 0 {
			continue
		}
		exIndex := int32(gwlExStyle)
		if ex, _, _ := procGetWindowLongW.Call(hwnd, uintptr(exIndex)); ex&wsExToolWindow != 0 {
			continue
		}
		var cloaked uint32
		procDwmGetWindowAttribute.Call(hwnd, dwmCloaked, uintptr(unsafe.Pointer(&cloaked)), 4)
		if cloaked != 0 {
			continue
		}
		if n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&title[0])), uintptr(len(title))); n == 0 {
			continue // 没有标题的多半是看不见的辅助窗口
		}
		var pid uint32
		procGetWindowThreadProcessID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == 0 {
			continue
		}
		path := processPath(pid)
		key := strings.ToLower(path)
		if path == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, App{Name: filepath.Base(path), Path: path})
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}
