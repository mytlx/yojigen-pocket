package platform

import (
	"errors"
	"strings"
)

// 权限问题统一在这里认：
//
//   - macOS 的隐私权限（辅助功能、屏幕录制、完全磁盘访问、自动化）由用户在系统设置里给，
//     状态集中显示在「设置 → 关于 → 环境检查」，每一项都有「去授权」。
//   - Windows 上本应用始终以普通身份运行。要管理员权限的事（写 hosts、改系统环境变量、
//     以管理员身份打开命令行）在用到的那一刻用 RunAsAdmin 单独提权，由系统弹出确认框。
//   - 操作因为权限失败时，用 ExplainDenied 认出缺的是哪一项，告诉用户去哪里打开，
//     不让它悄无声息地失败。

// ErrAdminCanceled 表示用户在用户账户控制的确认框里点了“否”。
var ErrAdminCanceled = errors.New("已取消：没有同意以管理员身份运行")

// Denied 是一次因为系统权限没做成的操作：缺的是哪一项，去哪里打开。
type Denied struct {
	Kind string // automation | accessibility | admin
	Hint string
}

func (d *Denied) Error() string { return d.Hint }

// 都是系统原样给的错误信息或错误码，中英文系统都认。
var deniedPatterns = []struct {
	kind  string
	marks []string
}{
	// 自动化（Apple 事件）：osascript 控制 System Events、访达时没被允许。
	{"automation", []string{"-1743", "not authorized to send apple events", "未获得授权将apple事件", "不允许发送apple事件"}},
	// 辅助功能：System Events 模拟按键时没被允许。
	{"accessibility", []string{"-1719", "(1002)", "not allowed to send keystrokes", "not allowed assistive access", "不允许发送按键", "不允许辅助访问"}},
	// Windows：要管理员权限。
	{"admin", []string{"access is denied", "拒绝访问", "requires elevation", "需要提升", "error_elevation_required", "error_access_denied"}},
}

var deniedHints = map[string]string{
	"automation":    "系统没有允许 Yojigen Pocket 控制其他应用。到「设置 → 关于 → 环境检查」，点「自动化权限」后面的「去授权」，打开 Yojigen Pocket 下面的开关",
	"accessibility": "系统没有允许 Yojigen Pocket 模拟按键。到「设置 → 关于 → 环境检查」，点「辅助功能权限」后面的「去授权」",
	"admin":         "这一步要管理员权限。用「以管理员身份打开」再试一次",
}

// ExplainDenied 从命令的输出或错误里认出“系统不让做”的几种情况；不是权限问题时返回 nil。
func ExplainDenied(output string) *Denied {
	s := strings.ToLower(strings.ReplaceAll(output, " ", ""))
	for _, p := range deniedPatterns {
		for _, m := range p.marks {
			if strings.Contains(s, strings.ReplaceAll(m, " ", "")) {
				return &Denied{Kind: p.kind, Hint: deniedHints[p.kind]}
			}
		}
	}
	return nil
}

// AutomationStatus 是本应用能不能用 Apple 事件控制另一个应用（「隐私与安全性 → 自动化」）。
type AutomationStatus int

const (
	AutomationUnknown  AutomationStatus = iota // 查不了，或者对方没在运行
	AutomationAllowed                          // 允许了
	AutomationDenied                           // 被拒绝了
	AutomationNotAsked                         // 还没问过：第一次用时系统会弹窗问
)
