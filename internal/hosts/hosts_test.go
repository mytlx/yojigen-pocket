package hosts

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const original = "##\n# Host Database\n##\n127.0.0.1\tlocalhost\n::1 localhost\n10.9.9.9 old.example.com\n"

// fakeElevated 代替系统的授权框：记下次数，去掉只读再写。
type fakeElevated struct {
	writes int
	err    error
}

func (f *fakeElevated) Write(path, src, want, old string) error {
	f.writes++
	if f.err != nil {
		return f.err
	}
	next, err := os.ReadFile(src)
	if err != nil || sum(next) != want {
		return fmt.Errorf("临时文件不对：%v", err)
	}
	if cur, _ := os.ReadFile(path); sum(cur) != old {
		return ErrChanged
	}
	_ = os.Chmod(path, 0o644)
	defer os.Chmod(path, 0o444)
	return writeInPlace(path, next)
}

func (f *fakeElevated) Grant(path string, allow bool) error {
	if allow {
		return os.Chmod(path, 0o644)
	}
	return os.Chmod(path, 0o444)
}

func setup(t *testing.T, content string) (*Manager, *fakeElevated) {
	t.Helper()
	m := New(t.TempDir())
	e := &fakeElevated{}
	m.Path, m.Elevated, m.Flush = filepath.Join(t.TempDir(), "hosts"), e, func() {}
	if err := os.WriteFile(m.Path, []byte(content), 0o444); err != nil {
		t.Fatal(err)
	}
	return m, e
}

