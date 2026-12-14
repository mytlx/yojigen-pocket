package store

import (
	"os"
	"path/filepath"
	"sort"
	"time"
)

// 缓存目录的清理：文件图标、预览图这类缓存按“路径 + 修改时间”存，文件改一次就多一份，
// 不清理会一直变大。用到一个缓存文件时把它的修改时间往后推（TouchCache），
// 清理时先删很久没用过的，再按总大小从最久没用的删起（PruneCache）。

// touchEvery 是两次推后修改时间的最短间隔：图标一次搜索就要读几十个，不必每次都写磁盘。
const touchEvery = 24 * time.Hour

// TouchCache 记下这个缓存文件刚被用过。
func TouchCache(path string) {
	info, err := os.Stat(path)
	if err != nil || time.Since(info.ModTime()) < touchEvery {
		return
	}
	now := time.Now()
	_ = os.Chtimes(path, now, now)
}

// PruneCache 清理缓存目录里的文件（不管子目录）：超过 maxAge 没用过的删掉；
// 剩下的总大小超过 maxBytes 时，从最久没用的删起。返回删掉的个数和腾出的字节数。
func PruneCache(dir string, maxAge time.Duration, maxBytes int64) (removed int, freed int64) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, 0
	}
	type file struct {
		path string
		size int64
		used time.Time
	}
	var files []file
	var total int64
	cutoff := time.Now().Add(-maxAge)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		f := file{filepath.Join(dir, e.Name()), info.Size(), info.ModTime()}
		if maxAge > 0 && f.used.Before(cutoff) {
			if os.Remove(f.path) == nil {
				removed++
				freed += f.size
			}
			continue
		}
		files = append(files, f)
		total += f.size
	}
	if maxBytes <= 0 || total <= maxBytes {
		return removed, freed
	}
	sort.Slice(files, func(i, j int) bool { return files[i].used.Before(files[j].used) })
	for _, f := range files {
		if total <= maxBytes {
			break
		}
		if os.Remove(f.path) == nil {
			removed++
			freed += f.size
			total -= f.size
		}
	}
	return removed, freed
}
