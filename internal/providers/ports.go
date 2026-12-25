package providers

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"yojigen-pocket/internal/core"
	"yojigen-pocket/internal/match"
)

type portEntry struct {
	Port    int
	Addr    string
	PID     int
	Process string
}

// Ports 是内置的监听端口查询与进程查杀数据源（默认前缀 port / dk）。
type Ports struct{}

// Info 实现 core.Provider。
func (Ports) Info() core.Info {
	return core.Info{
		ID:    "ports",
		Title: "端口管理",
		Icon:  "svg:network",
		Async: true,
		Delay: 100 * time.Millisecond,
	}
}

// Entrance 实现 core.Entrance。
func (Ports) Entrance() core.Scope {
	return core.Scope{
		ID:          "ports",
		Title:       "监听端口",
		Icon:        "svg:network",
		Placeholder: "输入端口号、进程名或 PID…",
	}
}

// Search 实现 core.Provider：仅在作用域/前缀触发，不污染全局搜索。
func (Ports) Search(ctx context.Context, req *core.Request) []core.Item {
	if !req.Scoped {
		return nil
	}
	entries, err := listListeningPorts(ctx)
	if err != nil {
		return []core.Item{{
			ID:          "ports:error",
			Title:       "读取监听端口失败",
			Subtitle:    err.Error(),
			Icon:        "svg:alert",
			Source:      "ports",
			SourceLabel: "端口",
			Error:       true,
			Ephem:       true,
			Score:       1,
		}}
	}
	return filterPortItems(entries, req.Text)
}

func filterPortItems(entries []portEntry, queryText string) []core.Item {
	q := strings.ToLower(strings.TrimSpace(queryText))
	mq := match.NewQuery(strings.TrimSpace(queryText))
	out := make([]core.Item, 0, len(entries))
	for i, p := range entries {
		portStr := strconv.Itoa(p.Port)
		pidStr := strconv.Itoa(p.PID)
		score := 1 - float64(i)*0.0005
		if q != "" {
			switch {
			case portStr == q:
				score = 1.0
			case strings.HasPrefix(portStr, q):
				score = 0.95
			case strings.Contains(portStr, q) || strings.Contains(pidStr, q) || strings.Contains(strings.ToLower(p.Addr), q):
				score = 0.85
			case strings.Contains(strings.ToLower(p.Process), q):
				score = 0.8
			case p.Process != "":
				if r := match.Prepare(p.Process).Match(mq); r.OK && r.Score > 0 {
					score = r.Score * 0.75
				} else {
					continue
				}
			default:
				continue
			}
		}

		proc := p.Process
		if proc == "" {
			proc = "未知进程"
		}
		title := fmt.Sprintf(":%d  %s", p.Port, proc)
		sub := fmt.Sprintf("PID %d · %s", p.PID, p.Addr)
		pid := p.PID
		port := p.Port
		out = append(out, core.Item{
			ID:          fmt.Sprintf("ports:%d-%d", port, pid),
			Title:       title,
			Subtitle:    sub,
			Icon:        "svg:network",
			Source:      "ports",
			SourceLabel: "端口",
			Ephem:       true,
			Score:       score,
			Preview: &core.Preview{
				Type: "text",
				Text: fmt.Sprintf("端口：%d\n地址：%s\n进程：%s\nPID：%d", port, p.Addr, proc, pid),
			},
			Actions: []core.Action{
				{
					Type:     core.ActionFunc,
					Title:    "结束进程",
					Confirm:  fmt.Sprintf("确定结束 %s（PID %d，端口 %d）？", proc, pid, port),
					KeepOpen: true,
					Fn: func(ctx context.Context, r *core.Run) error {
						if err := killPortProcess(ctx, pid, false); err != nil {
							return err
						}
						r.Toast(fmt.Sprintf("已结束 %s（PID %d）", proc, pid))
						r.Refresh()
						return nil
					},
				},
				{
					Type:     core.ActionFunc,
					Title:    "强制结束进程",
					Confirm:  fmt.Sprintf("确定强制杀死 %s（PID %d，端口 %d）？", proc, pid, port),
					Shortcut: "mod+enter",
					KeepOpen: true,
					Fn: func(ctx context.Context, r *core.Run) error {
						if err := killPortProcess(ctx, pid, true); err != nil {
							return err
						}
						r.Toast(fmt.Sprintf("已强制结束 %s（PID %d）", proc, pid))
						r.Refresh()
						return nil
					},
				},
				{Type: core.ActionCopy, Title: "复制端口号", Text: portStr},
				{Type: core.ActionCopy, Title: "复制 PID", Text: pidStr},
			},
		})
	}
	return out
}