func add(t *testing.T, m *Manager, s Scheme, on bool) string {
	t.Helper()
	id, err := m.SaveScheme(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Toggle(id, on); err != nil {
		t.Fatal(err)
	}
	return id
}

func file(t *testing.T, m *Manager) string {
	t.Helper()
	raw, err := os.ReadFile(m.Path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestApplyKeepsTheRest(t *testing.T) {
	for name, content := range map[string]string{
		"普通": original, "没有结尾换行": strings.TrimSpace(original), "CRLF": strings.ReplaceAll(original, "\n", "\r\n"),
		"空文件": "", "GBK 注释": "# \xd6\xd0\xce\xc4\r\n127.0.0.1 localhost\r\n", "带 BOM": "\xef\xbb\xbf" + original,
		"只有开头的标记": original + markStart + "\n1.1.1.1 mine.example.com\n", "只有结尾的标记": markEnd + "\n" + original,
	} {
		m, e := setup(t, content)
		a := add(t, m, Scheme{Name: "开发", Content: "10.0.0.1 a.example.com\n"}, true)
		b := add(t, m, Scheme{Name: "公共", Content: "10.0.0.2 b.example.com # 说明\r\n\r\n# 注释"}, true)
		if !m.State().Dirty {
			t.Errorf("%s：勾选之后应当有待应用的改动", name)
		}
		if err := m.Apply(); err != nil {
			t.Fatalf("%s：%v", name, err)
		}
		got := file(t, m)
		for _, want := range []string{"10.0.0.1 a.example.com", "10.0.0.2 b.example.com # 说明"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s：缺少 %q：\n%s", name, want, got)
			}
		}
		if strings.Contains(content, "\r\n") && strings.Count(got, "\n") != strings.Count(got, "\r\n") {
			t.Errorf("%s：换行要和原文件一致", name)
		}
		if m.State().Dirty {
			t.Errorf("%s：应用之后不应当还有改动", name)
		}
		if err := m.Apply(); err != nil || e.writes != 1 {
			t.Errorf("%s：没有变化时不应当再要授权（%d 次）", name, e.writes)
		}
		_ = m.Toggle(a, false)
		_ = m.Apply()
		if got := file(t, m); strings.Contains(got, "a.example.com") || !strings.Contains(got, "b.example.com") {
			t.Errorf("%s：关掉一套不能影响另一套：\n%s", name, got)
		}
		_ = m.Toggle(b, false)
		if err := m.Apply(); err != nil || file(t, m) != content {
			t.Errorf("%s：全部关掉之后要和原来一模一样：%v\n%q", name, err, file(t, m))
		}
	}
}

func TestConflictsAndInvalidLines(t *testing.T) {
	m, _ := setup(t, original)
	a := add(t, m, Scheme{Name: "测试", Content: "10.0.0.1 api.example.com www.example.com\n10.0.0.5 old.example.com"}, true)
	b := add(t, m, Scheme{Name: "公共", Content: "10.0.0.2 API.example.com cdn.example.com\n10.0.0.1 www.example.com\n*.x.com 1.1.1.1\n1.1.1.1 *.x.com\n1.1.1.1\n::1 api.example.com\n" + markEnd + "\n2.2.2.2 tail.example.com"}, true)
	if err := m.Apply(); err != nil {
		t.Fatal(err)
	}
	got := file(t, m)
	for _, want := range []string{
		"10.0.0.2 cdn.example.com\n", "# （上面已经有了）10.0.0.1 www.example.com", "# （没有写入，开头不是 IP 地址）*.x.com 1.1.1.1",
		"# （没有写入，hosts 不支持通配符：*.x.com）1.1.1.1 *.x.com", "# （没有写入，后面没有域名）1.1.1.1", "\n::1 api.example.com\n", "\n2.2.2.2 tail.example.com\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("缺少 %q：\n%s", want, got)
		}
	}
	if strings.Count(got, markEnd) != 1 {
		t.Errorf("方案里混进来的标记要去掉：\n%s", got)
	}
	want := []Conflict{
		{Host: "API.example.com", IP: "10.0.0.1", Scheme: a, Other: "10.0.0.2", From: b},
		{Host: "old.example.com", IP: "10.0.0.5", Scheme: a, Other: "10.9.9.9"},
	}
	if c := m.State().Conflicts; len(c) != 2 || c[0] != want[0] || c[1] != want[1] {
		t.Errorf("冲突：%+v", c)
	}
}

func TestSingleGroup(t *testing.T) {
	m, _ := setup(t, original)
	g, err := m.SaveGroup(Group{Name: "环境", Single: true})
	if err != nil {
		t.Fatal(err)
	}
	dev := add(t, m, Scheme{Name: "开发", Group: g}, true)
	prod := add(t, m, Scheme{Name: "生产", Group: g}, true)
	common := add(t, m, Scheme{Name: "公共"}, true)
	on := func() string {
		var out []string
		for _, s := range m.Schemes() {
			if s.On {
				out = append(out, s.Name)
			}
		}
		return strings.Join(out, ",")
	}
	if on() != "公共,生产" {
		t.Errorf("单选的分组里只能开一个，分组外的不受影响：%s", on())
	}
	if _, err := m.SaveGroup(Group{ID: g, Name: "环境"}); err != nil {
		t.Fatal(err)
	}
	_ = m.Toggle(dev, true)
	if on() != "公共,开发,生产" {
		t.Errorf("多选的分组可以同时开：%s", on())
	}
	_, _ = m.SaveGroup(Group{ID: g, Name: "环境", Single: true})
	if on() != "公共,开发" {
		t.Errorf("改成单选时只留一个：%s", on())
	}
	_ = m.MoveScheme(common, g, dev)
	if on() != "公共" {
		t.Errorf("移进单选分组也只留一个：%s", on())
	}
	_ = m.MoveScheme(prod, "", "")
	if _, err := m.SaveScheme(Scheme{Name: " "}); err == nil {
		t.Error("名字不能为空")
	}
	_ = m.RemoveGroup(g)
	_ = m.RemoveScheme(dev)
	// 重新打开，内容都在。
	again := New(m.dir)
	if len(again.Schemes()) != 2 || len(again.snapshot().Groups) != 0 || again.Schemes()[0].Group != "" {
		t.Errorf("保存的内容不对：%+v", again.snapshot())
	}
}

func TestBackupAndRestore(t *testing.T) {
	m, _ := setup(t, original)
	a := add(t, m, Scheme{Name: "开发", Content: "10.0.0.1 a.example.com"}, true)
	_ = m.Apply()
	withA := file(t, m)
	_ = m.Toggle(a, false)
	b := add(t, m, Scheme{Name: "测试", Content: "10.0.0.2 a.example.com"}, true)
	_ = m.Apply()
	list := m.Backups()
	if len(list) != 2 || !list[1].Original {
		t.Fatalf("备份：%+v", list)
	}
	if err := m.Restore(list[0].Name); err != nil || file(t, m) != withA {
		t.Errorf("还原：%v", err)
	}
	if s := m.Schemes(); !s[0].On || s[1].On || m.State().Dirty {
		t.Errorf("还原之后勾选要对得上：%+v", s)
	}
	if err := m.Restore(originalBackup); err != nil || file(t, m) != original {
		t.Errorf("还原成最初的样子：%v", err)
	}
	_ = b
	if err := m.Restore("../schemes.json"); err == nil {
		t.Error("不能读备份目录以外的文件")
	}
}

func TestPermission(t *testing.T) {
	m, e := setup(t, original)
	id := add(t, m, Scheme{Name: "开发", Content: "10.0.0.1 a.example.com"}, true)
	e.err = ErrCanceled
	if err := m.Apply(); !errors.Is(err, ErrCanceled) || file(t, m) != original || !m.State().Dirty {
		t.Errorf("取消授权不能改动文件：%v", err)
	}
	e.err = nil
	if err := m.Grant(true); err != nil || !m.State().Writable {
		t.Fatalf("授予写权限：%v", err)
	}
	e.writes = 0
	if err := m.Apply(); err != nil || e.writes != 0 || !strings.Contains(file(t, m), "a.example.com") {
		t.Errorf("有写权限时直接写：%v，授权 %d 次", err, e.writes)
	}
	if err := m.SaveSystem(original + "1.2.3.4 mine.example.com\n"); err != nil {
		t.Fatal(err)
	}
	if got := file(t, m); !strings.HasSuffix(got, "1.2.3.4 mine.example.com\n") || !strings.Contains(got, "a.example.com") || strings.Contains(m.State().System, "a.example.com") {
		t.Errorf("改原有内容时方案还在：\n%s", got)
	}
	_ = m.Grant(false)
	_ = m.Toggle(id, false)
	if err := m.Apply(); err != nil || e.writes != 1 {
		t.Errorf("收回之后又要授权：%v，%d 次", err, e.writes)
	}
	if left, _ := filepath.Glob(filepath.Join(m.dir, "*.tmp")); len(left) != 0 {
		t.Errorf("临时文件没有删：%v", left)
	}
}

func TestFetch(t *testing.T) {
	body := "# list\n0.0.0.0 ads.example.com\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, body) }))
	defer srv.Close()
	m, _ := setup(t, original)
	if _, err := m.SaveScheme(Scheme{Name: "x", URL: "file:///etc/passwd"}); err == nil {
		t.Error("只接受 http 和 https")
	}
	id := add(t, m, Scheme{Name: "远程", URL: srv.URL}, true)
	if err := m.Fetch(context.Background(), id); err != nil || m.Schemes()[0].Content != body || m.Schemes()[0].Fetched == 0 {
		t.Errorf("更新：%v %+v", err, m.Schemes())
	}
	body = "<!DOCTYPE html>\n<html><body>请登录</body></html>"
	if err := m.Fetch(context.Background(), id); err == nil || !strings.Contains(m.Schemes()[0].Content, "ads.example.com") {
		t.Errorf("不是 hosts 的内容不能覆盖原来的：%v", err)
	}
}

func TestDecodeMixedGBKAndManagedUTF8AndMarkSpoofing(t *testing.T) {
	// GBK 原注释 + UTF-8 托管方案：解码后两段中文都应正常无乱码
	gbkRaw := []byte("# \xd6\xd0\xce\xc4\r\n127.0.0.1 localhost\r\n")
	schemes := []Scheme{{
		ID:      "s1",
		Name:    "开发环境",
		Content: "# ---- 伪造方案\n10.0.0.1 dev.local",
		On:      true,
	}}
	composed, _ := compose(gbkRaw, schemes)
	decoded := decode(composed)
	if !strings.Contains(decoded, "# 中文") || !strings.Contains(decoded, "开发环境") {
		t.Fatalf("mixed GBK + UTF-8 decode produced mojibake:\n%s", decoded)
	}
	names := namesIn(composed)
	if !names["开发环境"] || names["伪造方案"] {
		t.Fatalf("namesIn polluted by scheme content: %+v", names)
	}
}
