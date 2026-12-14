package main

import (
	"context"
	"path/filepath"
	"time"

	"yojigen-pocket/internal/providers"
	"yojigen-pocket/internal/store"
)

// cacheLimits 是会一直变多的缓存的上限。文件图标一个几 KB，搜索结果里出现过的文件各有一份；
// 高级搜索的预览图一张几百 KB。都是按“路径 + 修改时间”存的，删了下次用到时重新生成。
var cacheLimits = []struct {
	dir      string
	maxAge   time.Duration // 这么久没用过就删
	maxBytes int64         // 总大小超过时从最久没用的删起
}{
	{"icons", 30 * 24 * time.Hour, 20 << 20},
	{"thumbs", 14 * 24 * time.Hour, 100 << 20},
}

// pruneCachesLoop 启动一会儿之后清理一次缓存，之后每天一次。
func (a *App) pruneCachesLoop(ctx context.Context) {
	timer := time.NewTimer(2 * time.Minute)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		a.pruneCaches()
		timer.Reset(24 * time.Hour)
	}
}

func (a *App) pruneCaches() {
	for _, c := range cacheLimits {
		if n, freed := store.PruneCache(filepath.Join(a.paths.Cache, c.dir), c.maxAge, c.maxBytes); n > 0 {
			logInfo("cache", "清理了 %s 里 %d 个缓存文件，腾出 %s", c.dir, n, providers.HumanSize(freed))
		}
	}
}
