package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
)

// 日志。
//
// 所有运行事件先进内存里的环形缓冲，设置 → 日志的实时列表读的就是它，所以不保存到文件也能看到本次运行的日志。
// 打开「保存到日志文件」时同时追加到 logs/app.log，写满 2 MB 轮转成 app.log.1、app.log.2。
// 启动时把上次留下的文件尾部读回缓冲区最前面，重启之后也能接着看。
//
// 一行的格式：2026/12/09 10:00:00.123 [ERROR] [hotkey] 消息。消息有多行时，后面几行原样跟在下面。
// 标准库 log 包的输出也接到这里：消息开头写 [ERROR] / [WARN] / [DEBUG] 表示级别，再跟一个 [来源] 表示模块。

const (
	logRingSize  = 4000
	logFileLimit = 2 << 20
	logArchives  = 2
	logSeedBytes = 384 << 10 // 启动时从上次的日志文件读回这么多
	logStamp     = "2006/01/02 15:04:05.000"
	logStampOld  = "2006/01/02 15:04:05" // 旧版本写的时间没有毫秒
)

// 日志级别。
const (
	levelDebug = "debug"
	levelInfo  = "info"
	levelWarn  = "warn"
	levelError = "error"
)

// LogEntry 是一条日志。
type LogEntry struct {
	Seq     uint64 `json:"seq"`
	Time    int64  `json:"time"`   // Unix 毫秒；旧日志里读不出时间时为 0
	Level   string `json:"level"`  // debug | info | warn | error
	Source  string `json:"source"` // 模块，例如 app、hotkey、selection、ext:sql-toolkit、web:settings
	Message string `json:"message"`
	Prior   bool   `json:"prior,omitempty"` // 之前几次运行留下的（启动时从文件读回来的）
}

type appLogger struct {
	mu     sync.Mutex
	ring   []LogEntry
	seq    uint64
	epoch  uint64 // 清除或重新载入时加一，页面据此整个重新读
	file   *os.File
	path   string
	size   int64
	seeded bool
	debug  atomic.Bool
	echo   io.Writer // 同时输出到终端，开发时看得到

	limitMu sync.Mutex
	limits  map[string][]time.Time // 网页上报错误的限流
}

func newAppLogger(echo io.Writer) *appLogger {
	return &appLogger{echo: echo, epoch: uint64(time.Now().UnixNano())}
}

// appLog 是整个程序共用的日志。log 包的输出也接到它上面。
var appLog = newAppLogger(os.Stderr)

func init() {
	log.SetFlags(0)
	log.SetOutput(appLog)
}

func logDebug(source, format string, args ...any) { appLog.add(levelDebug, source, fmt.Sprintf(format, args...)) }
func logInfo(source, format string, args ...any)  { appLog.add(levelInfo, source, fmt.Sprintf(format, args...)) }
func logWarn(source, format string, args ...any)  { appLog.add(levelWarn, source, fmt.Sprintf(format, args...)) }
func logError(source, format string, args ...any) { appLog.add(levelError, source, fmt.Sprintf(format, args...)) }

// Write 接收 log 包的输出：每次调用是一条完整的消息。
func (l *appLogger) Write(p []byte) (int, error) {
	level, source, text := parseLogTags(strings.TrimRight(string(p), "\r\n"), "")
	l.add(level, source, text)
	return len(p), nil
}

var sourceTag = regexp.MustCompile(`^\[([\w.:\-]{1,40})\] `)

// parseLogTags 拆出消息开头的 [级别] 和 [来源]。没写级别的消息算 info，正文里有 panic 的算 error。
func parseLogTags(msg, source string) (level, src, text string) {
	level, src, text = "", source, msg
	for tag, lv := range map[string]string{"[ERROR] ": levelError, "[WARN] ": levelWarn, "[INFO] ": levelInfo, "[DEBUG] ": levelDebug} {
		if strings.HasPrefix(text, tag) {
			level, text = lv, text[len(tag):]
			break
		}
	}
	if m := sourceTag.FindStringSubmatch(text); m != nil {
		src, text = m[1], text[len(m[0]):]
	}
	if level == "" {
		level = levelInfo
		if strings.Contains(strings.ToLower(text), "panic") {
			level = levelError
		}
	}
	return level, src, text
}

