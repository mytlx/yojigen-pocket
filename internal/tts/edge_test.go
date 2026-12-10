package tts

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeEdge 是假的 Edge 语音服务。每条连接最多回答 turns 段，再收到请求就直接断开。
func fakeEdge(t *testing.T, turns int, handshake time.Duration) (EdgeProfile, *atomic.Int32) {
	t.Helper()
	var dials atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dials.Add(1)
		time.Sleep(handshake)
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer c.CloseNow()
		configured := false
		for n := 0; ; {
			_, data, err := c.Read(context.Background())
			if err != nil {
				return
			}
			if bytes.Contains(data, []byte("Path:speech.config")) {
				if configured {
					t.Error("一条连接只该说一次格式")
				}
				configured = true
				continue
			}
			if n++; n > turns || !configured {
				return
			}
			_ = c.Write(context.Background(), websocket.MessageText, []byte("Path:turn.start\r\n\r\n{}"))
			head := "Path:audio\r\n"
			_ = c.Write(context.Background(), websocket.MessageBinary, append([]byte{0, byte(len(head))}, head+"AUDIO"...))
			_ = c.Write(context.Background(), websocket.MessageText, []byte("Path:turn.end\r\n\r\n{}"))
		}
	}))
	t.Cleanup(srv.Close)
	client := HTTPClient
	HTTPClient = srv.Client()
	p := DefaultEdgeProfile()
	p.Endpoint = "ws" + strings.TrimPrefix(srv.URL, "http")
	t.Cleanup(func() {
		HTTPClient = client
		edgeConns.mu.Lock()
		defer edgeConns.mu.Unlock()
		edgeConns.dropLocked(EdgeProfile{})
		edgeConns.until = time.Time{}
	})
	return p, &dials
}

func say(t *testing.T, p EdgeProfile) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel() // 上一段的 ctx 结束了，连接也要还能用
	if data, err := p.synthesize(ctx, "Hello.", "en-US-AvaNeural", 0); err != nil || string(data) != "AUDIO" {
		t.Fatalf("%q %v", data, err)
	}
}

// 握手很慢，几段话要共用一条连接。
func TestEdgeReuse(t *testing.T) {
	p, dials := fakeEdge(t, 100, 0)
	for range 4 {
		say(t, p)
	}
	if n := dials.Load(); n != 1 {
		t.Errorf("四段应当只握手一次，握了 %d 次", n)
	}
}

// 留着的连接被服务器断开了：换一条新的重来，不报错。
func TestEdgeReconnect(t *testing.T) {
	p, dials := fakeEdge(t, 1, 0)
	for range 3 {
		say(t, p)
	}
	if n := dials.Load(); n != 3 {
		t.Errorf("每条连接只能用一次，应当握手 3 次，握了 %d 次", n)
	}
}

// 提前连接：马上就点了朗读，等在路上的那条，不另外再连。
func TestEdgeWarm(t *testing.T) {
	p, dials := fakeEdge(t, 100, 150*time.Millisecond)
	edgeConns.warm(p)
	edgeConns.warm(p)
	for dials.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	say(t, p)
	start := time.Now()
	say(t, p)
	if took := time.Since(start); took > 100*time.Millisecond {
		t.Errorf("已经连好了，不该再等握手：%v", took)
	}
	if n := dials.Load(); n != 1 {
		t.Errorf("握手了 %d 次", n)
	}
}

// 连接已经死了、服务器又没有通知：不能一直等下去。
func TestEdgeSilentConn(t *testing.T) {
	p, dials := fakeEdge(t, 100, 0)
	silent := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true}); err == nil {
			for err == nil {
				_, _, err = c.Read(context.Background())
			}
		}
	}))
	defer silent.Close()
	dead := p
	dead.Endpoint = "ws" + strings.TrimPrefix(silent.URL, "http")
	conn, err := dead.open(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	edgeConns.put(p, conn)
	say(t, p)
	if n := dials.Load(); n != 1 {
		t.Errorf("应当换一条新的连接：%d", n)
	}
}

func TestSplitQuick(t *testing.T) {
	long := "When the rain finally stopped in the late afternoon, we walked down to the river. " + strings.Repeat("It was quiet there. ", 30)
	quick := Split(long, 420, true)
	if quick[0] != "When the rain finally stopped in the late afternoon," {
		t.Errorf("第一段应当在靠前的标点处切开：%q", quick[0])
	}
	if got := strings.Join(strings.Fields(strings.Join(quick, " ")), " "); got != strings.TrimSpace(long) {
		t.Errorf("切开之后内容不能变：%q", got)
	}
	if list := Split(long, 420, false); len(list[0]) < 200 {
		t.Errorf("边合成边出声的引擎不用切短：%q", list[0])
	}
	for _, s := range []string{"短句，不切。", "Version 1.2.3 is out.", strings.Repeat("没有标点的一长串文字", 40)} {
		if list := Split(s, 2000, true); len(list) != 1 || list[0] != s {
			t.Errorf("%q 不该切开：%q", s, list)
		}
	}
}
