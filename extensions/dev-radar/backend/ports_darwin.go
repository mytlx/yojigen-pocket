//go:build darwin

package main

import (
	"fmt"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"syscall"
)

type portEntry struct {
	Port    int    `json:"port"`
	Addr    string `json:"addr"`
	PID     int    `json:"pid"`
	Process string `json:"process"`
}

func listListeningPorts() ([]portEntry, error) {
	out, err := exec.Command("lsof", "-iTCP", "-sTCP:LISTEN", "-nP", "-F", "pcn").Output()
	if err != nil && len(out) == 0 {
		return nil, fmt.Errorf("lsof 执行失败：%w", err)
	}
	return parseLsofF(string(out)), nil
}

func parseLsofF(out string) []portEntry {
	seen := map[string]bool{}
	var entries []portEntry
	var curPID int
	var curCmd string
	for _, line := range strings.Split(out, "\n") {
		if len(line) < 2 {
			continue
		}
		val := strings.TrimSpace(line[1:])
		switch line[0] {
		case 'p':
			curPID, _ = strconv.Atoi(val)
			curCmd = ""
		case 'c':
			curCmd = val
		case 'n':
			if curPID <= 0 {
				continue
			}
			idx := strings.LastIndex(val, ":")
			if idx < 0 {
				continue
			}
			port, err := strconv.Atoi(val[idx+1:])
			if err != nil || port <= 0 {
				continue
			}
			key := fmt.Sprintf("%d:%d", port, curPID)
			if seen[key] {
				continue
			}
			seen[key] = true
			entries = append(entries, portEntry{
				Port:    port,
				Addr:    val,
				PID:     curPID,
				Process: curCmd,
			})
		}
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].Port != entries[j].Port {
			return entries[i].Port < entries[j].Port
		}
		return entries[i].PID < entries[j].PID
	})
	return entries
}

func killProcess(pid int, force bool) error {
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	if err := syscall.Kill(pid, sig); err != nil {
		return fmt.Errorf("结束进程失败：%w", err)
	}
	return nil
}

func openSSHInTerminal(alias string) error {
	escaped := strings.ReplaceAll(alias, `"`, `\"`)
	script := fmt.Sprintf(`tell application "Terminal" to do script "ssh %s"`, escaped)
	return exec.Command("osascript", "-e", script, "-e", `tell application "Terminal" to activate`).Start()
}

func openRepo(path string) error {
	if code, err := exec.LookPath("code"); err == nil {
		return exec.Command(code, path).Start()
	}
	return exec.Command("open", path).Start()
}
