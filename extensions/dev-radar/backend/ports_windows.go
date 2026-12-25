package main

import (
	"bytes"
	"encoding/csv"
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

func hiddenCmd(name string, args ...string) *exec.Cmd {
	cmd := exec.Command(name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}

func listListeningPorts() ([]portEntry, error) {
	out, err := hiddenCmd("netstat", "-ano", "-p", "TCP").Output()
	if err != nil {
		return nil, fmt.Errorf("netstat 执行失败：%w", err)
	}
	procNames := listProcessNames()
	return parseNetstat(string(out), procNames), nil
}

func listProcessNames() map[int]string {
	out, err := hiddenCmd("tasklist", "/FO", "CSV", "/NH").Output()
	if err != nil {
		return map[int]string{}
	}
	r := csv.NewReader(bytes.NewReader(out))
	records, err := r.ReadAll()
	if err != nil {
		return map[int]string{}
	}
	names := make(map[int]string, len(records))
	for _, rec := range records {
		if len(rec) < 2 {
			continue
		}
		if pid, err := strconv.Atoi(strings.TrimSpace(rec[1])); err == nil {
			names[pid] = strings.TrimSpace(rec[0])
		}
	}
	return names
}

func parseNetstat(out string, names map[int]string) []portEntry {
	seen := map[string]bool{}
	var entries []portEntry
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		if !strings.EqualFold(fields[0], "TCP") || !strings.EqualFold(fields[3], "LISTENING") {
			continue
		}
		addr := fields[1]
		idx := strings.LastIndex(addr, ":")
		if idx < 0 {
			continue
		}
		port, err := strconv.Atoi(addr[idx+1:])
		if err != nil || port <= 0 {
			continue
		}
		pid, err := strconv.Atoi(fields[4])
		if err != nil || pid <= 0 {
			continue
		}
		key := fmt.Sprintf("%d:%d", port, pid)
		if seen[key] {
			continue
		}
		seen[key] = true
		entries = append(entries, portEntry{
			Port:    port,
			Addr:    addr,
			PID:     pid,
			Process: names[pid],
		})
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
	args := []string{"/PID", strconv.Itoa(pid)}
	if force {
		args = []string{"/F", "/PID", strconv.Itoa(pid)}
	}
	out, err := hiddenCmd("taskkill", args...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("结束进程失败：%s", msg)
	}
	return nil
}

func openSSHInTerminal(alias string) error {
	if _, err := exec.LookPath("wt"); err == nil {
		return exec.Command("wt", "ssh", alias).Start()
	}
	return exec.Command("cmd", "/c", "start", "ssh", alias).Start()
}

func openRepo(path string) error {
	if code, err := exec.LookPath("code"); err == nil {
		return hiddenCmd(code, path).Start()
	}
	return exec.Command("explorer", path).Start()
}
