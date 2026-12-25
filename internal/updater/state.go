package updater

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"yojigen-pocket/internal/store"
)

// RuntimeState 保存自动检查与忽略状态，存放在 data/update-state.json（不进入 config.json）。
type RuntimeState struct {
	LastCheckAt       string `json:"lastCheckAt,omitempty"`
	SkippedVersion    string `json:"skippedVersion,omitempty"`
	NotifiedVersion   string `json:"notifiedVersion,omitempty"`
	CachedVersion     string `json:"cachedVersion,omitempty"`
	CachedNotes       string `json:"cachedNotes,omitempty"`
	CachedDate        string `json:"cachedDate,omitempty"`
	CachedReleaseURL  string `json:"cachedReleaseUrl,omitempty"`
	CachedArchiveSize int64  `json:"cachedArchiveSize,omitempty"`
	CachedDeltaSize   int64  `json:"cachedDeltaSize,omitempty"`
}

// LoadState 读取持久化的更新状态文件；不存在或损坏时返回零值结构。
func LoadState(path string) RuntimeState {
	raw, err := os.ReadFile(path)
	if err != nil {
		return RuntimeState{}
	}
	var st RuntimeState
	if err := json.Unmarshal(raw, &st); err != nil {
		return RuntimeState{}
	}
	return st
}

// SaveState 将更新运行态原子写入磁盘。
func SaveState(path string, st RuntimeState) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteFileAtomic(path, append(raw, '\n'))
}

// ClearStaleForVersion 在主程序升级后清理已过时的缓存版本、跳过记录与已通知记录。
// 返回 true 表示状态有变更。
func ClearStaleForVersion(st *RuntimeState, currentVersion string) bool {
	if st == nil || currentVersion == "" {
		return false
	}
	changed := false
	if st.CachedVersion != "" && CompareVersions(currentVersion, st.CachedVersion) >= 0 {
		st.CachedVersion = ""
		st.CachedNotes = ""
		st.CachedDate = ""
		st.CachedReleaseURL = ""
		st.CachedArchiveSize = 0
		st.CachedDeltaSize = 0
		changed = true
	}
	if st.SkippedVersion != "" && CompareVersions(currentVersion, st.SkippedVersion) >= 0 {
		st.SkippedVersion = ""
		changed = true
	}
	if st.NotifiedVersion != "" {
		notifiedVer := strings.TrimPrefix(st.NotifiedVersion, "ready:")
		if CompareVersions(currentVersion, notifiedVer) >= 0 {
			st.NotifiedVersion = ""
			changed = true
		}
	}
	return changed
}

// ClearCachedRelease 清除已缓存的远端可用版本摘要（例如切换更新通道或确认已是最新时）。
func ClearCachedRelease(st *RuntimeState) {
	if st == nil {
		return
	}
	st.CachedVersion = ""
	st.CachedNotes = ""
	st.CachedDate = ""
	st.CachedReleaseURL = ""
	st.CachedArchiveSize = 0
	st.CachedDeltaSize = 0
}

// NextCheckDelay 计算下一次后台自动检查更新的等待时长。
// 启动后首次尚未检查时，若已到周期或从未检查过则返回 initialDelay；
// 若上次检查失败，则最多在 min(interval, 1 小时) 后重试。
func NextCheckDelay(now, lastCheck, lastFail time.Time, interval, initialDelay time.Duration, hasCheckedSinceLaunch bool) time.Duration {
	if interval <= 0 {
		interval = 24 * time.Hour
	}
	if initialDelay <= 0 {
		initialDelay = 20 * time.Second
	}
	if lastCheck.After(now) {
		lastCheck = now
	}
	if lastFail.After(now) {
		lastFail = now
	}

	due := now
	if !lastCheck.IsZero() {
		due = lastCheck.Add(interval)
	} else if hasCheckedSinceLaunch && lastFail.IsZero() {
		due = now.Add(interval)
	}
	if !lastFail.IsZero() {
		retry := lastFail.Add(min(interval, time.Hour))
		if retry.After(due) {
			due = retry
		}
	}

	return max(due.Sub(now), initialDelay)
}
