//go:build !darwin && !windows

package platform

func FindEditors() []Program { return nil }
