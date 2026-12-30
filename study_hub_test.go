package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"yojigen-pocket/internal/store"
	"yojigen-pocket/internal/translate"
)

func TestStudyHubFollowAndRelay(t *testing.T) {
	gate := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"第一段"}}]} `)
		if flusher != nil {
			flusher.Flush()
		}
		<-gate
		fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"第二段"}}]} `)
		fmt.Fprintln(w, `data: [DONE]`)
	}))
	defer srv.Close()

	ai := store.AIConfig{Providers: []store.AIProvider{{ID: "oa1", Name: "Ollama", Kind: "openai", BaseURL: srv.URL + "/v1", Model: "qwen3:1.7b", NoThink: true}}}
	cfg := store.DefaultConfig().Translate
	cfg.Study.Providers = []string{"oa1"}

	hub := newStudyHub()
	id := hub.start(ai, cfg, func(string) string { return "" }, translate.StudyRequest{Text: "hello", From: "en", To: "zh"})

	// 第一个订阅者在流式进行中离开（模拟主窗口分离销毁）。
	ctx1, cancel1 := context.WithCancel(context.Background())
	gotFirst := make(chan string, 2)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = hub.follow(ctx1, id, func(ev StudyStreamEvent) error {
			if strings.Contains(ev.Text, "第一段") {
				gotFirst <- ev.Text
			}
			return nil
		})
	}()
	select {
	case <-gotFirst:
	case <-time.After(3 * time.Second):
		t.Fatal("第一个订阅者未收到第一段")
	}
	cancel1()
	wg.Wait()

	// 第二个订阅者接力订阅，应立即拿到包含「第一段」的 snapshot，并继续收到「第二段」。
	var events []StudyStreamEvent
	followDone := make(chan error, 1)
	go func() {
		followDone <- hub.follow(context.Background(), id, func(ev StudyStreamEvent) error {
			events = append(events, ev)
			return nil
		})
	}()
	time.Sleep(40 * time.Millisecond)
	close(gate)
	if err := <-followDone; err != nil {
		t.Fatalf("第二个订阅者失败：%v", err)
	}
	if len(events) == 0 || events[0].Kind != "snapshot" || !strings.Contains(events[0].Text, "第一段") {
		t.Fatalf("接力首帧应为包含第一段的 snapshot，得到 %+v", events)
	}
	last := events[len(events)-1]
	if !last.Done || last.Text != "第一段第二段" || last.Error != "" {
		t.Fatalf("接力完成状态不对：%+v", last)
	}
}
