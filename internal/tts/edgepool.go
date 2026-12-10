package tts

import (
	"context"
	"sync"
	"time"

	"github.com/coder/websocket"

	"yojigen-pocket/internal/store"
)

// Edge 语音合成一句话不到一秒，慢在建立连接：握手常常要三五秒。同一条连接可以接着合成很多段，
// 所以用完先留着；翻译页在用户可能要朗读之前，还会提前连好一条（Warm）。
//
// 闲置的连接过 30 秒左右就不能用了，发 ping 也留不住，而且服务器不一定会通知，所以到点就换。
const (
	edgeIdle    = 25 * time.Second // 闲置超过这么久的不再用
	edgeRenew   = 15 * time.Second // 预连接的闲置这么久就换一条新的，留出握手的时间
	edgeWarmFor = 2 * time.Minute  // 最后一次 Warm 之后保持多久
	edgeFirst   = 3 * time.Second  // 留着的连接这么久没有回应，就当作断了。正常不到半秒
)

type edgeConn struct {
	profile EdgeProfile
	conn    *websocket.Conn
	since   time.Time // 上一次用它的时间
}

type edgePool struct {
	mu      sync.Mutex
	idle    []edgeConn
	dialing chan struct{} // 正在预先连接；连好（或失败）后关闭
	keeping bool          // keep 在跑
	until   time.Time     // 保持到什么时候
}

var edgeConns edgePool

// popLocked 取一条还能用的连接，顺手关掉过期的和参数已经变了的。
func (e *edgePool) popLocked(p EdgeProfile) *websocket.Conn {
	e.dropLocked(p)
	if n := len(e.idle); n > 0 {
		c := e.idle[n-1].conn
		e.idle = e.idle[:n-1]
		return c
	}
	return nil
}

func (e *edgePool) dropLocked(p EdgeProfile) {
	fresh := e.idle[:0]
	for _, c := range e.idle {
		if c.profile == p && time.Since(c.since) < edgeIdle {
			fresh = append(fresh, c)
		} else {
			go c.conn.CloseNow()
		}
	}
	e.idle = fresh
}

// take 给出一条连接。reused 表示它是留着的，可能已经被服务器断开了。
func (e *edgePool) take(ctx context.Context, p EdgeProfile) (conn *websocket.Conn, reused bool, err error) {
	e.mu.Lock()
	conn, dialing := e.popLocked(p), e.dialing
	e.mu.Unlock()
	if conn == nil && dialing != nil {
		// 预连接已经在路上，等它比重新握手快。
		select {
		case <-dialing:
		case <-ctx.Done():
		}
		e.mu.Lock()
		conn = e.popLocked(p)
		e.mu.Unlock()
	}
	if conn != nil {
		return conn, true, nil
	}
	conn, err = p.open(ctx)
	return conn, false, err
}

// put 把用完的连接留给下一段。
func (e *edgePool) put(p EdgeProfile, conn *websocket.Conn) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.dropLocked(p)
	e.idle = append(e.idle, edgeConn{p, conn, time.Now()})
	if len(e.idle) > 2 {
		go e.idle[0].conn.CloseNow()
		e.idle = append(e.idle[:0], e.idle[1:]...)
	}
	time.AfterFunc(edgeIdle+time.Second, func() {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.dropLocked(p)
	})
}

// warm 在后台备好一条连接，并保持一段时间。
func (e *edgePool) warm(p EdgeProfile) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.until = time.Now().Add(edgeWarmFor)
	if !e.keeping {
		e.keeping = true
		go e.keep(p)
	}
}

func (e *edgePool) keep(p EdgeProfile) {
	for failed := 0; ; {
		e.mu.Lock()
		if time.Now().After(e.until) {
			e.keeping = false
			e.mu.Unlock()
			return
		}
		ready := false
		for _, c := range e.idle {
			ready = ready || (c.profile == p && time.Since(c.since) < edgeRenew)
		}
		if ready {
			e.mu.Unlock()
			time.Sleep(time.Second)
			continue
		}
		done := make(chan struct{})
		e.dialing = done
		e.mu.Unlock()

		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		conn, err := p.open(ctx)
		cancel()
		if err == nil {
			e.put(p, conn)
			failed = 0
		} else {
			failed++
		}
		e.mu.Lock()
		e.dialing = nil
		if failed > 1 {
			e.keeping = false // 连着两次连不上就算了，真正朗读时会再试并说明原因
		}
		e.mu.Unlock()
		close(done)
		if failed > 1 {
			return
		}
	}
}

// Warm 为接下来的朗读提前连好 Edge 语音。只建立连接，不发送任何文字；用的不是内置的 Edge 语音时什么都不做。
func Warm(cfg store.SpeechConfig, dataDir string) {
	if (cfg.Sentence != Edge && cfg.Sentence != "") || cfg.Edge.Mode == "command" {
		return
	}
	p, _ := LoadEdgeProfile(dataDir)
	edgeConns.warm(p)
}
