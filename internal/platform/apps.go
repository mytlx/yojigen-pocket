package platform

import (
	"path/filepath"
	"strings"
)

// AppMatches 看前台程序是不是名单上的这一个。名单上写的可以是程序名（Safari、微信）、
// 进程名（game.exe，写不写 .exe 都行）或者 .app 的名字（Steam.app），不分大小写。
func AppMatches(entry string, app App) bool {
	want := appKey(entry)
	if want == "" {
		return false
	}
	for _, have := range []string{app.Name, filepath.Base(app.Path)} {
		if have != "" && have != "." && appKey(have) == want {
			return true
		}
	}
	return false
}

func appKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	for _, ext := range []string{".exe", ".app"} {
		s = strings.TrimSuffix(s, ext)
	}
	return s
}
