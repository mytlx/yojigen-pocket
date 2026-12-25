package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type rpcRequest struct {
	ID     int64           `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type rpcResponse struct {
	ID     int64  `json:"id"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

type searchReq struct {
	Scope  string `json:"scope"`
	Query  string `json:"query"`
	Scoped bool   `json:"scoped"`
}

type radarConfig struct {
	RepoRoots []string `json:"repoRoots"`
}

func configPath() string {
	dir := os.Getenv("POCKET_DATA_DIR")
	if dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "config.json")
}

func loadConfig() radarConfig {
	raw, err := os.ReadFile(configPath())
	if err != nil {
		return radarConfig{RepoRoots: defaultRepoRoots()}
	}
	var cfg radarConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return radarConfig{RepoRoots: defaultRepoRoots()}
	}
	if len(cfg.RepoRoots) == 0 {
		cfg.RepoRoots = defaultRepoRoots()
	}
	return cfg
}

func saveConfig(cfg radarConfig) error {
	p := configPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, raw, 0o644)
}

func handleSearch(req searchReq) (map[string]any, error) {
	q := strings.ToLower(strings.TrimSpace(req.Query))
	switch req.Scope {
	case "ports":
		ports, err := listListeningPorts()
		if err != nil {
			return nil, err
		}
		items := make([]map[string]any, 0, len(ports))
		for _, p := range ports {
			portStr := strconv.Itoa(p.Port)
			if q != "" && !strings.Contains(portStr, q) && !strings.Contains(strings.ToLower(p.Process), q) && !strings.Contains(strconv.Itoa(p.PID), q) {
				continue
			}
			title := fmt.Sprintf(":%d", p.Port)
			if p.Process != "" {
				title = fmt.Sprintf(":%d  %s", p.Port, p.Process)
			}
			sub := fmt.Sprintf("PID %d · %s", p.PID, p.Addr)
			items = append(items, map[string]any{
				"id":       fmt.Sprintf("%d-%d", p.Port, p.PID),
				"title":    title,
				"subtitle": sub,
				"icon":     "svg:network",
				"preview": map[string]any{
					"type": "text",
					"text": fmt.Sprintf("端口：%d\n地址：%s\n进程：%s\nPID：%d", p.Port, p.Addr, p.Process, p.PID),
				},
				"actions": []map[string]any{
					{
						"type":     "backend",
						"title":    "结束进程",
						"method":   "action",
						"params":   []any{"kill", p.PID},
						"confirm":  fmt.Sprintf("确定结束 %s（PID %d，端口 %d）？", p.Process, p.PID, p.Port),
						"keepOpen": true,
					},
					{
						"type":     "backend",
						"title":    "强制结束进程",
						"method":   "action",
						"params":   []any{"killForce", p.PID},
						"confirm":  fmt.Sprintf("确定强制杀死 %s（PID %d）？", p.Process, p.PID),
						"shortcut": "mod+enter",
						"keepOpen": true,
					},
					{"type": "copy", "title": "复制端口号", "text": portStr},
					{"type": "copy", "title": "复制 PID", "text": strconv.Itoa(p.PID)},
				},
			})
		}
		return map[string]any{"items": items}, nil

	case "ssh":
		hosts := loadSSHHosts()
		items := make([]map[string]any, 0, len(hosts))
		for _, h := range hosts {
			hay := strings.ToLower(h.Alias + " " + h.HostName + " " + h.User)
			if q != "" && !strings.Contains(hay, q) {
				continue
			}
			addr := h.HostName
			if h.User != "" {
				addr = h.User + "@" + addr
			}
			if h.Port != "" && h.Port != "22" {
				addr += ":" + h.Port
			}
			items = append(items, map[string]any{
				"id":       h.Alias,
				"title":    h.Alias,
				"subtitle": addr,
				"icon":     "svg:terminal",
				"preview": map[string]any{
					"type": "text",
					"text": fmt.Sprintf("Host %s\n  HostName %s\n  User %s\n  Port %s", h.Alias, h.HostName, h.User, nonEmpty(h.Port, "22")),
				},
				"actions": []map[string]any{
					{"type": "backend", "title": "在终端连接", "method": "action", "params": []any{"openSSH", h.Alias}},
					{"type": "copy", "title": "复制 ssh 命令", "text": "ssh " + h.Alias},
					{"type": "copy", "title": "复制地址", "text": addr},
				},
			})
		}
		return map[string]any{"items": items}, nil

	case "repos":
		cfg := loadConfig()
		repos := scanRepos(cfg.RepoRoots, false)
		items := make([]map[string]any, 0, len(repos))
		for _, r := range repos {
			if q != "" && !strings.Contains(strings.ToLower(r.Name), q) && !strings.Contains(strings.ToLower(r.Path), q) {
				continue
			}
			items = append(items, map[string]any{
				"id":       r.Path,
				"title":    r.Name,
				"subtitle": r.Path,
				"icon":     "svg:folder",
				"actions": []map[string]any{
					{"type": "backend", "title": "打开项目", "method": "action", "params": []any{"openRepo", r.Path}},
					{"type": "reveal", "title": "在文件夹中显示", "target": r.Path},
					{"type": "copy", "title": "复制路径", "text": r.Path},
				},
			})
		}
		return map[string]any{"items": items}, nil
	}
	return map[string]any{"items": []any{}}, nil
}

