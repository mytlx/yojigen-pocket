//go:build !windows && !darwin

package main

import (
	"errors"
	"os/exec"
)

type portEntry struct {
	Port    int    `json:"port"`
	Addr    string `json:"addr"`
	PID     int    `json:"pid"`
	Process string `json:"process"`
}

func listListeningPorts() ([]portEntry, error) {
	return nil, errors.New("当前系统暂不支持监听端口扫描")
}

func killProcess(pid int, force bool) error {
	return errors.New("当前系统暂不支持结束进程")
}

func openSSHInTerminal(alias string) error {
	return errors.New("当前系统暂不支持启动 SSH 终端")
}

func openRepo(path string) error {
	if code, err := exec.LookPath("code"); err == nil {
		return exec.Command(code, path).Start()
	}
	return exec.Command("xdg-open", path).Start()
}
