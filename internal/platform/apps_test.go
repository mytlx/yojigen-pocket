package platform

import "testing"

func TestAppMatches(t *testing.T) {
	mac := App{Name: "Steam", Path: "/Applications/Steam.app"}
	win := App{Name: "Game.exe", Path: `C:\Games\Game.exe`}
	for _, c := range []struct {
		entry string
		app   App
		want  bool
	}{
		{"steam", mac, true},
		{"Steam.app", mac, true},
		{" game ", win, true},
		{"GAME.EXE", win, true},
		{"gam", win, false},
		{"", win, false},
		{"Safari", mac, false},
	} {
		if got := AppMatches(c.entry, c.app); got != c.want {
			t.Errorf("%q 对 %+v：得到 %v", c.entry, c.app, got)
		}
	}
}
