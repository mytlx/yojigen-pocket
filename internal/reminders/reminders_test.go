package reminders

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func setup(t *testing.T, dir string, c *clock) (*Scheduler, *[]string, *bool) {
	t.Helper()
	var got []string
	active := true
	s := &Scheduler{Dir: dir, Now: c.now, Active: func(string) bool { return active }, Fire: func(p string, due []Reminder) {
		for _, r := range due {
			got = append(got, p+":"+r.ID)
		}
	}}
	s.Start()
	t.Cleanup(s.Stop)
	return s, &got, &active
}

func TestSchedule(t *testing.T) {
	c := &clock{t: time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)}
	dir := t.TempDir()
	s, got, active := setup(t, dir, c)
	at := func(d time.Duration) int64 { return c.now().Add(d).UnixMilli() }
	err := s.Set("todo", []Reminder{
		{ID: "b", At: at(2 * time.Hour), Title: "B"},
		{ID: "past", At: at(-time.Minute), Title: "过去的"},
		{ID: "a", At: at(time.Hour), Title: "A"},
		{ID: "c", At: at(200 * time.Hour), Title: "C"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if p := s.Pending("todo"); len(p) != 3 || p[0].ID != "a" {
		t.Fatalf("Pending = %+v", p)
	}
	s.Check()
	if len(*got) != 0 {
		t.Fatalf("没到点就发了：%v", *got)
	}
	c.add(time.Hour)
	s.Check()
	s.Check()
	if len(*got) != 1 || (*got)[0] != "todo:a" {
		t.Fatalf("到点后应该只发一次 a：%v", *got)
	}
	// 停用期间留着，启用后补发。
	*active = false
	c.add(2 * time.Hour)
	s.Check()
	if len(*got) != 1 {
		t.Fatalf("停用时不该发：%v", *got)
	}
	*active = true
	s.Check()
	if len(*got) != 2 || (*got)[1] != "todo:b" {
		t.Fatalf("启用后应该补发 b：%v", *got)
	}
	s.Stop()

	// 重新启动：太久以前的不补。
	c.add(400 * time.Hour)
	s2, got2, _ := setup(t, dir, c)
	if len(*got2) != 0 || len(s2.Pending("todo")) != 0 {
		t.Fatalf("过期太久的不该补发：%v", *got2)
	}
	if _, err := os.Stat(filepath.Join(dir, "todo"+suffix)); !os.IsNotExist(err) {
		t.Fatalf("没有提醒时不留文件：%v", err)
	}
}

func TestRestartCatchUp(t *testing.T) {
	c := &clock{t: time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)}
	dir := t.TempDir()
	s, _, _ := setup(t, dir, c)
	if err := s.Set("todo", []Reminder{{ID: "a", At: c.now().Add(time.Hour).UnixMilli(), Title: "A"}}); err != nil {
		t.Fatal(err)
	}
	s.Stop()
	c.add(5 * time.Hour)
	_, got, _ := setup(t, dir, c)
	if len(*got) != 1 {
		t.Fatalf("退出期间错过的应该补发：%v", *got)
	}
}

func TestSetKeepsDue(t *testing.T) {
	c := &clock{t: time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)}
	s, got, _ := setup(t, t.TempDir(), c)
	_ = s.Set("todo", []Reminder{{ID: "a", At: c.now().Add(time.Minute).UnixMilli(), Title: "A"}})
	c.add(2 * time.Minute)
	// 刚到点、还没发的时候页面保存了一次，里面已经没有它。
	if err := s.Set("todo", nil); err != nil {
		t.Fatal(err)
	}
	if len(*got) != 1 {
		t.Fatalf("到点的提醒被顶掉了：%v", *got)
	}
}

func TestSetRejects(t *testing.T) {
	c := &clock{t: time.Now()}
	s, _, _ := setup(t, t.TempDir(), c)
	at := c.now().Add(time.Hour).UnixMilli()
	for _, list := range [][]Reminder{
		{{At: at, Title: "没有 id"}},
		{{ID: "a", At: at}},
		{{ID: "a", At: at, Title: "x"}, {ID: "a", At: at, Title: "y"}},
	} {
		if s.Set("todo", list) == nil {
			t.Fatalf("应该拒绝：%+v", list)
		}
	}
}
