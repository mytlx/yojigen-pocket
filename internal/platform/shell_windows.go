//go:build windows

package platform

import (
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 这里的几件事都走系统外壳（Shell）的接口，而不是直接启动 explorer.exe：
// 装了 Directory Opus 这类接管资源管理器的软件时，系统外壳的调用会交给它，
// 直接运行 explorer.exe 则总是打开原来的资源管理器。

var (
	procSHParseDisplayName         = shell32.NewProc("SHParseDisplayName")
	procSHOpenFolderAndSelectItems = shell32.NewProc("SHOpenFolderAndSelectItems")
	procSHObjectProperties         = shell32.NewProc("SHObjectProperties")
	procSHGetKnownFolderItem       = shell32.NewProc("SHGetKnownFolderItem")
	procCoTaskMemFree              = ole32.NewProc("CoTaskMemFree")
)

// withSTA 在一个固定的系统线程上、初始化好单线程套间之后运行 fn。外壳接口要求调用方先初始化 COM。
func withSTA(fn func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if hr, _, _ := procCoInitializeEx.Call(0, coinitApartmentThreaded|coinitDisableOle1Dde); int32(hr) >= 0 {
		defer procCoUninitialize.Call()
	}
	return fn()
}

// RevealInFolder 打开文件所在的文件夹并选中它（文件夹也一样：打开它的上一级并选中它）。
// 用的是 SHOpenFolderAndSelectItems：开始菜单的“打开文件所在的位置”也是它，
// Directory Opus 等接管了资源管理器的软件会接手；已经开着这个文件夹的窗口会被复用。
func RevealInFolder(path string) error {
	name, err := windows.UTF16PtrFromString(filepath.Clean(path))
	if err != nil {
		return err
	}
	return withSTA(func() error {
		var pidl uintptr
		if hr, _, _ := procSHParseDisplayName.Call(uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&pidl)), 0, 0); int32(hr) < 0 || pidl == 0 {
			return fmt.Errorf("找不到 %s（0x%x）", path, uint32(hr))
		}
		defer procCoTaskMemFree.Call(pidl)
		// 不给要选中的子项时，pidl 本身就是要选中的那一项。
		if hr, _, _ := procSHOpenFolderAndSelectItems.Call(pidl, 0, 0, 0); int32(hr) < 0 {
			return fmt.Errorf("打不开 %s 所在的文件夹（0x%x）", path, uint32(hr))
		}
		return nil
	})
}

// ShowProperties 打开文件或文件夹的“属性”窗口，和在资源管理器里右键选“属性”一样。
// 窗口由系统在自己的线程里显示，这里不等它关闭。
func ShowProperties(path string) error {
	name, err := windows.UTF16PtrFromString(filepath.Clean(path))
	if err != nil {
		return err
	}
	const shopFilePath = 0x2
	return withSTA(func() error {
		if ok, _, e := procSHObjectProperties.Call(0, shopFilePath, uintptr(unsafe.Pointer(name)), 0); ok == 0 {
			return fmt.Errorf("打不开 %s 的属性：%v", path, e)
		}
		return nil
	})
}

// AppFile 是开始菜单里一个应用对应的文件。
type AppFile struct {
	// Program 是它运行的程序（快捷方式指向的 .exe 等）；商店应用没有。
	Program string
	// Shortcut 是开始菜单里的快捷方式（.lnk）；直接登记的程序没有。
	Shortcut string
}

var (
	folderIDAppsFolder        = windows.GUID{Data1: 0x1e87508d, Data2: 0x89c2, Data3: 0x42f0, Data4: [8]byte{0x8a, 0x7e, 0x64, 0x5a, 0x0f, 0x50, 0xca, 0x58}}
	bhidEnumItems             = windows.GUID{Data1: 0x94f60519, Data2: 0x2850, Data3: 0x4924, Data4: [8]byte{0xaa, 0x5a, 0xd1, 0x5e, 0x84, 0x86, 0x80, 0x39}}
	iidIShellItem             = windows.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee, Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
	iidIShellItem2            = windows.GUID{Data1: 0x7e9fb0d3, Data2: 0x919f, Data3: 0x4307, Data4: [8]byte{0xab, 0x2e, 0x9b, 0x18, 0x60, 0x31, 0x0c, 0x93}}
	iidIEnumShellItems        = windows.GUID{Data1: 0x70629033, Data2: 0xe363, Data3: 0x4a28, Data4: [8]byte{0xa5, 0x67, 0x0d, 0xb7, 0x80, 0x06, 0xe6, 0xd7}}
	pkeyLinkTargetParsingPath = struct {
		fmtid windows.GUID
		pid   uint32
	}{windows.GUID{Data1: 0xb9b4b3fc, Data2: 0x2b51, Data3: 0x4a42, Data4: [8]byte{0xb5, 0xd8, 0x32, 0x41, 0x46, 0xaf, 0xcf, 0x25}}, 2}
)

