package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"yojigen-pocket/internal/platform"
	"yojigen-pocket/internal/providers"
)

// 扩展自带的后端程序。宿主把它拉起来，通过标准输入输出说话，一行一条 JSON：
//
//	宿主 → 程序   {"id": 1, "method": "search", "params": ["关键词"]}
//	程序 → 宿主   {"id": 1, "result": ...}   或   {"id": 1, "error": "出了什么问题"}
//	程序 → 宿主   {"event": "progress", "data": ...}     （不带 id：主动推给页面的消息）
//
// 两种生命周期：oneshot 每次调用起一个进程，答完就退，平时不占任何资源；
// on-demand 第一次调用时拉起，之后留着接着用，闲置一阵（默认 5 分钟）自动关掉。
// 扩展被停用、卸载或应用退出时，进程一定会被结束。

type rpcReply struct {
	ID     int64           `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
	Event  string          `json:"event"`
	Data   json.RawMessage `json:"data"`
}

type backendStart struct {
	done chan struct{}
	proc *backendProc
	err  error
}

type backendProc struct {
	id      string
	onEvent func(name string, data json.RawMessage)

	writeMu sync.Mutex
	mu      sync.Mutex
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	seq     int64
	pending map[int64]chan rpcReply
	idle    *time.Timer
	inFlight int
	cancel  context.CancelFunc
	exited  chan struct{}
	dead    bool
}

// backendCommand 找出这个系统上的启动命令。优先按 GOOS/GOARCH 查找，再按 GOOS，最后回退到 command。
// 第一个词在扩展目录里有就用那个文件，否则当成 PATH 里的程序。
func backendCommand(dir string, b *providers.BackendDef) ([]string, error) {
	cmd := b.Commands[runtime.GOOS+"/"+runtime.GOARCH]
	if len(cmd) == 0 {
		cmd = b.Commands[runtime.GOOS]
	}
	if len(cmd) == 0 {
		cmd = b.Command
	}
	if len(cmd) == 0 {
		return nil, fmt.Errorf("这个扩展没有提供 %s/%s 上的后端程序", runtime.GOOS, runtime.GOARCH)
	}
	out := append([]string{}, cmd...)
	local := filepath.Join(dir, filepath.FromSlash(out[0]))
	if rel, err := filepath.Rel(dir, local); err == nil && !strings.HasPrefix(rel, "..") {
		if info, err := os.Stat(local); err == nil && !info.IsDir() {
			out[0] = local
			return out, nil
		}
	}
	p, err := exec.LookPath(out[0])
	if err != nil {
		return nil, fmt.Errorf("找不到后端程序「%s」", out[0])
	}
	out[0] = p
	return out, nil
}

func (h *pluginHost) spawn(id, dir string, b *providers.BackendDef) (*backendProc, error) {
	args, err := backendCommand(dir, b)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := platform.Command(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	data := filepath.Join(h.a.paths.Data, "plugins", id+"-files")
	_ = os.MkdirAll(data, 0o755)
	cmd.Env = append(os.Environ(), "POCKET_PLUGIN_ID="+id, "POCKET_PLUGIN_DIR="+dir, "POCKET_DATA_DIR="+data)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("后端程序启动失败：%v", err)
	}
	logInfo("ext:"+id, "后端程序已启动（进程 %d）", cmd.Process.Pid)
	p := &backendProc{
		id:      id,
		cmd:     cmd,
		stdin:   stdin,
		pending: map[int64]chan rpcReply{},
		cancel:  cancel,
		exited:  make(chan struct{}),
	}
	p.onEvent = func(name string, payload json.RawMessage) {
		PluginEvent.Broadcast(PluginEventData{Plugin: id, Name: "backend", Data: map[string]any{"event": name, "data": payload}})
	}
	go func() {
		sc := bufio.NewScanner(stderr)
		for sc.Scan() {
			// 扩展后端写到 stderr 的每一行记成日志，行首可以自己写 [ERROR] / [WARN] / [DEBUG]。
			level, _, text := parseLogTags(sc.Text(), "")
			appLog.add(level, "ext:"+id, text)
		}
	}()
	go func() {
		defer close(p.exited)
		sc := bufio.NewScanner(stdout)
		sc.Buffer(make([]byte, 64<<10), 32<<20)
		for sc.Scan() {
			var r rpcReply
			if json.Unmarshal(sc.Bytes(), &r) != nil {
				continue // 不是协议里的行（调试输出之类）：忽略
			}
			if r.Event != "" {
				p.onEvent(r.Event, r.Data)
				continue
			}
			p.mu.Lock()
			ch := p.pending[r.ID]
			delete(p.pending, r.ID)
			p.mu.Unlock()
			if ch != nil {
				ch <- r
			}
		}
		// 仅此处唯一调用 cmd.Wait，避免与 stop() 并发 Wait 导致竞态。
		if err := cmd.Wait(); err != nil && ctx.Err() == nil {
			logWarn("ext:"+id, "后端程序意外退出：%v", err)
		} else {
			logDebug("ext:"+id, "后端程序已退出")
		}
		p.mu.Lock()
		p.dead = true
		if p.idle != nil {
			p.idle.Stop()
			p.idle = nil
		}
		for reqID, ch := range p.pending {
			ch <- rpcReply{ID: reqID, Error: "后端程序退出了"}
			delete(p.pending, reqID)
		}
		p.mu.Unlock()
		cancel()
	}()
	return p, nil
}

func (p *backendProc) stop() {
	p.mu.Lock()
	if p.idle != nil {
		p.idle.Stop()
		p.idle = nil
	}
	stdin := p.stdin
	p.mu.Unlock()
	// 先关输入给子进程优雅收尾的机会；加写锁确保不与正在进行的 Write 竞态。
	p.writeMu.Lock()
	_ = stdin.Close()
	p.writeMu.Unlock()
	select {
	case <-p.exited:
		return
	case <-time.After(800 * time.Millisecond):
	}
	p.cancel()
	select {
	case <-p.exited:
	case <-time.After(800 * time.Millisecond):
	}
}

func (p *backendProc) call(ctx context.Context, method string, params []any) (json.RawMessage, error) {
	if params == nil {
		params = []any{}
	}
	p.mu.Lock()
	if p.dead {
		p.mu.Unlock()
		return nil, errors.New("后端程序退出了")
	}
	p.seq++
	id := p.seq
	ch := make(chan rpcReply, 1)
	p.pending[id] = ch
	p.mu.Unlock()

	line, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err == nil {
		p.writeMu.Lock()
		_, err = p.stdin.Write(append(line, '\n'))
		p.writeMu.Unlock()
	}
	if err != nil {
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
		return nil, fmt.Errorf("没能把请求交给后端程序：%v", err)
	}
	select {
	case r := <-ch:
		if r.Error != "" {
			return nil, errors.New(r.Error)
		}
		return r.Result, nil
	case <-ctx.Done():
		p.mu.Lock()
		delete(p.pending, id)
		p.mu.Unlock()
		return nil, errors.New("后端程序没有在规定时间内回答")
	}
}

// getOrSpawnOnDemand 串行化同一个扩展的按需启动，避免并发冷启动重复拉起多个进程。
func (h *pluginHost) getOrSpawnOnDemand(ctx context.Context, id, dir string, b *providers.BackendDef) (*backendProc, error) {
	for {
		h.mu.Lock()
		if p := h.backs[id]; p != nil {
			p.mu.Lock()
			dead := p.dead
			p.mu.Unlock()
			if !dead {
				h.mu.Unlock()
				return p, nil
			}
			delete(h.backs, id)
		}
		if st := h.backStarts[id]; st != nil {
			h.mu.Unlock()
			select {
			case <-st.done:
				if st.err != nil {
					return nil, st.err
				}
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		if h.backStarts == nil {
			h.backStarts = map[string]*backendStart{}
		}
		st := &backendStart{done: make(chan struct{})}
		h.backStarts[id] = st
		h.mu.Unlock()

		p, err := h.spawn(id, dir, b)
		h.mu.Lock()
		if err == nil {
			if old := h.backs[id]; old != nil && old != p {
				go old.stop()
			}
			h.backs[id] = p
		}
		st.proc, st.err = p, err
		delete(h.backStarts, id)
		close(st.done)
		h.mu.Unlock()
		return p, err
	}
}

// backendCall 调扩展的后端程序。
func (h *pluginHost) backendCall(ctx context.Context, id, dir string, m providers.Manifest, method string, params []any) (any, error) {
	return h.backendCallWithTimeout(ctx, id, dir, m, method, params, 2*time.Minute)
}

// backendSearch 供主搜索框实时查询扩展后端（短超时 3s）。
func (h *pluginHost) backendSearch(ctx context.Context, id, method string, params []any) (any, error) {
	m, dir, ok := h.a.plugins.ManifestOf(id)
	if !ok {
		return nil, errors.New("扩展已停用或卸载")
	}
	return h.backendCallWithTimeout(ctx, id, dir, m, method, params, 3*time.Second)
}

// backendAction 供主搜索框执行扩展后端自定义动作（超时 30s）。
func (h *pluginHost) backendAction(ctx context.Context, id, method string, params []any) (any, error) {
	m, dir, ok := h.a.plugins.ManifestOf(id)
	if !ok {
		return nil, errors.New("扩展已停用或卸载")
	}
	return h.backendCallWithTimeout(ctx, id, dir, m, method, params, 30*time.Second)
}

func (h *pluginHost) backendCallWithTimeout(ctx context.Context, id, dir string, m providers.Manifest, method string, params []any, timeout time.Duration) (any, error) {
	b := m.Backend
	if b == nil {
		return nil, errors.New("这个扩展没有后端程序")
	}
	if method == "" {
		return nil, errors.New("没有指定要调用的方法")
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if b.Mode == "oneshot" {
		p, err := h.spawn(id, dir, b)
		if err != nil {
			return nil, err
		}
		defer p.stop()
		raw, err := p.call(ctx, method, params)
		if err != nil {
			return nil, err
		}
		return decodeResult(raw)
	}

	p, err := h.getOrSpawnOnDemand(ctx, id, dir, b)
	if err != nil {
		return nil, err
	}
	idle := time.Duration(b.Idle) * time.Second
	if idle <= 0 {
		idle = 5 * time.Minute
	}
	// 请求执行期间暂停空闲倒计时，防止长耗时 RPC 在途被误杀。
	p.mu.Lock()
	p.inFlight++
	if p.idle != nil {
		p.idle.Stop()
		p.idle = nil
	}
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		p.inFlight--
		if p.inFlight == 0 && !p.dead {
			proc := p
			p.idle = time.AfterFunc(idle, func() {
				h.mu.Lock()
				if h.backs[id] == proc {
					delete(h.backs, id)
				}
				h.mu.Unlock()
				proc.stop()
			})
		}
		p.mu.Unlock()
	}()
	raw, err := p.call(ctx, method, params)
	if err != nil {
		return nil, err
	}
	return decodeResult(raw)
}

func decodeResult(raw json.RawMessage) (any, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, errors.New("后端程序返回的不是合法的 JSON")
	}
	return v, nil
}

// backendRunning 报告一个扩展的后端进程是不是正开着（测试和道具库用）。
func (h *pluginHost) backendRunning(id string) bool {
	h.mu.Lock()
	p := h.backs[id]
	h.mu.Unlock()
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return !p.dead
}