func formatLogLine(e LogEntry) string {
	var b strings.Builder
	b.WriteString(time.UnixMilli(e.Time).Format(logStamp))
	b.WriteString(" [")
	b.WriteString(strings.ToUpper(e.Level))
	b.WriteString("] ")
	if e.Source != "" {
		b.WriteString("[")
		b.WriteString(e.Source)
		b.WriteString("] ")
	}
	b.WriteString(e.Message)
	b.WriteByte('\n')
	return b.String()
}

func (l *appLogger) add(level, source, text string) {
	if level == levelDebug && !l.debug.Load() {
		return
	}
	e := LogEntry{Time: time.Now().UnixMilli(), Level: level, Source: source, Message: text}
	line := formatLogLine(e)
	if l.echo != nil {
		_, _ = io.WriteString(l.echo, line)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.seq++
	e.Seq = l.seq
	l.ring = append(l.ring, e)
	if len(l.ring) >= logRingSize+logRingSize/8 {
		l.ring = append([]LogEntry(nil), l.ring[len(l.ring)-logRingSize:]...)
	}
	if l.file != nil {
		l.writeFile(line)
	}
}

func (l *appLogger) writeFile(line string) {
	if l.size > 0 && l.size+int64(len(line)) > logFileLimit {
		l.rotate()
		if l.file == nil {
			return
		}
	}
	n, _ := l.file.WriteString(line)
	l.size += int64(n)
}

// rotate 把写满的 app.log 改名成 app.log.1（旧的依次后移，最多留 logArchives 份），再开一个新的。
func (l *appLogger) rotate() {
	_ = l.file.Close()
	l.file = nil
	for i := logArchives; i > 1; i-- {
		_ = os.Rename(fmt.Sprintf("%s.%d", l.path, i-1), fmt.Sprintf("%s.%d", l.path, i))
	}
	_ = os.Rename(l.path, l.path+".1")
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return
	}
	l.file, l.size = f, 0
}

// configure 按设置打开或关闭写文件，以及是否记录调试信息。
func (l *appLogger) configure(path string, toFile, debug bool) {
	var notes []LogEntry
	note := func(level, text string) { notes = append(notes, LogEntry{Level: level, Message: text}) }

	wasDebug := l.debug.Swap(debug)
	l.mu.Lock()
	if toFile != (l.file != nil) || (toFile && path != l.path) {
		if l.file != nil {
			_ = l.file.Close()
			l.file = nil
		}
		if toFile {
			l.path = path
			var f *os.File
			err := os.MkdirAll(filepath.Dir(path), 0o755)
			if err == nil {
				f, err = os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			}
			if err != nil {
				note(levelError, "打开日志文件失败："+err.Error())
			} else {
				l.file = f
				if st, err := f.Stat(); err == nil {
					l.size = st.Size()
				}
				note(levelInfo, "日志开始保存到文件")
			}
		} else {
			note(levelInfo, "日志不再保存到文件，只保留在本次运行的列表里")
		}
	}
	l.mu.Unlock()
	if debug && !wasDebug {
		note(levelInfo, "开始记录详细日志")
	} else if !debug && wasDebug {
		note(levelInfo, "不再记录详细日志")
	}
	for _, n := range notes {
		l.add(n.Level, "log", n.Message)
	}
}

