package main

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"

	"github.com/egoist/mygo"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/hosts"
	"yojigen-pocket/internal/llm"
	"yojigen-pocket/internal/providers"
)

// HostsChanged 在 hosts 的方案、勾选或文件变化时发出。
var HostsChanged = mygo.NewEvent[hosts.State]("hosts:changed")

// Hosts 是 hosts 切换。应用一直以普通身份运行，只在写入 hosts 的那一刻由系统弹框授权。
type Hosts struct{ a *App }

// hostsSetup 在测试构建里换掉 hosts 文件的位置和授权方式，测试不能碰系统真正的 hosts。
var hostsSetup = func(*App, *hosts.Manager) {}

func (a *App) openHosts() {
	a.hosts = hosts.New(filepath.Join(a.paths.Data, "hosts"))
	a.hosts.Client = &http.Client{Transport: llm.HTTPClient.Transport}
	hostsSetup(a, a.hosts)
	a.hosts.OnChange = func() {
		a.syncHostsCommands()
		HostsChanged.Broadcast(a.hosts.State())
		ResultsChanged.Broadcast(struct{}{})
	}
	a.syncHostsCommands()
}

// syncHostsCommands 让每套方案都能在搜索框里直接切换，也能各自绑快捷键。
func (a *App) syncHostsCommands() {
	var list []*providers.FeatureCommand
	for _, s := range a.hosts.Schemes() {
		title, desc := "启用 Hosts："+s.Name, "写入 hosts 文件，立即生效"
		if s.On {
			title, desc = "关闭 Hosts："+s.Name, "现在是启用的"
		}
		if g := a.hosts.GroupName(s.Group); g != "" {
			desc = g + " · " + desc
		}
		list = append(list, &providers.FeatureCommand{
			ID: "hosts-" + s.ID, Feature: "hosts", Title: title, Icon: "svg:network", Category: "开发工具", Desc: desc,
			Keywords: []string{"hosts", s.Name},
			Run: func(_ context.Context, r *core.Run) error {
				r.Hide()
				go a.switchHosts(s.ID)
				return nil
			},
		})
	}
	a.features.SetDynamic(list)
}

// switchHosts 从搜索框或快捷键切换一套方案，并写进文件。串行执行并仅回滚当前切换的方案，避免并发切换互相覆盖。
func (a *App) switchHosts(id string) {
	a.hostsSwitchMu.Lock()
	defer a.hostsSwitchMu.Unlock()
	before := a.hosts.Schemes()
	for _, s := range before {
		if s.ID != id {
			continue
		}
		err := a.hosts.Toggle(id, !s.On)
		if err == nil {
			err = a.hosts.Apply()
		}
		if err != nil {
			_ = a.hosts.Toggle(id, s.On)
			if !errors.Is(err, hosts.ErrCanceled) {
				logError("hosts", "切换「%s」失败：%v", s.Name, err)
				a.host.Notify("Hosts 没有切换", err.Error())
			}
			return
		}
		logInfo("hosts", "切换「%s」：%v", s.Name, !s.On)
		if s.On {
			a.host.Notify("已关闭 Hosts："+s.Name, "")
		} else {
			a.host.Notify("已启用 Hosts："+s.Name, "")
		}
		return
	}
}

// authorize 执行可能弹出系统授权框的操作。授权框会拿走焦点，这期间主窗口不能自动隐藏。
func (h *Hosts) authorize(what string, fn func() error) error {
	h.a.blurPaused.Store(true)
	defer h.a.blurPaused.Store(false)
	err := fn()
	switch {
	case err == nil:
		logInfo("hosts", "%s", what)
	case !errors.Is(err, hosts.ErrCanceled):
		logError("hosts", "%s失败：%v", what, err)
	}
	return err
}

// HostsPreview 是现在的文件和应用之后的样子。
type HostsPreview struct {
	Current string `json:"current"`
	Next    string `json:"next"`
}

// State 返回全部方案和 hosts 文件的状态。
func (h *Hosts) State() hosts.State { return h.a.hosts.State() }

// Preview 返回现在的 hosts 文件，和应用之后的样子。
func (h *Hosts) Preview() (HostsPreview, error) {
	cur, next, err := h.a.hosts.Preview()
	return HostsPreview{cur, next}, err
}

// SaveScheme 新建（ID 为空）或修改一套方案，返回 ID。
func (h *Hosts) SaveScheme(s hosts.Scheme) (string, error) { return h.a.hosts.SaveScheme(s) }

// Toggle 勾选或取消一套方案；写进文件用 Apply。
func (h *Hosts) Toggle(id string, on bool) error { return h.a.hosts.Toggle(id, on) }

// RemoveScheme 删除一套方案。
func (h *Hosts) RemoveScheme(id string) error { return h.a.hosts.RemoveScheme(id) }

// MoveScheme 把方案挪到某个分组里、排在 before 前面；before 为空时排到最后。
func (h *Hosts) MoveScheme(id, group, before string) error {
	return h.a.hosts.MoveScheme(id, group, before)
}

// SaveGroup 新建（ID 为空）或修改一个分组，返回 ID。
func (h *Hosts) SaveGroup(g hosts.Group) (string, error) { return h.a.hosts.SaveGroup(g) }

// RemoveGroup 删除分组，里面的方案移到分组外面。
func (h *Hosts) RemoveGroup(id string) error { return h.a.hosts.RemoveGroup(id) }

// MoveGroup 把分组往上（-1）或往下（1）挪。
func (h *Hosts) MoveGroup(id string, by int) error { return h.a.hosts.MoveGroup(id, by) }

// Fetch 从方案的地址更新内容。
func (h *Hosts) Fetch(ctx context.Context, id string) error { return h.a.hosts.Fetch(ctx, id) }

// Apply 把勾选的方案写进 hosts 文件，没有写权限时由系统弹框授权。
func (h *Hosts) Apply() error { return h.authorize("写入 hosts", h.a.hosts.Apply) }

// SaveSystem 修改 hosts 文件里不归本应用管的内容。
func (h *Hosts) SaveSystem(text string) error {
	return h.authorize("修改 hosts 原有内容", func() error { return h.a.hosts.SaveSystem(text) })
}

// Grant 让当前用户以后写 hosts 不再需要授权，或者收回。
func (h *Hosts) Grant(allow bool) error {
	what := "允许直接修改 hosts"
	if !allow {
		what = "收回直接修改 hosts 的权限"
	}
	return h.authorize(what, func() error { return h.a.hosts.Grant(allow) })
}

// Backups 列出写入之前留下的备份。
func (h *Hosts) Backups() []hosts.Backup { return h.a.hosts.Backups() }

// BackupText 返回一份备份的内容。
func (h *Hosts) BackupText(name string) (string, error) { return h.a.hosts.BackupText(name) }

// Restore 把 hosts 文件还原成某一份备份。
func (h *Hosts) Restore(name string) error {
	return h.authorize("还原 hosts", func() error { return h.a.hosts.Restore(name) })
}