const (
	// 虚表下标：IUnknown 占 0–2。
	shellItemBindToHandler   = 3  // IShellItem::BindToHandler
	shellItemGetDisplayName  = 5  // IShellItem::GetDisplayName
	shellItem2GetString      = 17 // IShellItem2::GetString
	enumShellItemsNext       = 3  // IEnumShellItems::Next
	iunknownQueryInterface   = 0
	sigdnParentRelativeParse = 0x80018001
	sigdnFileSysPath         = 0x80058000
)

// AppFiles 列出开始菜单“所有应用”里每个应用对应的文件，键是应用在 shell:AppsFolder 里的 ID
// （和应用列表里 Path 去掉 shell:AppsFolder\ 前缀后的那段相同）。
func AppFiles() (map[string]AppFile, error) {
	out := map[string]AppFile{}
	err := withSTA(func() error {
		var folder unsafe.Pointer
		if hr, _, _ := procSHGetKnownFolderItem.Call(uintptr(unsafe.Pointer(&folderIDAppsFolder)), 0, 0,
			uintptr(unsafe.Pointer(&iidIShellItem)), uintptr(unsafe.Pointer(&folder))); int32(hr) < 0 || folder == nil {
			return fmt.Errorf("读不到开始菜单的应用（0x%x）", uint32(hr))
		}
		defer comRelease(folder)
		var items unsafe.Pointer
		if hr := comCall(folder, shellItemBindToHandler, 0, uintptr(unsafe.Pointer(&bhidEnumItems)),
			uintptr(unsafe.Pointer(&iidIEnumShellItems)), uintptr(unsafe.Pointer(&items))); hr < 0 || items == nil {
			return fmt.Errorf("列不出开始菜单的应用（0x%x）", uint32(hr))
		}
		defer comRelease(items)
		for {
			var item unsafe.Pointer
			var fetched uint32
			if hr := comCall(items, enumShellItemsNext, 1, uintptr(unsafe.Pointer(&item)), uintptr(unsafe.Pointer(&fetched))); hr != 0 || fetched == 0 || item == nil {
				break // S_FALSE：列完了
			}
			id := shellItemName(item, sigdnParentRelativeParse)
			if id != "" {
				var f AppFile
				if p := shellItemName(item, sigdnFileSysPath); strings.EqualFold(filepath.Ext(p), ".lnk") {
					f.Shortcut = p
				} else if isFilePath(p) {
					f.Program = p
				}
				if t := linkTarget(item); isFilePath(t) {
					f.Program = t
				}
				if f.Program != "" || f.Shortcut != "" {
					out[id] = f
				}
			}
			comRelease(item)
		}
		return nil
	})
	return out, err
}

// shellItemName 取外壳项的一种名字（ID、文件路径等），没有时为空。
func shellItemName(item unsafe.Pointer, kind uint32) string {
	var p *uint16
	if hr := comCall(item, shellItemGetDisplayName, uintptr(kind), uintptr(unsafe.Pointer(&p))); hr < 0 || p == nil {
		return ""
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	return windows.UTF16PtrToString(p)
}

// linkTarget 取快捷方式指向的位置。
func linkTarget(item unsafe.Pointer) string {
	var item2 unsafe.Pointer
	if hr := comCall(item, iunknownQueryInterface, uintptr(unsafe.Pointer(&iidIShellItem2)), uintptr(unsafe.Pointer(&item2))); hr < 0 || item2 == nil {
		return ""
	}
	defer comRelease(item2)
	var p *uint16
	if hr := comCall(item2, shellItem2GetString, uintptr(unsafe.Pointer(&pkeyLinkTargetParsingPath)), uintptr(unsafe.Pointer(&p))); hr < 0 || p == nil {
		return ""
	}
	defer procCoTaskMemFree.Call(uintptr(unsafe.Pointer(p)))
	return windows.UTF16PtrToString(p)
}

// isFilePath 报告 p 是不是磁盘上的路径（C:\… 或 \\server\…），排除 ::{GUID} 这类虚拟位置。
func isFilePath(p string) bool {
	return len(p) > 3 && (p[1] == ':' && (p[2] == '\\' || p[2] == '/') || strings.HasPrefix(p, `\\`))
}