// seed 把上次留下的日志文件尾部读回缓冲区最前面。只做一次。
func (l *appLogger) seed(path string) {
	l.mu.Lock()
	if l.seeded {
		l.mu.Unlock()
		return
	}
	l.seeded = true
	l.mu.Unlock()

	var prior []LogEntry
	budget := int64(logSeedBytes)
	// 先读当前文件的尾部；不够再往前读一份旧文件。
	for _, p := range []string{path, path + ".1"} {
		if budget <= 0 {
			break
		}
		data, size := readTail(p, budget)
		if size < 0 {
			continue
		}
		prior = append(parseLogText(data), prior...)
		budget -= int64(len(data))
		if size > int64(len(data)) {
			break // 这份文件本身就没读完，更早的不要了
		}
	}
	if len(prior) == 0 {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(prior) > logRingSize/2 {
		prior = prior[len(prior)-logRingSize/2:]
	}
	merged := make([]LogEntry, 0, len(prior)+len(l.ring))
	for _, e := range prior {
		e.Prior = true
		merged = append(merged, e)
	}
	merged = append(merged, l.ring...)
	for i := range merged {
		merged[i].Seq = uint64(i + 1)
	}
	l.ring, l.seq = merged, uint64(len(merged))
	l.epoch++
}

// readTail 读文件最后 limit 字节，从第一个完整的行开始。文件不存在时 size 为 -1。
func readTail(path string, limit int64) (string, int64) {
	f, err := os.Open(path)
	if err != nil {
		return "", -1
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", -1
	}
	start := max(0, st.Size()-limit)
	b, err := io.ReadAll(io.NewSectionReader(f, start, st.Size()-start))
	if err != nil {
		return "", -1
	}
	if start > 0 {
		if i := strings.IndexByte(string(b), '\n'); i >= 0 {
			b = b[i+1:]
		}
	}
	return string(b), st.Size()
}

// parseLogText 把日志文件的内容拆成条目。不以时间开头的行接在上一条后面（多行消息、旧版本的错误详情）。
func parseLogText(text string) []LogEntry {
	var out []LogEntry
	sc := bufio.NewScanner(strings.NewReader(text))
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if t, rest, ok := splitStamp(line); ok {
			level, source, msg := parseLogTags(rest, "")
			if !strings.HasPrefix(rest, "[") && strings.Contains(strings.SplitN(msg, "：", 2)[0], "失败") {
				level = levelError // 旧版本写错误时不带级别
			}
			out = append(out, LogEntry{Time: t.UnixMilli(), Level: level, Source: source, Message: msg})
			continue
		}
		if len(out) == 0 {
			if line != "" {
				out = append(out, LogEntry{Level: levelInfo, Message: line})
			}
			continue
		}
		out[len(out)-1].Message += "\n" + line
	}
	return out
}

func splitStamp(line string) (time.Time, string, bool) {
	for _, layout := range []string{logStamp, logStampOld} {
		if len(line) > len(layout) && line[len(layout)] == ' ' {
			if t, err := time.ParseInLocation(layout, line[:len(layout)], time.Local); err == nil {
				return t, line[len(layout)+1:], true
			}
		}
	}
	return time.Time{}, "", false
}

// clear 清空缓冲区和日志文件（包括轮转出来的旧文件）。写文件的句柄保留，接着记录。
func (l *appLogger) clear(path string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ring = nil
	l.epoch++
	for i := 1; i <= logArchives; i++ {
		if err := os.Remove(fmt.Sprintf("%s.%d", path, i)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if err := os.Truncate(path, 0); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	l.size = 0
	return nil
}

// since 返回 after 之后的条目。cursor 不在这一轮（清除过、重新载入过，或者太旧已经被挤掉）时整个返回。
func (l *appLogger) since(epoch string, after uint64) (entries []LogEntry, current string, reset bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	current = strconv.FormatUint(l.epoch, 36)
	first := uint64(0)
	if len(l.ring) > 0 {
		first = l.ring[0].Seq
	}
	if epoch != current || after > l.seq || (first > 0 && after+1 < first) {
		return append([]LogEntry{}, l.ring...), current, true
	}
	i := sort.Search(len(l.ring), func(i int) bool { return l.ring[i].Seq > after })
	return append([]LogEntry{}, l.ring[i:]...), current, false
}

func (l *appLogger) snapshot() []LogEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]LogEntry{}, l.ring...)
}

// allow 给网页上报的错误限流：同一个来源一分钟最多 20 条，防止一个死循环把日志刷满。
func (l *appLogger) allow(source string) bool {
	l.limitMu.Lock()
	defer l.limitMu.Unlock()
	if l.limits == nil {
		l.limits = map[string][]time.Time{}
	}
	now := time.Now()
	kept := l.limits[source][:0]
	for _, t := range l.limits[source] {
		if now.Sub(t) < time.Minute {
			kept = append(kept, t)
		}
	}
	if len(kept) >= 20 {
		l.limits[source] = kept
		return false
	}
	l.limits[source] = append(kept, now)
	return true
}