func handleAction(params []any) (map[string]any, error) {
	if len(params) < 2 {
		return nil, errors.New("参数不足")
	}
	kind, _ := params[0].(string)
	switch kind {
	case "kill", "killForce":
		pidF, ok := params[1].(float64)
		if !ok || int(pidF) <= 0 {
			return nil, errors.New("PID 不合法")
		}
		pid := int(pidF)
		force := kind == "killForce"
		if err := killProcess(pid, force); err != nil {
			return nil, err
		}
		msg := fmt.Sprintf("已结束进程 %d", pid)
		if force {
			msg = fmt.Sprintf("已强制结束进程 %d", pid)
		}
		return map[string]any{"toast": msg, "refresh": true}, nil
	case "openSSH":
		alias, _ := params[1].(string)
		if alias == "" {
			return nil, errors.New("缺少 SSH 主机别名")
		}
		if err := openSSHInTerminal(alias); err != nil {
			return nil, err
		}
		return map[string]any{"toast": "已启动 SSH：" + alias}, nil
	case "openRepo":
		repoPath, _ := params[1].(string)
		if repoPath == "" {
			return nil, errors.New("缺少项目路径")
		}
		if err := openRepo(repoPath); err != nil {
			return nil, err
		}
		return map[string]any{"toast": "已打开项目：" + filepath.Base(repoPath)}, nil
	}
	return nil, fmt.Errorf("不支持的动作：%s", kind)
}

func dispatch(method string, rawParams json.RawMessage) (any, error) {
	switch method {
	case "search":
		var arr []searchReq
		if err := json.Unmarshal(rawParams, &arr); err != nil || len(arr) == 0 {
			return nil, errors.New("无效的搜索参数")
		}
		return handleSearch(arr[0])
	case "action":
		var arr []any
		if err := json.Unmarshal(rawParams, &arr); err != nil {
			return nil, errors.New("无效的动作参数")
		}
		return handleAction(arr)
	case "overview":
		cfg := loadConfig()
		ports, _ := listListeningPorts()
		hosts := loadSSHHosts()
		repos := scanRepos(cfg.RepoRoots, true)
		return map[string]any{
			"ports":     ports,
			"ssh":       hosts,
			"repos":     repos,
			"repoRoots": cfg.RepoRoots,
		}, nil
	case "getConfig":
		return loadConfig(), nil
	case "setConfig":
		var arr []radarConfig
		if err := json.Unmarshal(rawParams, &arr); err != nil || len(arr) == 0 {
			return nil, errors.New("无效的配置")
		}
		cleaned := make([]string, 0, len(arr[0].RepoRoots))
		for _, r := range arr[0].RepoRoots {
			if r = strings.TrimSpace(r); r != "" {
				cleaned = append(cleaned, r)
			}
		}
		cfg := radarConfig{RepoRoots: cleaned}
		if err := saveConfig(cfg); err != nil {
			return nil, err
		}
		invalidateRepoCache()
		return cfg, nil
	}
	return nil, fmt.Errorf("未知方法：%s", method)
}

func nonEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func main() {
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 64<<10), 16<<20)
	enc := json.NewEncoder(os.Stdout)
	for sc.Scan() {
		var req rpcRequest
		if err := json.Unmarshal(sc.Bytes(), &req); err != nil {
			continue
		}
		res, err := dispatch(req.Method, req.Params)
		resp := rpcResponse{ID: req.ID}
		if err != nil {
			resp.Error = err.Error()
		} else {
			resp.Result = res
		}
		_ = enc.Encode(resp)
	}
}
