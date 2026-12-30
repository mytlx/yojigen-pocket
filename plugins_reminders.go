package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/egoist/mygo"

	"yojigen-pocket/internal/providers"
	"yojigen-pocket/internal/reminders"
)

// reminderPrefix 是提醒通知的 ID 前缀，后面是「扩展/工具/时间/提醒 ID」。点通知时靠它找回去，应用重启过也一样。
const reminderPrefix = "reminder/"

// showReminder 弹出一条提醒。测试构建里换成只记录，不打扰正在用电脑的人。
var showReminder = func(id, title, body string) {
	go func() {
		if err := mygo.NewNotification(mygo.NotificationOptions{ID: id, Title: title, Body: body}).Show(); err != nil {
			logError("reminder", "提醒没有弹出来（%s）：%v", title, err)
		}
	}()
}

func (a *App) startReminders() {
	a.reminders = &reminders.Scheduler{
		Dir: filepath.Join(a.paths.Data, "plugins"),
		Active: func(id string) bool {
			m, _, ok := a.plugins.ManifestOf(id)
			return ok && m.Permissions.Reminders
		},
		Fire: a.fireReminders,
	}
	mygo.App.OnNotificationClick(a.openReminder)
	a.reminders.Start()
}

// fireReminders 通知到点的提醒。一次有很多条（电脑关了一天）时合成一条，不刷屏。
func (a *App) fireReminders(plugin string, due []reminders.Reminder) {
	id := func(r reminders.Reminder) string {
		return reminderPrefix + plugin + "/" + r.Tool + "/" + strconv.FormatInt(r.At, 10) + "/" + r.ID
	}
	logInfo("reminder", "%s：%d 条提醒到点", plugin, len(due))
	if len(due) > 3 {
		names := make([]string, 0, 3)
		for _, r := range due[:3] {
			names = append(names, r.Title)
		}
		showReminder(reminderPrefix+plugin+"/"+due[0].Tool+"/"+strconv.FormatInt(due[0].At, 10)+"/", fmt.Sprintf("有 %d 条提醒", len(due)), strings.Join(names, "、")+"…")
		return
	}
	for _, r := range due {
		showReminder(id(r), r.Title, r.Body)
	}
}

// openReminder 在点了通知之后打开对应的工具，并告诉它是哪一条。
func (a *App) openReminder(id string) {
	rest, ok := strings.CutPrefix(id, reminderPrefix)
	if !ok {
		return
	}
	parts := strings.SplitN(rest, "/", 4)
	if len(parts) != 4 {
		return
	}
	v, ok := a.plugins.ViewOf(parts[0], parts[1])
	if !ok {
		return
	}
	view := *v
	// 带上时间：同一条任务第二次提醒时参数不一样，开着的页面才知道又被叫到了。
	view.Args = map[string]string{"reminder": parts[3], "at": parts[2]}
	// 已经开着独立窗口的用那个窗口，否则打开主窗口。
	if a.detachedOpen(detachRequestFor(&view).key()) {
		if _, err := a.detach(detachRequestFor(&view)); err == nil {
			a.recordUsage(pluginItemID(parts[0], parts[1]))
			return
		}
	}
	a.recordUsage(pluginItemID(parts[0], parts[1]))
	a.showPanelWithView(&view)
}

func (a *App) detachedOpen(key string) bool {
	a.detachedMu.Lock()
	defer a.detachedMu.Unlock()
	for _, d := range a.detached {
		if d.key == key {
			return true
		}
	}
	return false
}

// reminderCall 处理 pocket.reminders.*。
func (h *pluginHost) reminderCall(m providers.Manifest, id, tool, name string, args callArgs) (any, error) {
	if !m.Permissions.Reminders {
		return nil, errPermission
	}
	switch name {
	case "set":
		var list []reminders.Reminder
		if len(args) > 0 && args[0] != nil {
			raw, err := json.Marshal(args[0])
			if err != nil {
				return nil, err
			}
			if err := json.Unmarshal(raw, &list); err != nil {
				return nil, errors.New("提醒的格式不对：要的是 [{ id, at, title, body }]")
			}
		}
		for i := range list {
			list[i].Tool = tool // 点通知时回到登记它的那个工具
		}
		return nil, h.a.reminders.Set(id, list)
	case "list":
		if list := h.a.reminders.Pending(id); list != nil {
			return list, nil
		}
		return []reminders.Reminder{}, nil
	}
	return nil, fmt.Errorf("不支持的调用：reminders.%s", name)
}
