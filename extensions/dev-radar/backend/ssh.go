package main

import (
	"os"
	"path/filepath"
	"strings"
)

type sshHost struct {
	Alias    string `json:"alias"`
	HostName string `json:"hostName"`
	User     string `json:"user"`
	Port     string `json:"port"`
}

func loadSSHHosts() []sshHost {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	cfgPath := filepath.Join(home, ".ssh", "config")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil
	}
	return parseSSHConfig(string(raw), filepath.Dir(cfgPath), map[string]bool{cfgPath: true})
}

func parseSSHConfig(content, baseDir string, visited map[string]bool) []sshHost {
	var out []sshHost
	var cur []*sshHost
	flush := func() {
		for _, h := range cur {
			if h.HostName == "" {
				h.HostName = h.Alias
			}
			out = append(out, *h)
		}
		cur = nil
	}

	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		// 支持 "Key value" 和 "Key=value"
		var key, val string
		if eq := strings.Index(line, "="); eq > 0 && (strings.IndexAny(line, " \t") < 0 || eq < strings.IndexAny(line, " \t")) {
			key = strings.ToLower(strings.TrimSpace(line[:eq]))
			val = strings.TrimSpace(line[eq+1:])
		} else {
			sp := strings.IndexAny(line, " \t")
			if sp < 0 {
				continue
			}
			key = strings.ToLower(line[:sp])
			val = strings.TrimSpace(line[sp+1:])
		}
		switch key {
		case "include":
			pattern := val
			if strings.HasPrefix(pattern, "~/") {
				if home, err := os.UserHomeDir(); err == nil {
					pattern = filepath.Join(home, pattern[2:])
				}
			} else if !filepath.IsAbs(pattern) {
				pattern = filepath.Join(baseDir, pattern)
			}
			matches, _ := filepath.Glob(pattern)
			for _, m := range matches {
				if visited[m] {
					continue
				}
				visited[m] = true
				if sub, err := os.ReadFile(m); err == nil {
					flush()
					out = append(out, parseSSHConfig(string(sub), filepath.Dir(m), visited)...)
				}
			}
		case "host":
			flush()
			for _, alias := range strings.Fields(val) {
				if strings.ContainsAny(alias, "*?!") {
					continue
				}
				cur = append(cur, &sshHost{Alias: alias})
			}
		case "hostname":
			for _, h := range cur {
				h.HostName = val
			}
		case "user":
			for _, h := range cur {
				h.User = val
			}
		case "port":
			for _, h := range cur {
				h.Port = val
			}
		}
	}
	flush()
	return out
}
