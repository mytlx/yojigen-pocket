//go:build !windows && !darwin

package providers

import (
	"context"
	"errors"
)

func listListeningPorts(context.Context) ([]portEntry, error) {
	return nil, errors.New("当前系统暂不支持监听端口扫描")
}

func killPortProcess(context.Context, int, bool) error {
	return errors.New("当前系统暂不支持结束进程")
}