// --- 应用里的接线 ---

func (a *App) logger() *appLogger {
	if a.log != nil {
		return a.log
	}
	return appLog
}

func (a *App) logPath() string { return filepath.Join(a.paths.Logs, "app.log") }

// configureLog 按设置决定日志写不写文件、记不记调试信息。启动和每次改设置时调用。
func (a *App) configureLog() {
	cfg := a.config.Get()
	l := a.logger()
	l.seed(a.logPath())
	l.configure(a.logPath(), cfg.DiagnosticLogging, cfg.DebugLogging)
}

// LogFeed 是日志页每次轮询拿到的内容。
type LogFeed struct {
	Epoch     string     `json:"epoch"`
	Reset     bool       `json:"reset"` // 为真时 Entries 是全部内容，页面要整个替换
	Entries   []LogEntry `json:"entries"`
	Recording bool       `json:"recording"` // 正在保存到文件
	Debug     bool       `json:"debug"`
	FileSize  int64      `json:"fileSize"` // 日志文件（含轮转出的旧文件）一共多大
	Path      string     `json:"path"`
}

// LogFeed 返回 after 之后的新日志。epoch 是上次拿到的那一轮，第一次传空字符串。
func (s *Settings) LogFeed(epoch string, after uint64) LogFeed {
	l := s.a.logger()
	entries, current, reset := l.since(epoch, after)
	feed := LogFeed{Epoch: current, Reset: reset, Entries: entries, Debug: l.debug.Load(), Path: s.a.logPath()}
	l.mu.Lock()
	feed.Recording = l.file != nil
	l.mu.Unlock()
	for i := 0; i <= logArchives; i++ {
		p := s.a.logPath()
		if i > 0 {
			p = fmt.Sprintf("%s.%d", p, i)
		}
		if st, err := os.Stat(p); err == nil {
			feed.FileSize += st.Size()
		}
	}
	return feed
}

// LogFilter 是日志页当前的筛选条件，导出时用。
type LogFilter struct {
	Level  string `json:"level"`  // 空为全部
	Source string `json:"source"` // 空为全部
	Query  string `json:"query"`  // 在消息和来源里找，不分大小写
}

func (f LogFilter) match(e LogEntry) bool {
	if f.Level != "" && e.Level != f.Level {
		return false
	}
	if f.Source != "" && e.Source != f.Source {
		return false
	}
	if q := strings.ToLower(strings.TrimSpace(f.Query)); q != "" {
		return strings.Contains(strings.ToLower(e.Message), q) || strings.Contains(strings.ToLower(e.Source), q)
	}
	return true
}

// ExportLog 把日志列表里符合筛选条件的条目导出成文本文件。
func (s *Settings) ExportLog(f LogFilter) (bool, error) {
	dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{Parent: s.a.settings, Title: "导出日志", DefaultPath: "pocket-" + time.Now().Format("20060102-150405") + ".log"})
	if err != nil || dest == "" {
		return false, err
	}
	var b strings.Builder
	for _, e := range s.a.logger().snapshot() {
		if f.match(e) {
			b.WriteString(formatLogLine(e))
		}
	}
	if err := os.WriteFile(dest, []byte(b.String()), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// ClearLogs 清空日志：列表、日志文件和轮转出的旧文件。
func (s *Settings) ClearLogs() error {
	if err := s.a.logger().clear(s.a.logPath()); err != nil {
		return err
	}
	s.a.logger().add(levelInfo, "log", "日志已清空")
	return nil
}

// ReportPageError 记下网页里没被处理的错误（脚本异常、被拒绝的 Promise）。page 是哪个窗口。
func (s *Settings) ReportPageError(page, message string) {
	source := "web:" + strings.Map(func(r rune) rune {
		if r == ' ' || r == '[' || r == ']' {
			return -1
		}
		return r
	}, page)
	if len(source) > 40 {
		source = source[:40]
	}
	if len(message) > 4000 {
		message = message[:4000] + "…"
	}
	if s.a.logger().allow(source) {
		s.a.logger().add(levelError, source, message)
	}
}
