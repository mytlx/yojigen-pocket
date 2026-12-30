package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sync"
	"time"

	"yojigen-pocket/internal/store"
	"yojigen-pocket/internal/translate"
)

// StudyStreamEvent 是后台 AI 精读任务的流式事件，分离窗口后可按 studyId 接力订阅。
type StudyStreamEvent struct {
	Kind  string `json:"kind"` // snapshot | delta | done
	Text  string `json:"text,omitempty"`
	Model string `json:"model,omitempty"`
	Done  bool   `json:"done,omitempty"`
	Error string `json:"error,omitempty"`
}

type studyJob struct {
	mu     sync.Mutex
	id     string
	text   string
	model  string
	done   bool
	errMsg string
	cancel context.CancelFunc
	subs   map[chan StudyStreamEvent]struct{}
}

func (j *studyJob) broadcastLocked(ev StudyStreamEvent) {
	for ch := range j.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

type studyHub struct {
	mu    sync.Mutex
	jobs  map[string]*studyJob
	order []string
}

const maxStudyJobs = 16

func newStudyHub() *studyHub {
	return &studyHub{jobs: map[string]*studyJob{}}
}

func newStudyID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (h *studyHub) start(ai store.AIConfig, cfg store.TranslateConfig, keys translate.Keys, req translate.StudyRequest) string {
	id := newStudyID()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	job := &studyJob{
		id:     id,
		cancel: cancel,
		subs:   map[chan StudyStreamEvent]struct{}{},
	}
	h.mu.Lock()
	h.jobs[id] = job
	h.order = append(h.order, id)
	for len(h.order) > maxStudyJobs {
		old := h.order[0]
		h.order = h.order[1:]
		if j := h.jobs[old]; j != nil {
			j.mu.Lock()
			stillRunning := !j.done
			j.mu.Unlock()
			if stillRunning {
				// 保留仍在运行中的任务，避免误杀
				h.order = append(h.order, old)
				break
			}
			delete(h.jobs, old)
		}
	}
	h.mu.Unlock()

	go func() {
		defer cancel()
		model, err := translate.Study(ctx, ai, cfg, keys, req, func(delta string) {
			if delta == "" {
				return
			}
			job.mu.Lock()
			job.text += delta
			job.broadcastLocked(StudyStreamEvent{Kind: "delta", Text: delta})
			job.mu.Unlock()
		})
		job.mu.Lock()
		job.model = model
		job.done = true
		if err != nil {
			job.errMsg = err.Error()
		}
		ev := StudyStreamEvent{Kind: "done", Text: job.text, Model: job.model, Done: true, Error: job.errMsg}
		job.broadcastLocked(ev)
		for ch := range job.subs {
			close(ch)
			delete(job.subs, ch)
		}
		job.mu.Unlock()
	}()
	return id
}

func (h *studyHub) follow(ctx context.Context, id string, send func(StudyStreamEvent) error) error {
	h.mu.Lock()
	job := h.jobs[id]
	h.mu.Unlock()
	if job == nil {
		return errors.New("精读任务不存在或已过期，请重新点击精读")
	}

	ch := make(chan StudyStreamEvent, 128)
	job.mu.Lock()
	snap := StudyStreamEvent{Kind: "snapshot", Text: job.text, Model: job.model, Done: job.done, Error: job.errMsg}
	if !job.done {
		job.subs[ch] = struct{}{}
	}
	job.mu.Unlock()

	if err := send(snap); err != nil {
		h.unsub(job, ch)
		return err
	}
	if snap.Done {
		return nil
	}

	defer h.unsub(job, ch)
	for {
		select {
		case <-ctx.Done():
			// 仅退订，不取消后台任务，方便分离窗口接力订阅。
			return nil
		case ev, ok := <-ch:
			if !ok {
				return nil
			}
			if err := send(ev); err != nil {
				return err
			}
			if ev.Done {
				return nil
			}
		}
	}
}

func (h *studyHub) unsub(job *studyJob, ch chan StudyStreamEvent) {
	job.mu.Lock()
	if _, ok := job.subs[ch]; ok {
		delete(job.subs, ch)
		close(ch)
	}
	job.mu.Unlock()
}

func (h *studyHub) cancel(id string) {
	if id == "" {
		return
	}
	h.mu.Lock()
	job := h.jobs[id]
	h.mu.Unlock()
	if job != nil && job.cancel != nil {
		job.cancel()
	}
}
