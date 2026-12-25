package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type repoEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

var (
	repoMu       sync.Mutex
	repoCache    []repoEntry
	repoCachedAt time.Time
	repoKey      string
)

var skipRepoDirs = map[string]bool{
	"node_modules": true,
	"vendor":       true,
	"dist":         true,
	"build":        true,
	"target":       true,
	".cache":       true,
	".venv":        true,
	"__pycache__":  true,
}

func defaultRepoRoots() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	candidates := []string{"Projects", "projects", "Code", "code", "workspace", "src", "dev", "GitHub"}
	var out []string
	seen := map[string]bool{}
	for _, name := range candidates {
		p := filepath.Join(home, name)
		key := strings.ToLower(p)
		if seen[key] {
			continue
		}
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			seen[key] = true
			out = append(out, p)
		}
	}
	return out
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func invalidateRepoCache() {
	repoMu.Lock()
	repoCachedAt = time.Time{}
	repoMu.Unlock()
}

func scanRepos(roots []string, force bool) []repoEntry {
	key := strings.Join(roots, "\n")
	repoMu.Lock()
	if !force && key == repoKey && !repoCachedAt.IsZero() && time.Since(repoCachedAt) < 60*time.Second {
		cp := make([]repoEntry, len(repoCache))
		copy(cp, repoCache)
		repoMu.Unlock()
		return cp
	}
	repoMu.Unlock()

	seen := map[string]bool{}
	var out []repoEntry
	for _, raw := range roots {
		root := expandHome(strings.TrimSpace(raw))
		if root == "" {
			continue
		}
		root = filepath.Clean(root)
		walkRepos(root, 0, 3, seen, &out)
	}
	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})

	repoMu.Lock()
	repoKey = key
	repoCache = out
	repoCachedAt = time.Now()
	cp := make([]repoEntry, len(out))
	copy(cp, out)
	repoMu.Unlock()
	return cp
}

func walkRepos(dir string, depth, maxDepth int, seen map[string]bool, out *[]repoEntry) {
	if depth > maxDepth {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.Name() == ".git" {
			clean := filepath.Clean(dir)
			k := strings.ToLower(clean)
			if !seen[k] {
				seen[k] = true
				*out = append(*out, repoEntry{Name: filepath.Base(clean), Path: clean})
			}
			return // 找到 .git 后不再往仓库内部递归
		}
	}
	if depth == maxDepth {
		return
	}
	for _, e := range entries {
		if !e.IsDir() || e.Type()&fs.ModeSymlink != 0 {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") || skipRepoDirs[name] {
			continue
		}
		walkRepos(filepath.Join(dir, name), depth+1, maxDepth, seen, out)
	}
}
